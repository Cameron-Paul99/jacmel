package story

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// MemoryLibrary is an in-memory story store for tests.
type MemoryLibrary struct {
	adventures []Adventure
	stories    []Story
	files      map[string][]byte
	nextID     int
}

// CreateAdventure stores an adventure.
func (s *MemoryLibrary) CreateAdventure(_ context.Context, adventure Adventure) (Adventure, error) {
	adventure.ID = s.id()
	s.adventures = append(s.adventures, adventure)
	return adventure, nil
}

// FindAdventure returns the adventure with the given id.
func (s *MemoryLibrary) FindAdventure(_ context.Context, id string) (Adventure, bool, error) {
	for _, adventure := range s.adventures {
		if adventure.ID == id {
			return adventure, true, nil
		}
	}
	return Adventure{}, false, nil
}

// CreateStory stores a story after checking its adventure link.
func (s *MemoryLibrary) CreateStory(ctx context.Context, story Story) (Story, error) {
	story, err := s.checkContinuation(ctx, story)
	if err != nil {
		return Story{}, err
	}
	for _, existing := range s.stories {
		if story.PreviousStoryID != "" && existing.PreviousStoryID == story.PreviousStoryID {
			return Story{}, ErrConflict
		}
	}
	story.ID = s.id()
	if story.Version == 0 {
		story.Version = 1
	}
	s.stories = append(s.stories, story)
	return story, nil
}

// FindStory returns the story with the given id.
func (s *MemoryLibrary) FindStory(_ context.Context, id string) (Story, bool, error) {
	for _, story := range s.stories {
		if story.ID == id {
			return story, true, nil
		}
	}
	return Story{}, false, nil
}

// AddVideo attaches a video to a story and keeps the file bytes for playback.
func (s *MemoryLibrary) AddVideo(_ context.Context, storyID string, video Video, file io.Reader, start bool, now time.Time) (Story, error) {
	data, err := io.ReadAll(file)
	if err != nil {
		return Story{}, err
	}
	index := s.storyIndex(storyID)
	if index < 0 {
		return Story{}, ErrNotFound
	}
	story := cloneStory(s.stories[index])
	if DurationExceeded(story.DurationMS, video.DurationMS) {
		return Story{}, ErrTooLong
	}
	video.ID = s.id()
	video.FileID = video.ID
	s.storeFile(video.ID, data)
	story.Videos = append(story.Videos, video)
	story.DurationMS += video.DurationMS
	if story.StartVideoID == "" || start {
		story.StartVideoID = video.ID
	}
	story.UpdatedAt = now.UTC()
	s.stories[index] = story
	return story, nil
}

// OpenVideo returns the stored bytes for one clip.
func (s *MemoryLibrary) OpenVideo(_ context.Context, storyID, videoID string) (Video, io.ReadCloser, error) {
	index := s.storyIndex(storyID)
	if index < 0 {
		return Video{}, nil, ErrNotFound
	}
	video, ok := findVideo(s.stories[index].Videos, strings.TrimSpace(videoID))
	if !ok {
		return Video{}, nil, ErrNotFound
	}
	data, ok := s.files[video.FileID]
	if !ok {
		return Video{}, nil, ErrNotFound
	}
	return video, io.NopCloser(bytes.NewReader(data)), nil
}

// ReplaceVideo swaps the file for an existing clip and keeps the clip id.
func (s *MemoryLibrary) ReplaceVideo(_ context.Context, storyID, videoID string, video Video, file io.Reader, start bool, now time.Time) (Story, error) {
	data, err := io.ReadAll(file)
	if err != nil {
		return Story{}, err
	}
	if DurationExceeded(0, video.DurationMS) {
		return Story{}, ErrTooLong
	}
	index := s.storyIndex(storyID)
	if index < 0 {
		return Story{}, ErrNotFound
	}
	story := cloneStory(s.stories[index])
	videoIndex := -1
	for i, existing := range story.Videos {
		if existing.ID == strings.TrimSpace(videoID) {
			videoIndex = i
			break
		}
	}
	if videoIndex < 0 {
		return Story{}, ErrNotFound
	}
	previous := story.Videos[videoIndex]
	remaining := story.DurationMS - previous.DurationMS
	if remaining < 0 {
		remaining = 0
	}
	if DurationExceeded(remaining, video.DurationMS) {
		return Story{}, ErrTooLong
	}
	video.ID = previous.ID
	video.FileID = previous.ID
	story.Videos[videoIndex] = video
	story.DurationMS = remaining + video.DurationMS
	if start {
		story.StartVideoID = video.ID
	}
	if err := choicesFit(story); err != nil {
		return Story{}, err
	}
	s.storeFile(video.FileID, data)
	story.UpdatedAt = now.UTC()
	s.stories[index] = story
	return story, nil
}

// DeleteVideo removes a clip that no choice uses.
func (s *MemoryLibrary) DeleteVideo(_ context.Context, storyID, videoID string, now time.Time) (Story, error) {
	index := s.storyIndex(storyID)
	if index < 0 {
		return Story{}, ErrNotFound
	}
	story := cloneStory(s.stories[index])
	videoID = strings.TrimSpace(videoID)
	videoIndex := -1
	for i, video := range story.Videos {
		if video.ID == videoID {
			videoIndex = i
			break
		}
	}
	if videoIndex < 0 {
		return Story{}, ErrNotFound
	}
	if videoInUse(story, videoID) {
		return Story{}, ErrInUse
	}
	removed := story.Videos[videoIndex]
	story.Videos = append(story.Videos[:videoIndex], story.Videos[videoIndex+1:]...)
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
	delete(s.files, removed.FileID)
	story.UpdatedAt = now.UTC()
	s.stories[index] = story
	return story, nil
}

// UpdateChoice replaces a saved decision and keeps its id.
func (s *MemoryLibrary) UpdateChoice(_ context.Context, storyID, choiceID string, choice Choice, now time.Time) (Story, error) {
	index := s.storyIndex(storyID)
	if index < 0 {
		return Story{}, ErrNotFound
	}
	story := cloneStory(s.stories[index])
	choiceID = strings.TrimSpace(choiceID)
	choiceIndex := -1
	for i, existing := range story.Choices {
		if existing.ID == choiceID {
			choiceIndex = i
			break
		}
	}
	if choiceIndex < 0 {
		return Story{}, ErrNotFound
	}
	normalized, err := NormalizeChoice(choice, story.Videos)
	if err != nil {
		return Story{}, err
	}
	normalized.ID = choiceID
	for i := range normalized.Options {
		normalized.Options[i].ID = s.id()
	}
	story.Choices[choiceIndex] = normalized
	story.UpdatedAt = now.UTC()
	s.stories[index] = story
	return story, nil
}

func (s *MemoryLibrary) storeFile(id string, data []byte) {
	if s.files == nil {
		s.files = map[string][]byte{}
	}
	s.files[id] = append([]byte(nil), data...)
}

// AddChoice attaches a decision to a story.
func (s *MemoryLibrary) AddChoice(_ context.Context, storyID string, choice Choice, now time.Time) (Story, error) {
	index := s.storyIndex(storyID)
	if index < 0 {
		return Story{}, ErrNotFound
	}
	story := cloneStory(s.stories[index])
	choice, err := NormalizeChoice(choice, story.Videos)
	if err != nil {
		return Story{}, err
	}
	choice.ID = s.id()
	for i := range choice.Options {
		choice.Options[i].ID = s.id()
	}
	story.Choices = append(story.Choices, choice)
	story.UpdatedAt = now.UTC()
	s.stories[index] = story
	return story, nil
}

func (s *MemoryLibrary) checkContinuation(ctx context.Context, story Story) (Story, error) {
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
	if !strings.EqualFold(adventure.CreatorID, story.CreatorID) {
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
	if !strings.EqualFold(previous.CreatorID, story.CreatorID) {
		return Story{}, ErrForbidden
	}
	story.PreviousStoryID = previous.ID
	return story, nil
}

func cloneStory(story Story) Story {
	story.Videos = append([]Video(nil), story.Videos...)
	story.Choices = append([]Choice(nil), story.Choices...)
	for i := range story.Choices {
		story.Choices[i].Options = append([]Option(nil), story.Choices[i].Options...)
	}
	return story
}

func (s *MemoryLibrary) storyIndex(id string) int {
	for i, story := range s.stories {
		if story.ID == id {
			return i
		}
	}
	return -1
}

func (s *MemoryLibrary) id() string {
	s.nextID++
	return fmt.Sprintf("%d", s.nextID)
}
