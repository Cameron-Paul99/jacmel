package story

import (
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

// AddVideo attaches a video to a story. The file bytes are discarded in memory tests after the duration is known.
func (s *MemoryLibrary) AddVideo(_ context.Context, storyID string, video Video, file io.Reader, start bool, now time.Time) (Story, error) {
	if _, err := io.Copy(io.Discard, file); err != nil {
		return Story{}, err
	}
	index := s.storyIndex(storyID)
	if index < 0 {
		return Story{}, ErrNotFound
	}
	story := s.stories[index]
	if DurationExceeded(story.DurationMS, video.DurationMS) {
		return Story{}, ErrTooLong
	}
	video.ID = s.id()
	story.Videos = append(story.Videos, video)
	story.DurationMS += video.DurationMS
	if story.StartVideoID == "" || start {
		story.StartVideoID = video.ID
	}
	story.UpdatedAt = now.UTC()
	s.stories[index] = story
	return story, nil
}

// AddChoice attaches a decision to a story.
func (s *MemoryLibrary) AddChoice(_ context.Context, storyID string, choice Choice, now time.Time) (Story, error) {
	index := s.storyIndex(storyID)
	if index < 0 {
		return Story{}, ErrNotFound
	}
	story := s.stories[index]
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
