package story

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

func TestFFprobeDuration(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "color=c=black:s=160x120:d=1", "-pix_fmt", "yuv420p", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v (%s)", err, out)
	}
	ms, err := FFprobe{}.DurationMS(context.Background(), path)
	if err != nil {
		t.Fatalf("DurationMS: %v", err)
	}
	if ms < 900 || ms > 1100 {
		t.Fatalf("duration = %d, want about 1000", ms)
	}

	audio := filepath.Join(t.TempDir(), "tone.wav")
	cmd = exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "sine=frequency=1000:duration=1", audio)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg audio: %v (%s)", err, out)
	}
	if _, err := (FFprobe{}).DurationMS(context.Background(), audio); !errors.Is(err, ErrInvalid) {
		t.Fatalf("audio probe error = %v, want invalid", err)
	}

	cover := filepath.Join(t.TempDir(), "cover.jpg")
	cmd = exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "color=c=red:s=64x64:d=1", "-frames:v", "1", cover)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg cover: %v (%s)", err, out)
	}
	song := filepath.Join(t.TempDir(), "song.mp3")
	cmd = exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-i", cover, "-map", "0:a", "-map", "1:v", "-c:a", "libmp3lame", "-c:v", "mjpeg", "-disposition:v", "attached_pic", song)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg song: %v (%s)", err, out)
	}
	if _, err := (FFprobe{}).DurationMS(context.Background(), song); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cover art probe error = %v, want invalid", err)
	}
}

func TestFFprobeUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := FFprobe{}.DurationMS(context.Background(), "clip.mp4")
	if !errors.Is(err, ErrProbeUnavailable) {
		t.Fatalf("missing ffprobe error = %v", err)
	}
}

func TestMongoStoryUpload(t *testing.T) {
	uri := os.Getenv("MONGO_URI")
	if uri == "" {
		uri = "mongodb://127.0.0.1:27017/jacmel_story_test"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Skipf("mongo: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	if err := client.Ping(ctx, readpref.Primary()); err != nil {
		t.Skipf("local MongoDB is not reachable: %v", err)
	}

	db := client.Database("jacmel_story_test")
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
	})
	store := NewStore(db)
	if err := store.EnsureIndexes(ctx); err != nil {
		t.Fatalf("indexes: %v", err)
	}

	adventure, err := store.CreateAdventure(ctx, Adventure{CreatorID: "creator", Title: "Harbor", CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatalf("adventure: %v", err)
	}
	tale, err := store.CreateStory(ctx, Story{
		CreatorID:   "creator",
		Title:       "Dock",
		AdventureID: adventure.ID,
		Videos:      []Video{},
		Choices:     []Choice{},
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("story: %v", err)
	}
	updated, err := store.AddVideo(ctx, tale.ID, Video{Filename: "clip.mp4", ContentType: "video/mp4", DurationMS: 1000}, bytes.NewReader([]byte("video-bytes")), false, time.Now())
	if err != nil {
		t.Fatalf("video: %v", err)
	}
	if len(updated.Videos) != 1 || updated.Videos[0].FileID == "" || updated.DurationMS != 1000 {
		t.Fatalf("updated = %+v", updated)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.AddVideo(ctx, tale.ID, Video{Filename: "clip.mp4", ContentType: "video/mp4", DurationMS: 1000}, bytes.NewReader([]byte("video-bytes")), false, time.Now())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent video: %v", err)
		}
	}
	saved, found, err := store.FindStory(ctx, tale.ID)
	if err != nil || !found {
		t.Fatalf("reload story: found=%v err=%v", found, err)
	}
	if len(saved.Videos) != 3 || saved.DurationMS != 3000 {
		t.Fatalf("after concurrent uploads = %+v", saved)
	}

	video, body, err := store.OpenVideo(ctx, tale.ID, saved.Videos[0].ID)
	if err != nil {
		t.Fatalf("open video: %v", err)
	}
	got, err := io.ReadAll(body)
	_ = body.Close()
	if err != nil || string(got) != "video-bytes" || video.ID != saved.Videos[0].ID {
		t.Fatalf("opened video = %q %v id=%s", got, err, video.ID)
	}

	withChoice, err := store.AddChoice(ctx, tale.ID, Choice{
		VideoID: saved.Videos[0].ID,
		AtMS:    400,
		Kind:    "choice",
		Options: []Option{
			{Label: "Left", NextVideoID: saved.Videos[1].ID},
			{Label: "Right", NextVideoID: saved.Videos[2].ID},
		},
	}, time.Now())
	if err != nil {
		t.Fatalf("choice: %v", err)
	}
	edited, err := store.UpdateChoice(ctx, tale.ID, withChoice.Choices[0].ID, Choice{
		VideoID:  saved.Videos[0].ID,
		AtMS:     200,
		Kind:     "quick_time",
		WindowMS: 300,
		Options: []Option{
			{Label: "Jump", NextVideoID: saved.Videos[1].ID},
			{Label: "Miss", NextVideoID: saved.Videos[2].ID, Miss: true},
		},
	}, time.Now())
	if err != nil {
		t.Fatalf("update choice: %v", err)
	}
	if edited.Choices[0].Kind != "quick_time" || edited.Choices[0].ID != withChoice.Choices[0].ID {
		t.Fatalf("edited choice = %+v", edited.Choices[0])
	}
	if _, err := store.DeleteVideo(ctx, tale.ID, saved.Videos[1].ID, time.Now()); !errors.Is(err, ErrInUse) {
		t.Fatalf("delete used video error = %v", err)
	}
	replaced, err := store.ReplaceVideo(ctx, tale.ID, saved.Videos[0].ID, Video{Filename: "next.mp4", ContentType: "video/mp4", DurationMS: 1500}, bytes.NewReader([]byte("replacement-bytes")), false, time.Now())
	if err != nil {
		t.Fatalf("replace video: %v", err)
	}
	if replaced.DurationMS != 3500 {
		t.Fatalf("replaced duration = %d", replaced.DurationMS)
	}
	_, body, err = store.OpenVideo(ctx, tale.ID, saved.Videos[0].ID)
	if err != nil {
		t.Fatalf("open replaced video: %v", err)
	}
	got, err = io.ReadAll(body)
	_ = body.Close()
	if err != nil || string(got) != "replacement-bytes" {
		t.Fatalf("replaced bytes = %q %v", got, err)
	}
	extra, err := store.AddVideo(ctx, tale.ID, Video{Filename: "extra.mp4", ContentType: "video/mp4", DurationMS: 500}, bytes.NewReader([]byte("extra")), false, time.Now())
	if err != nil {
		t.Fatalf("extra video: %v", err)
	}
	removedID := extra.Videos[len(extra.Videos)-1].ID
	deleted, err := store.DeleteVideo(ctx, tale.ID, removedID, time.Now())
	if err != nil {
		t.Fatalf("delete video: %v", err)
	}
	if len(deleted.Videos) != 3 || deleted.DurationMS != 3500 {
		t.Fatalf("after delete = %+v", deleted)
	}
	if _, _, err := store.OpenVideo(ctx, tale.ID, removedID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("open deleted video error = %v", err)
	}

	continued, err := store.CreateStory(ctx, Story{
		CreatorID:       "creator",
		Title:           "Market",
		AdventureID:     adventure.ID,
		PreviousStoryID: strings.ToUpper(tale.ID),
		Videos:          []Video{},
		Choices:         []Choice{},
	})
	if err != nil {
		t.Fatalf("continuation: %v", err)
	}
	if continued.PreviousStoryID != tale.ID {
		t.Fatalf("stored previous id = %q, want %q", continued.PreviousStoryID, tale.ID)
	}
	_, err = store.CreateStory(ctx, Story{
		CreatorID:       "creator",
		Title:           "Again",
		AdventureID:     adventure.ID,
		PreviousStoryID: tale.ID,
		Videos:          []Video{},
		Choices:         []Choice{},
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("second continuation error = %v, want conflict", err)
	}
}
