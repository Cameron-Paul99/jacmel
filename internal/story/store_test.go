package story

import (
	"bytes"
	"context"
	"errors"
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
