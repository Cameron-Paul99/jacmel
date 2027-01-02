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
	OpenVideo(ctx context.Context, storyID, videoID string) (Video, io.ReadCloser, error)
	ReplaceVideo(ctx context.Context, storyID, videoID string, video Video, file io.Reader, start bool, now time.Time) (Story, error)
	DeleteVideo(ctx context.Context, storyID, videoID string, now time.Time) (Story, error)
	UpdateChoice(ctx context.Context, storyID, choiceID string, choice Choice, now time.Time) (Story, error)
}

const updateAttempts = 8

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
	story, err := s.checkContinuation(ctx, story)
	if err != nil {
		return Story{}, err
	}
	if story.Version == 0 {
		story.Version = 1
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
	if DurationExceeded(0, video.DurationMS) {
		return Story{}, ErrTooLong
	}
	if _, found, err := s.FindStory(ctx, storyID); err != nil {
		return Story{}, err
	} else if !found {
		return Story{}, ErrNotFound
	}

	stream, err := s.files.OpenUploadStream(ctx, video.Filename)
	if err != nil {
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if _, err := io.Copy(stream, file); err != nil {
		s.discardUpload(ctx, stream)
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if err := stream.Close(); err != nil {
		s.discardUpload(ctx, stream)
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if id, ok := stream.FileID.(bson.ObjectID); ok {
		video.FileID = id.Hex()
	}
	video.ID = bson.NewObjectID().Hex()

	updated, err := s.attachVideo(ctx, storyID, video, start, now)
	if err != nil {
		s.deleteFile(ctx, video.FileID)
		return Story{}, err
	}
	return updated, nil
}

func (s *Store) attachVideo(ctx context.Context, storyID string, video Video, start bool, now time.Time) (Story, error) {
	for attempt := 0; attempt < updateAttempts; attempt++ {
		story, found, err := s.FindStory(ctx, storyID)
		if err != nil {
			return Story{}, err
		}
		if !found {
			return Story{}, ErrNotFound
		}
		if DurationExceeded(story.DurationMS, video.DurationMS) {
			return Story{}, ErrTooLong
		}
		expected := story.Version
		story.Videos = append(story.Videos, video)
		story.DurationMS += video.DurationMS
		if story.StartVideoID == "" || start {
			story.StartVideoID = video.ID
		}
		story.Version = expected + 1
		story.UpdatedAt = now.UTC()
		matched, err := s.replaceStory(ctx, story, expected)
		if err != nil {
			return Story{}, err
		}
		if matched {
			return story, nil
		}
	}
	return Story{}, ErrBusy
}

// AddChoice attaches a decision to a story.
func (s *Store) AddChoice(ctx context.Context, storyID string, choice Choice, now time.Time) (Story, error) {
	for attempt := 0; attempt < updateAttempts; attempt++ {
		story, found, err := s.FindStory(ctx, storyID)
		if err != nil {
			return Story{}, err
		}
		if !found {
			return Story{}, ErrNotFound
		}
		normalized, err := NormalizeChoice(choice, story.Videos)
		if err != nil {
			return Story{}, err
		}
		normalized.ID = bson.NewObjectID().Hex()
		for i := range normalized.Options {
			normalized.Options[i].ID = bson.NewObjectID().Hex()
		}
		expected := story.Version
		story.Choices = append(story.Choices, normalized)
		story.Version = expected + 1
		story.UpdatedAt = now.UTC()
		matched, err := s.replaceStory(ctx, story, expected)
		if err != nil {
			return Story{}, err
		}
		if matched {
			return story, nil
		}
	}
	return Story{}, ErrBusy
}

// OpenVideo returns the stored file for one clip in a story.
func (s *Store) OpenVideo(ctx context.Context, storyID, videoID string) (Video, io.ReadCloser, error) {
	story, found, err := s.FindStory(ctx, storyID)
	if err != nil {
		return Video{}, nil, err
	}
	if !found {
		return Video{}, nil, ErrNotFound
	}
	video, ok := findVideo(story.Videos, strings.TrimSpace(videoID))
	if !ok {
		return Video{}, nil, ErrNotFound
	}
	fileID, err := bson.ObjectIDFromHex(video.FileID)
	if err != nil {
		return Video{}, nil, ErrNotFound
	}
	stream, err := s.files.OpenDownloadStream(ctx, fileID)
	if errors.Is(err, mongo.ErrFileNotFound) {
		return Video{}, nil, ErrNotFound
	}
	if err != nil {
		return Video{}, nil, fmt.Errorf("open video: %w", err)
	}
	return video, stream, nil
}

// ReplaceVideo swaps the file for an existing clip and keeps the clip id.
func (s *Store) ReplaceVideo(ctx context.Context, storyID, videoID string, video Video, file io.Reader, start bool, now time.Time) (Story, error) {
	if DurationExceeded(0, video.DurationMS) {
		return Story{}, ErrTooLong
	}
	story, found, err := s.FindStory(ctx, storyID)
	if err != nil {
		return Story{}, err
	}
	if !found {
		return Story{}, ErrNotFound
	}
	if _, ok := findVideo(story.Videos, strings.TrimSpace(videoID)); !ok {
		return Story{}, ErrNotFound
	}

	stream, err := s.files.OpenUploadStream(ctx, video.Filename)
	if err != nil {
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if _, err := io.Copy(stream, file); err != nil {
		s.discardUpload(ctx, stream)
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if err := stream.Close(); err != nil {
		s.discardUpload(ctx, stream)
		return Story{}, fmt.Errorf("store video: %w", err)
	}
	if id, ok := stream.FileID.(bson.ObjectID); ok {
		video.FileID = id.Hex()
	}
	video.ID = strings.TrimSpace(videoID)

	updated, previousFile, err := s.swapVideo(ctx, storyID, video, start, now)
	if err != nil {
		s.deleteFile(ctx, video.FileID)
		return Story{}, err
	}
	if previousFile != "" && previousFile != video.FileID {
		s.deleteFile(ctx, previousFile)
	}
	return updated, nil
}

func (s *Store) swapVideo(ctx context.Context, storyID string, video Video, start bool, now time.Time) (Story, string, error) {
	for attempt := 0; attempt < updateAttempts; attempt++ {
		story, found, err := s.FindStory(ctx, storyID)
		if err != nil {
			return Story{}, "", err
		}
		if !found {
			return Story{}, "", ErrNotFound
		}
		index := -1
		for i, existing := range story.Videos {
			if existing.ID == video.ID {
				index = i
				break
			}
		}
		if index < 0 {
			return Story{}, "", ErrNotFound
		}
		previous := story.Videos[index]
		remaining := story.DurationMS - previous.DurationMS
		if remaining < 0 {
			remaining = 0
		}
		if DurationExceeded(remaining, video.DurationMS) {
			return Story{}, "", ErrTooLong
		}
		expected := story.Version
		story.Videos[index] = video
		story.DurationMS = remaining + video.DurationMS
		if start {
			story.StartVideoID = video.ID
		}
		if err := choicesFit(story); err != nil {
			return Story{}, "", err
		}
		story.Version = expected + 1
		story.UpdatedAt = now.UTC()
		matched, err := s.replaceStory(ctx, story, expected)
		if err != nil {
			return Story{}, "", err
		}
		if matched {
			return story, previous.FileID, nil
		}
	}
	return Story{}, "", ErrBusy
}

// DeleteVideo removes a clip that no choice uses.
func (s *Store) DeleteVideo(ctx context.Context, storyID, videoID string, now time.Time) (Story, error) {
	videoID = strings.TrimSpace(videoID)
	for attempt := 0; attempt < updateAttempts; attempt++ {
		story, found, err := s.FindStory(ctx, storyID)
		if err != nil {
			return Story{}, err
		}
		if !found {
			return Story{}, ErrNotFound
		}
		index := -1
		for i, video := range story.Videos {
			if video.ID == videoID {
				index = i
				break
			}
		}
		if index < 0 {
			return Story{}, ErrNotFound
		}
		if videoInUse(story, videoID) {
			return Story{}, ErrInUse
		}
		removed := story.Videos[index]
		expected := story.Version
		story.Videos = append(story.Videos[:index], story.Videos[index+1:]...)
		story.DurationMS -= removed.DurationMS
		if story.DurationMS < 0 {
			story.DurationMS = 0
		}
		if story.StartVideoID == videoID {
			story.StartVideoID = ""
			if len(story.Videos) > 0 {
				story.StartVideoID = story.Videos[0].ID
			}
		}
		story.Version = expected + 1
		story.UpdatedAt = now.UTC()
		matched, err := s.replaceStory(ctx, story, expected)
		if err != nil {
			return Story{}, err
		}
		if matched {
			s.deleteFile(ctx, removed.FileID)
			return story, nil
		}
	}
	return Story{}, ErrBusy
}

// UpdateChoice replaces a saved decision and keeps its id.
func (s *Store) UpdateChoice(ctx context.Context, storyID, choiceID string, choice Choice, now time.Time) (Story, error) {
	choiceID = strings.TrimSpace(choiceID)
	for attempt := 0; attempt < updateAttempts; attempt++ {
		story, found, err := s.FindStory(ctx, storyID)
		if err != nil {
			return Story{}, err
		}
		if !found {
			return Story{}, ErrNotFound
		}
		index := -1
		for i, existing := range story.Choices {
			if existing.ID == choiceID {
				index = i
				break
			}
		}
		if index < 0 {
			return Story{}, ErrNotFound
		}
		normalized, err := NormalizeChoice(choice, story.Videos)
		if err != nil {
			return Story{}, err
		}
		normalized.ID = choiceID
		for i := range normalized.Options {
			normalized.Options[i].ID = bson.NewObjectID().Hex()
		}
		expected := story.Version
		story.Choices[index] = normalized
		story.Version = expected + 1
		story.UpdatedAt = now.UTC()
		matched, err := s.replaceStory(ctx, story, expected)
		if err != nil {
			return Story{}, err
		}
		if matched {
			return story, nil
		}
	}
	return Story{}, ErrBusy
}

func (s *Store) checkContinuation(ctx context.Context, story Story) (Story, error) {
	if story.Standalone {
		return story, nil
	}
	adventure, found, err := s.FindAdventure(ctx, story.AdventureID)
	if err != nil {
		return Story{}, err
	}
	if !found {
		return Story{}, fmt.Errorf("%w: adventure not found", ErrInvalid)
	}
	if !sameCreator(adventure.CreatorID, story.CreatorID) {
		return Story{}, ErrForbidden
	}
	story.AdventureID = adventure.ID
	if story.PreviousStoryID == "" {
		return story, nil
	}
	previous, found, err := s.FindStory(ctx, story.PreviousStoryID)
	if err != nil {
		return Story{}, err
	}
	if !found || previous.Standalone || previous.AdventureID != story.AdventureID {
		return Story{}, fmt.Errorf("%w: previous story is not in this adventure", ErrInvalid)
	}
	if !sameCreator(previous.CreatorID, story.CreatorID) {
		return Story{}, ErrForbidden
	}
	story.PreviousStoryID = previous.ID
	return story, nil
}

func (s *Store) replaceStory(ctx context.Context, story Story, expectedVersion int64) (bool, error) {
	id, err := bson.ObjectIDFromHex(story.ID)
	if err != nil {
		return false, ErrNotFound
	}
	filter := bson.M{"_id": id, "version": expectedVersion}
	if expectedVersion == 0 {
		filter = bson.M{"_id": id, "$or": []bson.M{
			{"version": int64(0)},
			{"version": bson.M{"$exists": false}},
		}}
	}
	result, err := s.stories.ReplaceOne(ctx, filter, story)
	if err != nil {
		return false, fmt.Errorf("update story: %w", err)
	}
	return result.MatchedCount == 1, nil
}

func (s *Store) discardUpload(ctx context.Context, stream *mongo.GridFSUploadStream) {
	_ = stream.Abort()
	if stream.FileID != nil {
		s.deleteStoredFile(ctx, stream.FileID)
	}
}

func (s *Store) deleteFile(ctx context.Context, fileID string) {
	id, err := bson.ObjectIDFromHex(fileID)
	if err != nil {
		return
	}
	s.deleteStoredFile(ctx, id)
}

func (s *Store) deleteStoredFile(ctx context.Context, fileID any) {
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.files.Delete(clean, fileID)
}

func sameCreator(stored, incoming string) bool {
	return strings.EqualFold(strings.TrimSpace(stored), strings.TrimSpace(incoming))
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
