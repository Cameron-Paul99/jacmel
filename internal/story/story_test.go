package story

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestNewStoryStandaloneAndAdventure(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

	standalone, err := NewStory("creator", " Solo ", true, "", "", now)
	if err != nil {
		t.Fatalf("standalone: %v", err)
	}
	if standalone.Title != "Solo" || !standalone.Standalone || standalone.AdventureID != "" {
		t.Fatalf("standalone story = %+v", standalone)
	}

	if _, err := NewStory("creator", "Solo", true, "adv", "", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("standalone with adventure error = %v", err)
	}
	if _, err := NewStory("creator", "Next", false, "", "", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("adventure story without id error = %v", err)
	}
}

func TestNormalizeChoiceAndQuickTime(t *testing.T) {
	videos := []Video{
		{ID: "v1", DurationMS: 4000},
		{ID: "v2", DurationMS: 2000},
		{ID: "v3", DurationMS: 2000},
	}

	choice, err := NormalizeChoice(Choice{
		VideoID: "v1",
		AtMS:    1500,
		Kind:    "choice",
		Prompt:  " Open the door? ",
		Options: []Option{
			{Label: "Yes", NextVideoID: "v2"},
			{Label: "No", NextVideoID: "v3"},
		},
	}, videos)
	if err != nil {
		t.Fatalf("choice: %v", err)
	}
	if choice.Prompt != "Open the door?" || choice.WindowMS != 0 {
		t.Fatalf("choice = %+v", choice)
	}

	if _, err := NormalizeChoice(Choice{
		VideoID:  "v1",
		AtMS:     2000,
		Kind:     "quick_time",
		WindowMS: 500,
		Options: []Option{
			{Label: "Jump", NextVideoID: "v2"},
			{Label: "Miss", NextVideoID: "v3", Miss: true},
		},
	}, videos); err != nil {
		t.Fatalf("quick time: %v", err)
	}

	if _, err := NormalizeChoice(Choice{
		VideoID: "v1",
		AtMS:    2000,
		Kind:    "quick_time",
		Options: []Option{
			{Label: "Jump", NextVideoID: "v2"},
			{Label: "Stay", NextVideoID: "v3"},
		},
	}, videos); !errors.Is(err, ErrInvalid) {
		t.Fatalf("quick time without miss error = %v", err)
	}

	if _, err := NormalizeChoice(Choice{
		VideoID:  "v1",
		AtMS:     2000,
		Kind:     "quick_time",
		WindowMS: math.MaxInt64,
		Options: []Option{
			{Label: "Jump", NextVideoID: "v2"},
			{Label: "Miss", NextVideoID: "v3", Miss: true},
		},
	}, videos); !errors.Is(err, ErrInvalid) {
		t.Fatalf("overflowing window error = %v", err)
	}
}

func TestVideoInUseAndChoicesFit(t *testing.T) {
	tale := Story{
		Videos: []Video{
			{ID: "v1", DurationMS: 2000},
			{ID: "v2", DurationMS: 2000},
			{ID: "v3", DurationMS: 2000},
		},
		Choices: []Choice{{
			VideoID: "v1",
			AtMS:    1500,
			Kind:    "choice",
			Options: []Option{
				{Label: "Yes", NextVideoID: "v2"},
				{Label: "No", NextVideoID: "v3"},
			},
		}},
	}
	if !videoInUse(tale, "v1") || !videoInUse(tale, "v2") || videoInUse(tale, "unused") {
		t.Fatal("expected choices to mark the videos they use")
	}
	if err := choicesFit(tale); err != nil {
		t.Fatalf("choices fit: %v", err)
	}
	tale.Videos[0].DurationMS = 1000
	if err := choicesFit(tale); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short replacement error = %v", err)
	}
}

func TestDurationExceededAvoidsOverflow(t *testing.T) {
	if !DurationExceeded(1000, math.MaxInt64) {
		t.Fatal("expected an overflowing duration to exceed the limit")
	}
	if DurationExceeded(2000, 2000) {
		t.Fatal("two short videos should fit")
	}
	if !DurationExceeded(180000, 180000) {
		t.Fatal("expected combined duration over 5 minutes")
	}
}
