package story

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxStoryDurationMS is the current limit for every video in one story combined.
	MaxStoryDurationMS = 5 * 60 * 1000
	maxTitleRunes      = 80
	maxPromptRunes     = 140
	maxLabelRunes      = 40
)

var (
	ErrInvalid          = errors.New("invalid story")
	ErrNotFound         = errors.New("story not found")
	ErrForbidden        = errors.New("story belongs to another creator")
	ErrConflict         = errors.New("story cannot be continued")
	ErrBusy             = errors.New("story was updated by another request")
	ErrTooLong          = errors.New("story videos exceed 5 minutes")
	ErrProbeUnavailable = errors.New("video probing is unavailable")
	ErrInUse            = errors.New("video is used by a choice")
)

// Adventure groups stories that continue one another.
type Adventure struct {
	ID        string    `bson:"-" json:"id"`
	CreatorID string    `bson:"creator_id" json:"creator_id"`
	Title     string    `bson:"title" json:"title"`
	CreatedAt time.Time `bson:"created_at" json:"created_at"`
}

// Story is one branching set of videos and the decisions on them.
type Story struct {
	ID              string    `bson:"-" json:"id"`
	CreatorID       string    `bson:"creator_id" json:"creator_id,omitempty"`
	Title           string    `bson:"title" json:"title"`
	Standalone      bool      `bson:"standalone" json:"standalone"`
	AdventureID     string    `bson:"adventure_id,omitempty" json:"adventure_id,omitempty"`
	PreviousStoryID string    `bson:"previous_story_id,omitempty" json:"previous_story_id,omitempty"`
	StartVideoID    string    `bson:"start_video_id,omitempty" json:"start_video_id,omitempty"`
	Videos          []Video   `bson:"videos" json:"videos"`
	Choices         []Choice  `bson:"choices" json:"choices"`
	DurationMS      int64     `bson:"duration_ms" json:"duration_ms"`
	Version         int64     `bson:"version" json:"-"`
	CreatedAt       time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt       time.Time `bson:"updated_at" json:"updated_at"`
}

// Video is one clip in a story. The file itself is stored separately.
type Video struct {
	ID          string `bson:"id" json:"id"`
	Filename    string `bson:"filename" json:"filename"`
	ContentType string `bson:"content_type" json:"content_type"`
	DurationMS  int64  `bson:"duration_ms" json:"duration_ms"`
	FileID      string `bson:"file_id" json:"-"`
}

// Choice is a decision or quick time event at a time in one video.
type Choice struct {
	ID       string   `bson:"id" json:"id"`
	VideoID  string   `bson:"video_id" json:"video_id"`
	AtMS     int64    `bson:"at_ms" json:"at_ms"`
	Kind     string   `bson:"kind" json:"kind"`
	Prompt   string   `bson:"prompt,omitempty" json:"prompt,omitempty"`
	WindowMS int64    `bson:"window_ms,omitempty" json:"window_ms,omitempty"`
	Options  []Option `bson:"options" json:"options"`
}

// Option is one outcome of a choice. A missed quick time event uses the miss option.
type Option struct {
	ID          string `bson:"id" json:"id"`
	Label       string `bson:"label" json:"label"`
	NextVideoID string `bson:"next_video_id" json:"next_video_id"`
	Miss        bool   `bson:"miss,omitempty" json:"miss,omitempty"`
}

// NewAdventure checks an adventure title and creator.
func NewAdventure(creatorID, title string, now time.Time) (Adventure, error) {
	title, err := normalizeTitle(title)
	if err != nil {
		return Adventure{}, err
	}
	if strings.TrimSpace(creatorID) == "" {
		return Adventure{}, fmt.Errorf("%w: creator_id is required", ErrInvalid)
	}
	return Adventure{
		CreatorID: strings.TrimSpace(creatorID),
		Title:     title,
		CreatedAt: now.UTC(),
	}, nil
}

// NewStory checks a story before it is stored.
func NewStory(creatorID, title string, standalone bool, adventureID, previousStoryID string, now time.Time) (Story, error) {
	title, err := normalizeTitle(title)
	if err != nil {
		return Story{}, err
	}
	creatorID = strings.TrimSpace(creatorID)
	adventureID = strings.TrimSpace(adventureID)
	previousStoryID = strings.TrimSpace(previousStoryID)
	if creatorID == "" {
		return Story{}, fmt.Errorf("%w: creator_id is required", ErrInvalid)
	}
	if standalone {
		if adventureID != "" || previousStoryID != "" {
			return Story{}, fmt.Errorf("%w: a standalone story cannot join an adventure", ErrInvalid)
		}
	} else if adventureID == "" {
		return Story{}, fmt.Errorf("%w: adventure_id is required unless the story is standalone", ErrInvalid)
	}
	created := now.UTC()
	return Story{
		CreatorID:       creatorID,
		Title:           title,
		Standalone:      standalone,
		AdventureID:     adventureID,
		PreviousStoryID: previousStoryID,
		Videos:          []Video{},
		Choices:         []Choice{},
		Version:         1,
		CreatedAt:       created,
		UpdatedAt:       created,
	}, nil
}

// DurationExceeded reports whether adding a video would pass the story limit.
// The comparison avoids int64 overflow.
func DurationExceeded(current, added int64) bool {
	if added <= 0 || added > MaxStoryDurationMS || current < 0 || current > MaxStoryDurationMS {
		return true
	}
	return current > MaxStoryDurationMS-added
}

// NormalizeChoice checks a decision against the story videos.
func NormalizeChoice(input Choice, videos []Video) (Choice, error) {
	input.VideoID = strings.TrimSpace(input.VideoID)
	input.Kind = strings.TrimSpace(input.Kind)
	input.Prompt = strings.TrimSpace(input.Prompt)
	video, ok := findVideo(videos, input.VideoID)
	if !ok {
		return Choice{}, fmt.Errorf("%w: video_id is not in this story", ErrInvalid)
	}
	if input.Kind != "choice" && input.Kind != "quick_time" {
		return Choice{}, fmt.Errorf("%w: kind must be choice or quick_time", ErrInvalid)
	}
	if input.AtMS < 0 || input.AtMS >= video.DurationMS {
		return Choice{}, fmt.Errorf("%w: at_ms must fall within the video", ErrInvalid)
	}
	if utf8.RuneCountInString(input.Prompt) > maxPromptRunes {
		return Choice{}, fmt.Errorf("%w: prompt is too long", ErrInvalid)
	}
	if input.Kind == "choice" {
		input.WindowMS = 0
	} else if input.WindowMS <= 0 || input.WindowMS > video.DurationMS-input.AtMS {
		return Choice{}, fmt.Errorf("%w: window_ms must fit within the video", ErrInvalid)
	}
	if len(input.Options) < 2 {
		return Choice{}, fmt.Errorf("%w: a choice needs at least two options", ErrInvalid)
	}

	misses := 0
	options := make([]Option, 0, len(input.Options))
	for _, option := range input.Options {
		label := strings.TrimSpace(option.Label)
		next := strings.TrimSpace(option.NextVideoID)
		if label == "" || utf8.RuneCountInString(label) > maxLabelRunes {
			return Choice{}, fmt.Errorf("%w: each option needs a label", ErrInvalid)
		}
		if _, ok := findVideo(videos, next); !ok {
			return Choice{}, fmt.Errorf("%w: next_video_id is not in this story", ErrInvalid)
		}
		if option.Miss {
			misses++
		}
		options = append(options, Option{Label: label, NextVideoID: next, Miss: option.Miss})
	}
	if input.Kind == "quick_time" && misses != 1 {
		return Choice{}, fmt.Errorf("%w: a quick time event needs one miss option", ErrInvalid)
	}
	if input.Kind == "choice" && misses != 0 {
		return Choice{}, fmt.Errorf("%w: a miss option belongs to a quick time event", ErrInvalid)
	}
	input.Options = options
	return input, nil
}

func normalizeTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		return "", fmt.Errorf("%w: title is required", ErrInvalid)
	}
	return title, nil
}

func findVideo(videos []Video, id string) (Video, bool) {
	for _, video := range videos {
		if video.ID == id {
			return video, true
		}
	}
	return Video{}, false
}

func videoInUse(story Story, videoID string) bool {
	for _, choice := range story.Choices {
		if choice.VideoID == videoID {
			return true
		}
		for _, option := range choice.Options {
			if option.NextVideoID == videoID {
				return true
			}
		}
	}
	return false
}

func choicesFit(story Story) error {
	for _, choice := range story.Choices {
		if _, err := NormalizeChoice(choice, story.Videos); err != nil {
			return err
		}
	}
	return nil
}
