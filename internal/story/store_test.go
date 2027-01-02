package story

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
}
