package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Cameron-Paul99/jacmel/internal/story"
	"github.com/Cameron-Paul99/jacmel/internal/user"
)

type stubProber struct {
	durationMS int64
	err        error
}

func (s stubProber) DurationMS(context.Context, string) (int64, error) {
	return s.durationMS, s.err
}

type changingProber struct {
	durationMS *int64
}

func (p changingProber) DurationMS(context.Context, string) (int64, error) {
	return *p.durationMS, nil
}

func TestCreateStoryContent(t *testing.T) {
	users := &user.MemoryStore{}
	stories := &story.MemoryLibrary{}
	creator := createStoryUser(t, users, "creator")
	other := createStoryUser(t, users, "other")
	engine := New(nil, nil, nil, nil, users, stories, stubProber{durationMS: 2000})

	adventure := postStoryJSON(t, engine, "/adventures", map[string]any{
		"creator_id": creator.ID,
		"title":      "Harbor",
	}, http.StatusCreated)
	var createdAdventure story.Adventure
	decodeStoryJSON(t, adventure, &createdAdventure)

	firstBody := postStoryJSON(t, engine, "/stories", map[string]any{
		"creator_id":   creator.ID,
		"title":        "Dock",
		"adventure_id": createdAdventure.ID,
	}, http.StatusCreated)
	var first story.Story
	decodeStoryJSON(t, firstBody, &first)
	if first.Standalone || first.AdventureID != createdAdventure.ID || first.DurationMS != 0 {
		t.Fatalf("first story = %+v", first)
	}

	uploaded := uploadVideo(t, engine, first.ID, creator.ID, http.StatusCreated)
	decodeStoryJSON(t, uploaded, &first)
	if len(first.Videos) != 1 || first.StartVideoID != first.Videos[0].ID || first.DurationMS != 2000 {
		t.Fatalf("after first video = %+v", first)
	}
	secondVideo := uploadVideo(t, engine, first.ID, creator.ID, http.StatusCreated)
	decodeStoryJSON(t, secondVideo, &first)
	thirdVideo := uploadVideo(t, engine, first.ID, creator.ID, http.StatusCreated)
	decodeStoryJSON(t, thirdVideo, &first)
	if len(first.Videos) != 3 || first.DurationMS != 6000 {
		t.Fatalf("after three videos = %+v", first)
	}

	choiceBody := postStoryJSON(t, engine, "/stories/"+first.ID+"/choices", map[string]any{
		"creator_id": creator.ID,
		"video_id":   first.Videos[0].ID,
		"at_ms":      1200,
		"kind":       "choice",
		"prompt":     "Which pier?",
		"options": []map[string]any{
			{"label": "Left", "next_video_id": first.Videos[1].ID},
			{"label": "Right", "next_video_id": first.Videos[2].ID},
		},
	}, http.StatusCreated)
	decodeStoryJSON(t, choiceBody, &first)
	if len(first.Choices) != 1 || first.Choices[0].AtMS != 1200 || first.Choices[0].Kind != "choice" {
		t.Fatalf("choice = %+v", first.Choices)
	}

	qteBody := postStoryJSON(t, engine, "/stories/"+first.ID+"/choices", map[string]any{
		"creator_id": creator.ID,
		"video_id":   first.Videos[1].ID,
		"at_ms":      400,
		"kind":       "quick_time",
		"window_ms":  500,
		"options": []map[string]any{
			{"label": "Catch", "next_video_id": first.Videos[2].ID},
			{"label": "Missed", "next_video_id": first.Videos[0].ID, "miss": true},
		},
	}, http.StatusCreated)
	decodeStoryJSON(t, qteBody, &first)
	if len(first.Choices) != 2 || !first.Choices[1].Options[1].Miss {
		t.Fatalf("quick time = %+v", first.Choices)
	}

	continued := postStoryJSON(t, engine, "/stories", map[string]any{
		"creator_id":        creator.ID,
		"title":             "Market",
		"adventure_id":      createdAdventure.ID,
		"previous_story_id": first.ID,
	}, http.StatusCreated)
	var next story.Story
	decodeStoryJSON(t, continued, &next)
	if next.PreviousStoryID != first.ID {
		t.Fatalf("continuation = %+v", next)
	}

	postStoryJSON(t, engine, "/stories", map[string]any{
		"creator_id":        creator.ID,
		"title":             "Again",
		"adventure_id":      createdAdventure.ID,
		"previous_story_id": first.ID,
	}, http.StatusConflict)

	standaloneBody := postStoryJSON(t, engine, "/stories", map[string]any{
		"creator_id": creator.ID,
		"title":      "One clip",
		"standalone": true,
	}, http.StatusCreated)
	var standalone story.Story
	decodeStoryJSON(t, standaloneBody, &standalone)
	if !standalone.Standalone || standalone.AdventureID != "" {
		t.Fatalf("standalone = %+v", standalone)
	}

	uploadVideo(t, engine, first.ID, other.ID, http.StatusForbidden)
}

func TestStoryDurationLimit(t *testing.T) {
	users := &user.MemoryStore{}
	stories := &story.MemoryLibrary{}
	creator := createStoryUser(t, users, "timer")
	engine := New(nil, nil, nil, nil, users, stories, stubProber{durationMS: 180000})

	created := postStoryJSON(t, engine, "/stories", map[string]any{
		"creator_id": creator.ID,
		"title":      "Long",
		"standalone": true,
	}, http.StatusCreated)
	var tale story.Story
	decodeStoryJSON(t, created, &tale)

	uploadVideo(t, engine, tale.ID, creator.ID, http.StatusCreated)
	uploadVideo(t, engine, tale.ID, creator.ID, http.StatusBadRequest)
}

func TestStoryProbeUnavailable(t *testing.T) {
	users := &user.MemoryStore{}
	stories := &story.MemoryLibrary{}
	creator := createStoryUser(t, users, "probe")
	engine := New(nil, nil, nil, nil, users, stories, stubProber{err: story.ErrProbeUnavailable})

	created := postStoryJSON(t, engine, "/stories", map[string]any{
		"creator_id": creator.ID,
		"title":      "Probe",
		"standalone": true,
	}, http.StatusCreated)
	var tale story.Story
	decodeStoryJSON(t, created, &tale)
	uploadVideo(t, engine, tale.ID, creator.ID, http.StatusServiceUnavailable)
}

func TestEditStoryContent(t *testing.T) {
	users := &user.MemoryStore{}
	stories := &story.MemoryLibrary{}
	creator := createStoryUser(t, users, "editor")
	other := createStoryUser(t, users, "visitor")
	durationMS := int64(2000)
	engine := New(nil, nil, nil, nil, users, stories, changingProber{durationMS: &durationMS})

	created := postStoryJSON(t, engine, "/stories", map[string]any{
		"creator_id": creator.ID,
		"title":      "Edit me",
		"standalone": true,
	}, http.StatusCreated)
	var tale story.Story
	decodeStoryJSON(t, created, &tale)

	uploadVideo(t, engine, tale.ID, creator.ID, http.StatusCreated)
	uploadVideo(t, engine, tale.ID, creator.ID, http.StatusCreated)
	uploadVideo(t, engine, tale.ID, creator.ID, http.StatusCreated)
	reloaded := getStoryJSON(t, engine, "/stories/"+tale.ID, http.StatusOK)
	if bytes.Contains(reloaded, []byte(`"creator_id"`)) {
		t.Fatalf("public reload included creator_id: %s", reloaded)
	}
	var opened story.Story
	decodeStoryJSON(t, reloaded, &opened)
	if len(opened.Videos) != 3 || opened.DurationMS != 6000 || opened.CreatorID != "" {
		t.Fatalf("reloaded story = %+v", opened)
	}
	tale = opened

	played := getStoryBytes(t, engine, "/stories/"+tale.ID+"/videos/"+tale.Videos[0].ID, http.StatusOK)
	if string(played) != "fake-video" {
		t.Fatalf("played video = %q", played)
	}
	getStoryBytes(t, engine, "/stories/"+tale.ID+"/videos/missing", http.StatusNotFound)
	getStoryJSON(t, engine, "/stories/missing", http.StatusNotFound)

	choiceBody := postStoryJSON(t, engine, "/stories/"+tale.ID+"/choices", map[string]any{
		"creator_id": creator.ID,
		"video_id":   tale.Videos[0].ID,
		"at_ms":      1200,
		"kind":       "choice",
		"prompt":     "Which pier?",
		"options": []map[string]any{
			{"label": "Left", "next_video_id": tale.Videos[1].ID},
			{"label": "Right", "next_video_id": tale.Videos[2].ID},
		},
	}, http.StatusCreated)
	decodeStoryJSON(t, choiceBody, &tale)

	updatedChoice := putStoryJSON(t, engine, "/stories/"+tale.ID+"/choices/"+tale.Choices[0].ID, map[string]any{
		"creator_id": creator.ID,
		"video_id":   tale.Videos[0].ID,
		"at_ms":      800,
		"kind":       "quick_time",
		"prompt":     "Catch the rope",
		"window_ms":  400,
		"options": []map[string]any{
			{"label": "Catch", "next_video_id": tale.Videos[1].ID},
			{"label": "Missed", "next_video_id": tale.Videos[2].ID, "miss": true},
		},
	}, http.StatusOK)
	decodeStoryJSON(t, updatedChoice, &tale)
	if tale.Choices[0].Kind != "quick_time" || tale.Choices[0].AtMS != 800 || !tale.Choices[0].Options[1].Miss {
		t.Fatalf("updated choice = %+v", tale.Choices[0])
	}

	putStoryJSON(t, engine, "/stories/"+tale.ID+"/choices/"+tale.Choices[0].ID, map[string]any{
		"creator_id": other.ID,
		"video_id":   tale.Videos[0].ID,
		"at_ms":      800,
		"kind":       "choice",
		"options": []map[string]any{
			{"label": "Left", "next_video_id": tale.Videos[1].ID},
			{"label": "Right", "next_video_id": tale.Videos[2].ID},
		},
	}, http.StatusForbidden)

	durationMS = 1000
	replaceVideo(t, engine, tale.ID, tale.Videos[0].ID, creator.ID, http.StatusBadRequest)
	durationMS = 2000
	replaced := replaceVideo(t, engine, tale.ID, tale.Videos[0].ID, creator.ID, http.StatusOK)
	decodeStoryJSON(t, replaced, &tale)
	if tale.DurationMS != 6000 || tale.Videos[0].DurationMS != 2000 {
		t.Fatalf("replaced story = %+v", tale)
	}
	played = getStoryBytes(t, engine, "/stories/"+tale.ID+"/videos/"+tale.Videos[0].ID, http.StatusOK)
	if string(played) != "replacement-video" {
		t.Fatalf("replaced video = %q", played)
	}

	deleteVideo(t, engine, tale.ID, tale.Videos[1].ID, creator.ID, http.StatusConflict)
	uploadVideo(t, engine, tale.ID, creator.ID, http.StatusCreated)
	reloaded = getStoryJSON(t, engine, "/stories/"+tale.ID, http.StatusOK)
	decodeStoryJSON(t, reloaded, &tale)
	unusedID := tale.Videos[3].ID
	deleted := deleteVideo(t, engine, tale.ID, unusedID, creator.ID, http.StatusOK)
	decodeStoryJSON(t, deleted, &tale)
	if len(tale.Videos) != 3 || tale.DurationMS != 6000 {
		t.Fatalf("after delete = %+v", tale)
	}
	getStoryBytes(t, engine, "/stories/"+tale.ID+"/videos/"+unusedID, http.StatusNotFound)
	deleteVideo(t, engine, tale.ID, tale.Videos[2].ID, other.ID, http.StatusForbidden)
}

func createStoryUser(t *testing.T, users *user.MemoryStore, username string) user.User {
	t.Helper()
	account, err := user.New(user.Signup{
		Email:     username + "@example.com",
		Username:  username,
		Password:  "correct-horse",
		BirthDate: "1990-01-01",
	}, time.Now())
	if err != nil {
		t.Fatalf("user.New: %v", err)
	}
	saved, err := users.Create(context.Background(), account)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return saved
}

func postStoryJSON(t *testing.T, engine http.Handler, path string, payload map[string]any, want int) []byte {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s status = %d, body = %s, want %d", path, rec.Code, rec.Body.String(), want)
	}
	return rec.Body.Bytes()
}

func uploadVideo(t *testing.T, engine http.Handler, storyID, creatorID string, want int) []byte {
	t.Helper()
	return sendVideo(t, engine, http.MethodPost, "/stories/"+storyID+"/videos", creatorID, "fake-video", want)
}

func replaceVideo(t *testing.T, engine http.Handler, storyID, videoID, creatorID string, want int) []byte {
	t.Helper()
	return sendVideo(t, engine, http.MethodPut, "/stories/"+storyID+"/videos/"+videoID, creatorID, "replacement-video", want)
}

func sendVideo(t *testing.T, engine http.Handler, method, path, creatorID, contents string, want int) []byte {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("creator_id", creatorID); err != nil {
		t.Fatalf("creator field: %v", err)
	}
	part, err := writer.CreateFormFile("video", "clip.mp4")
	if err != nil {
		t.Fatalf("video field: %v", err)
	}
	if _, err := part.Write([]byte(contents)); err != nil {
		t.Fatalf("write video: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s status = %d, body = %s, want %d", path, rec.Code, rec.Body.String(), want)
	}
	return rec.Body.Bytes()
}

func putStoryJSON(t *testing.T, engine http.Handler, path string, payload map[string]any, want int) []byte {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s status = %d, body = %s, want %d", path, rec.Code, rec.Body.String(), want)
	}
	return rec.Body.Bytes()
}

func getStoryJSON(t *testing.T, engine http.Handler, path string, want int) []byte {
	t.Helper()
	return getStoryBytes(t, engine, path, want)
}

func getStoryBytes(t *testing.T, engine http.Handler, path string, want int) []byte {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s status = %d, body = %s, want %d", path, rec.Code, rec.Body.String(), want)
	}
	return rec.Body.Bytes()
}

func deleteVideo(t *testing.T, engine http.Handler, storyID, videoID, creatorID string, want int) []byte {
	t.Helper()
	path := "/stories/" + storyID + "/videos/" + videoID + "?creator_id=" + creatorID
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s status = %d, body = %s, want %d", path, rec.Code, rec.Body.String(), want)
	}
	return rec.Body.Bytes()
}

func decodeStoryJSON(t *testing.T, body []byte, dest any) {
	t.Helper()
	if err := json.Unmarshal(body, dest); err != nil {
		t.Fatalf("decode: %v", err)
	}
}
