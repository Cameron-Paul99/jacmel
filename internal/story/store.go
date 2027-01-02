package story

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Library stores adventures, stories, and video files.
type Library interface {
	CreateAdventure(ctx context.Context, adventure Adventure) (Adventure, error)
	FindAdventure(ctx context.Context, id string) (Adventure, bool, error)
	CreateStory(ctx context.Context, story Story) (Story, error)
	FindStory(ctx context.Context, id string) (Story, bool, error)
	AddVideo(ctx context.Context, storyID string, video Video, file io.Reader, start bool, now time.Time) (Story, error)
	AddChoice(ctx context.Context, storyID string, choice Choice, now time.Time) (Story, error)
}

// Store saves stories in MongoDB and video files in GridFS.
type Store struct {
	adventures *mongo.Collection
	stories    *mongo.Collection
	files      *mongo.GridFSBucket
}

// NewStore returns a story store for the given database.
func NewStore(db *mongo.Database) *Store {
	return &Store{
		adventures: db.Collection("adventures"),
		stories:    db.Collection("stories"),
		files:      db.GridFSBucket(options.GridFSBucket().SetName("story_videos")),
	}
}

// EnsureIndexes creates the indexes used to continue an adventure.
func (s *Store) EnsureIndexes(ctx context.Context) error {
	_, err := s.stories.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "previous_story_id", Value: 1}},
		Options: options.Index().SetUnique(true).SetSparse(true).SetName("stories_previous_unique"),
	})
	if err != nil {
		return fmt.Errorf("create story index: %w", err)
	}
	return nil
}

// CreateAdventure inserts an adventure.
func (s *Store) CreateAdventure(ctx context.Context, adventure Adventure) (Adventure, error) {
	result, err := s.adventures.InsertOne(ctx, adventure)
	if err != nil {
		return Adventure{}, fmt.Errorf("insert adventure: %w", err)
	}
	if id, ok := result.InsertedID.(bson.ObjectID); ok {
		adventure.ID = id.Hex()
	}
	return adventure, nil
}

// FindAdventure returns the adventure with the given id.
func (s *Store) FindAdventure(ctx context.Context, id string) (Adventure, bool, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return Adventure{}, false, nil
	}
	var raw bson.Raw
	err = s.adventures.FindOne(ctx, bson.M{"_id": objectID}).Decode(&raw)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Adventure{}, false, nil
	}
	if err != nil {
		return Adventure{}, false, fmt.Errorf("find adventure: %w", err)
	}
	adventure, err := decodeAdventure(raw)
	return adventure, err == nil, err
}

// CreateStory inserts a story after checking its adventure link.
func (s *Store) CreateStory(ctx context.Context, story Story) (Story, error) {
	if err := s.checkContinuation(ctx, story); err != nil {
		return Story{}, err
	}
	result, err := s.stories.InsertOne(ctx, story)
	if mongo.IsDuplicateKeyError(err) {
		return Story{}, ErrConflict
	}
	if err != nil {
		return Story{}, fmt.Errorf("insert story: %w", err)
	}
	if id, ok := result.InsertedID.(bson.ObjectID); ok {
		story.ID = id.Hex()
	}
	return story, nil
}

// FindStory returns the story with the given id.
func (s *Store) FindStory(ctx context.Context, id string) (Story, bool, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return Story{}, false, nil
	}
	var raw bson.Raw
	err = s.stories.FindOne(ctx, bson.M{"_id": objectID}).Decode(&raw)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Story{}, false, nil
	}
	if err != nil {
		return Story{}, false, fmt.Errorf("find story: %w", err)
	}
	story, err := decodeStory(raw)
	return story, err == nil, err
}

// AddVideo stores a video file and attaches it to the story.
func (s *Store) AddVideo(ctx context.Context, storyID string, video Video, file io.Reader, start bool, now time.Time) (Story, error) {
	story, found, err := s.FindStory(ctx, storyID)
	if err != nil {
		return Story{}, err
	}
	if !found {
		return Story{}, ErrNotFound
	}
	if story.DurationMS+video.DurationMS > MaxStoryDurationMS {
		return Story{}, ErrTooLong
	}

	stream, err := s.files.OpenUploadStream(ctx, video.Filename)
	if err != nil {
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if _, err := io.Copy(stream, file); err != nil {
		_ = stream.Abort()
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if err := stream.Close(); err != nil {
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if id, ok := stream.FileID.(bson.ObjectID); ok {
		video.FileID = id.Hex()
	}
	video.ID = bson.NewObjectID().Hex()

	story.Videos = append(story.Videos, video)
	story.DurationMS += video.DurationMS
	if story.StartVideoID == "" || start {
		story.StartVideoID = video.ID
	}
	story.UpdatedAt = now.UTC()
	if err := s.replaceStory(ctx, story); err != nil {
		if id, parseErr := bson.ObjectIDFromHex(video.FileID); parseErr == nil {
			_ = s.files.Delete(ctx, id)
		}
		return Story{}, err
	}
	return story, nil
}

// AddChoice attaches a decision to a story.
func (s *Store) AddChoice(ctx context.Context, storyID string, choice Choice, now time.Time) (Story, error) {
	story, found, err := s.FindStory(ctx, storyID)
	if err != nil {
		return Story{}, err
	}
	if !found {
		return Story{}, ErrNotFound
	}
	choice, err = NormalizeChoice(choice, story.Videos)
	if err != nil {
		return Story{}, err
	}
	choice.ID = bson.NewObjectID().Hex()
	for i := range choice.Options {
		choice.Options[i].ID = bson.NewObjectID().Hex()
	}
	story.Choices = append(story.Choices, choice)
	story.UpdatedAt = now.UTC()
	if err := s.replaceStory(ctx, story); err != nil {
		return Story{}, err
	}
	return story, nil
}

func (s *Store) checkContinuation(ctx context.Context, story Story) error {
	if story.Standalone {
		return nil
	}
	adventure, found, err := s.FindAdventure(ctx, story.AdventureID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: adventure not found", ErrInvalid)
	}
	if adventure.CreatorID != story.CreatorID {
		return ErrForbidden
	}
	if story.PreviousStoryID == "" {
		return nil
	}
	previous, found, err := s.FindStory(ctx, story.PreviousStoryID)
	if err != nil {
		return err
	}
	if !found || previous.Standalone || previous.AdventureID != story.AdventureID {
		return fmt.Errorf("%w: previous story is not in this adventure", ErrInvalid)
	}
	if previous.CreatorID != story.CreatorID {
		return ErrForbidden
	}
	return nil
}

func (s *Store) replaceStory(ctx context.Context, story Story) error {
	id, err := bson.ObjectIDFromHex(story.ID)
	if err != nil {
		return ErrNotFound
	}
	_, err = s.stories.ReplaceOne(ctx, bson.M{"_id": id}, story)
	if err != nil {
		return fmt.Errorf("update story: %w", err)
	}
	return nil
}

func decodeAdventure(raw bson.Raw) (Adventure, error) {
	var adventure Adventure
	if err := bson.Unmarshal(raw, &adventure); err != nil {
		return Adventure{}, fmt.Errorf("decode adventure: %w", err)
	}
	var id struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := bson.Unmarshal(raw, &id); err != nil {
		return Adventure{}, fmt.Errorf("decode adventure id: %w", err)
	}
	adventure.ID = id.ID.Hex()
	return adventure, nil
}

func decodeStory(raw bson.Raw) (Story, error) {
	var story Story
	if err := bson.Unmarshal(raw, &story); err != nil {
		return Story{}, fmt.Errorf("decode story: %w", err)
	}
	var id struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := bson.Unmarshal(raw, &id); err != nil {
		return Story{}, fmt.Errorf("decode story id: %w", err)
	}
	story.ID = id.ID.Hex()
	if story.Videos == nil {
		story.Videos = []Video{}
	}
	if story.Choices == nil {
		story.Choices = []Choice{}
	}
	return story, nil
}
