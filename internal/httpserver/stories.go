package httpserver

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Cameron-Paul99/jacmel/internal/story"
	"github.com/Cameron-Paul99/jacmel/internal/user"
)

const (
	maxStoryBody   = 16 << 10
	maxVideoUpload = 100 << 20
)

func registerStoryRoutes(r *gin.Engine, users user.Accounts, stories story.Library, prober story.Prober) {
	r.POST("/adventures", createAdventure(users, stories))
	r.POST("/stories", createStory(users, stories))
	r.GET("/stories/:id", getStory(stories))
	r.POST("/stories/:id/videos", addStoryVideo(users, stories, prober))
	r.GET("/stories/:id/videos/:videoID", playStoryVideo(stories))
	r.PUT("/stories/:id/videos/:videoID", replaceStoryVideo(users, stories, prober))
	r.DELETE("/stories/:id/videos/:videoID", deleteStoryVideo(users, stories))
	r.POST("/stories/:id/choices", addStoryChoice(users, stories))
	r.PUT("/stories/:id/choices/:choiceID", updateStoryChoice(users, stories))
}

type adventureCreate struct {
	CreatorID string `json:"creator_id"`
	Title     string `json:"title"`
}

type storyCreate struct {
	CreatorID       string `json:"creator_id"`
	Title           string `json:"title"`
	Standalone      bool   `json:"standalone"`
	AdventureID     string `json:"adventure_id"`
	PreviousStoryID string `json:"previous_story_id"`
}

type choiceCreate struct {
	CreatorID string         `json:"creator_id"`
	VideoID   string         `json:"video_id"`
	AtMS      int64          `json:"at_ms"`
	Kind      string         `json:"kind"`
	Prompt    string         `json:"prompt"`
	WindowMS  int64          `json:"window_ms"`
	Options   []story.Option `json:"options"`
}

func createAdventure(users user.Accounts, stories story.Library) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !contentReady(c, users, stories) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxStoryBody)
		var input adventureCreate
		if err := c.ShouldBindJSON(&input); err != nil {
			writeBindError(c, err, "creator_id and title are required")
			return
		}
		account, ok := requireCreator(c, users, input.CreatorID)
		if !ok {
			return
		}
		adventure, err := story.NewAdventure(account.ID, input.Title, time.Now())
		if err != nil {
			writeStoryError(c, err)
			return
		}
		created, err := stories.CreateAdventure(c.Request.Context(), adventure)
		if err != nil {
			writeStoryError(c, err)
			return
		}
		c.JSON(http.StatusCreated, created)
	}
}

func createStory(users user.Accounts, stories story.Library) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !contentReady(c, users, stories) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxStoryBody)
		var input storyCreate
		if err := c.ShouldBindJSON(&input); err != nil {
			writeBindError(c, err, "creator_id and title are required")
			return
		}
		account, ok := requireCreator(c, users, input.CreatorID)
		if !ok {
			return
		}
		createdStory, err := story.NewStory(account.ID, input.Title, input.Standalone, input.AdventureID, input.PreviousStoryID, time.Now())
		if err != nil {
			writeStoryError(c, err)
			return
		}
		created, err := stories.CreateStory(c.Request.Context(), createdStory)
		if err != nil {
			writeStoryError(c, err)
			return
		}
		c.JSON(http.StatusCreated, created)
	}
}

func addStoryVideo(users user.Accounts, stories story.Library, prober story.Prober) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !contentReady(c, users, stories) {
			return
		}
		if prober == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "video probing is unavailable"})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxVideoUpload+1<<20)
		defer func() {
			if c.Request.MultipartForm != nil {
				_ = c.Request.MultipartForm.RemoveAll()
			}
		}()
		if err := c.Request.ParseMultipartForm(maxVideoUpload); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) || strings.Contains(err.Error(), "request body too large") {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video upload is too large"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "creator_id and a video file are required"})
			return
		}

		account, ok := requireCreator(c, users, c.PostForm("creator_id"))
		if !ok {
			return
		}
		existing, found, err := stories.FindStory(c.Request.Context(), c.Param("id"))
		if err != nil {
			writeStoryError(c, err)
			return
		}
		if !found {
			c.JSON(http.StatusNotFound, gin.H{"error": story.ErrNotFound.Error()})
			return
		}
		if !strings.EqualFold(existing.CreatorID, account.ID) {
			writeStoryError(c, story.ErrForbidden)
			return
		}

		header, err := c.FormFile("video")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "creator_id and a video file are required"})
			return
		}
		if header.Size > maxVideoUpload {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video upload is too large"})
			return
		}
		file, err := header.Open()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "video file could not be read"})
			return
		}
		defer file.Close()

		tmp, err := os.CreateTemp("", "jacmel-video-*")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read video"})
			return
		}
		defer func() {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}()
		written, err := io.Copy(tmp, io.LimitReader(file, maxVideoUpload+1))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "video file could not be read"})
			return
		}
		if written > maxVideoUpload {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video upload is too large"})
			return
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read video"})
			return
		}

		probeCtx, cancel := contextWithProbeTimeout(c)
		defer cancel()
		durationMS, err := prober.DurationMS(probeCtx, tmp.Name())
		if err != nil {
			writeStoryError(c, err)
			return
		}
		if story.DurationExceeded(existing.DurationMS, durationMS) {
			writeStoryError(c, story.ErrTooLong)
			return
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read video"})
			return
		}

		contentType := header.Header.Get("Content-Type")
		if contentType == "" || contentType == "application/octet-stream" {
			contentType = "video/mp4"
		}
		updated, err := stories.AddVideo(c.Request.Context(), existing.ID, story.Video{
			Filename:    header.Filename,
			ContentType: contentType,
			DurationMS:  durationMS,
		}, tmp, c.PostForm("start") == "true", time.Now())
		if err != nil {
			writeStoryError(c, err)
			return
		}
		c.JSON(http.StatusCreated, updated)
	}
}

func getStory(stories story.Library) gin.HandlerFunc {
	return func(c *gin.Context) {
		if stories == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "story storage is unavailable"})
			return
		}
		storyRecord, found, err := stories.FindStory(c.Request.Context(), c.Param("id"))
		if err != nil {
			writeStoryError(c, err)
			return
		}
		if !found {
			c.JSON(http.StatusNotFound, gin.H{"error": story.ErrNotFound.Error()})
			return
		}
		storyRecord.CreatorID = ""
		c.JSON(http.StatusOK, storyRecord)
	}
}

func playStoryVideo(stories story.Library) gin.HandlerFunc {
	return func(c *gin.Context) {
		if stories == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "story storage is unavailable"})
			return
		}
		video, body, err := stories.OpenVideo(c.Request.Context(), c.Param("id"), c.Param("videoID"))
		if err != nil {
			writeStoryError(c, err)
			return
		}
		if body == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": story.ErrNotFound.Error()})
			return
		}
		defer body.Close()
		data, err := io.ReadAll(body)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read video"})
			return
		}
		contentType := video.ContentType
		if contentType == "" {
			contentType = "video/mp4"
		}
		c.Header("Content-Type", contentType)
		c.Header("Accept-Ranges", "bytes")
		http.ServeContent(c.Writer, c.Request, video.Filename, time.Time{}, bytes.NewReader(data))
	}
}

func replaceStoryVideo(users user.Accounts, stories story.Library, prober story.Prober) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !contentReady(c, users, stories) {
			return
		}
		if prober == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "video probing is unavailable"})
			return
		}
		header, tmp, ok := parseVideoUpload(c)
		if !ok {
			return
		}
		defer func() {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}()
		existing, ok := authorizeStoryCreator(c, users, stories, c.PostForm("creator_id"))
		if !ok {
			return
		}
		durationMS, ok := probeUploadedVideo(c, prober, tmp)
		if !ok {
			return
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read video"})
			return
		}
		contentType := header.Header.Get("Content-Type")
		if contentType == "" || contentType == "application/octet-stream" {
			contentType = "video/mp4"
		}
		updated, err := stories.ReplaceVideo(c.Request.Context(), existing.ID, c.Param("videoID"), story.Video{
			Filename:    header.Filename,
			ContentType: contentType,
			DurationMS:  durationMS,
		}, tmp, c.PostForm("start") == "true", time.Now())
		if err != nil {
			writeStoryError(c, err)
			return
		}
		c.JSON(http.StatusOK, updated)
	}
}

func deleteStoryVideo(users user.Accounts, stories story.Library) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !contentReady(c, users, stories) {
			return
		}
		existing, ok := authorizeStoryCreator(c, users, stories, c.Query("creator_id"))
		if !ok {
			return
		}
		updated, err := stories.DeleteVideo(c.Request.Context(), existing.ID, c.Param("videoID"), time.Now())
		if err != nil {
			writeStoryError(c, err)
			return
		}
		c.JSON(http.StatusOK, updated)
	}
}

func updateStoryChoice(users user.Accounts, stories story.Library) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !contentReady(c, users, stories) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxStoryBody)
		var input choiceCreate
		if err := c.ShouldBindJSON(&input); err != nil {
			writeBindError(c, err, "creator_id, video_id, at_ms, kind, and options are required")
			return
		}
		existing, ok := authorizeStoryCreator(c, users, stories, input.CreatorID)
		if !ok {
			return
		}
		updated, err := stories.UpdateChoice(c.Request.Context(), existing.ID, c.Param("choiceID"), story.Choice{
			VideoID:  input.VideoID,
			AtMS:     input.AtMS,
			Kind:     input.Kind,
			Prompt:   input.Prompt,
			WindowMS: input.WindowMS,
			Options:  input.Options,
		}, time.Now())
		if err != nil {
			writeStoryError(c, err)
			return
		}
		c.JSON(http.StatusOK, updated)
	}
}

func addStoryChoice(users user.Accounts, stories story.Library) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !contentReady(c, users, stories) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxStoryBody)
		var input choiceCreate
		if err := c.ShouldBindJSON(&input); err != nil {
			writeBindError(c, err, "creator_id, video_id, at_ms, kind, and options are required")
			return
		}
		account, ok := requireCreator(c, users, input.CreatorID)
		if !ok {
			return
		}
		existing, found, err := stories.FindStory(c.Request.Context(), c.Param("id"))
		if err != nil {
			writeStoryError(c, err)
			return
		}
		if !found {
			c.JSON(http.StatusNotFound, gin.H{"error": story.ErrNotFound.Error()})
			return
		}
		if !strings.EqualFold(existing.CreatorID, account.ID) {
			writeStoryError(c, story.ErrForbidden)
			return
		}
		updated, err := stories.AddChoice(c.Request.Context(), existing.ID, story.Choice{
			VideoID:  input.VideoID,
			AtMS:     input.AtMS,
			Kind:     input.Kind,
			Prompt:   input.Prompt,
			WindowMS: input.WindowMS,
			Options:  input.Options,
		}, time.Now())
		if err != nil {
			writeStoryError(c, err)
			return
		}
		c.JSON(http.StatusCreated, updated)
	}
}

func authorizeStoryCreator(c *gin.Context, users user.Accounts, stories story.Library, creatorID string) (story.Story, bool) {
	account, ok := requireCreator(c, users, creatorID)
	if !ok {
		return story.Story{}, false
	}
	existing, found, err := stories.FindStory(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeStoryError(c, err)
		return story.Story{}, false
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": story.ErrNotFound.Error()})
		return story.Story{}, false
	}
	if !strings.EqualFold(existing.CreatorID, account.ID) {
		writeStoryError(c, story.ErrForbidden)
		return story.Story{}, false
	}
	return existing, true
}

func parseVideoUpload(c *gin.Context) (*multipart.FileHeader, *os.File, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxVideoUpload+1<<20)
	defer func() {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
	}()
	if err := c.Request.ParseMultipartForm(maxVideoUpload); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) || strings.Contains(err.Error(), "request body too large") {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video upload is too large"})
			return nil, nil, false
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "creator_id and a video file are required"})
		return nil, nil, false
	}
	header, err := c.FormFile("video")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "creator_id and a video file are required"})
		return nil, nil, false
	}
	if header.Size > maxVideoUpload {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video upload is too large"})
		return nil, nil, false
	}
	file, err := header.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "video file could not be read"})
		return nil, nil, false
	}
	defer file.Close()

	tmp, err := os.CreateTemp("", "jacmel-video-*")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read video"})
		return nil, nil, false
	}
	written, err := io.Copy(tmp, io.LimitReader(file, maxVideoUpload+1))
	if err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		c.JSON(http.StatusBadRequest, gin.H{"error": "video file could not be read"})
		return nil, nil, false
	}
	if written > maxVideoUpload {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video upload is too large"})
		return nil, nil, false
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not read video"})
		return nil, nil, false
	}
	return header, tmp, true
}

func probeUploadedVideo(c *gin.Context, prober story.Prober, tmp *os.File) (int64, bool) {
	probeCtx, cancel := contextWithProbeTimeout(c)
	defer cancel()
	durationMS, err := prober.DurationMS(probeCtx, tmp.Name())
	if err != nil {
		writeStoryError(c, err)
		return 0, false
	}
	return durationMS, true
}

func contentReady(c *gin.Context, users user.Accounts, stories story.Library) bool {
	if users == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "user storage is unavailable"})
		return false
	}
	if stories == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "story storage is unavailable"})
		return false
	}
	return true
}

func requireCreator(c *gin.Context, users user.Accounts, creatorID string) (user.User, bool) {
	creatorID = strings.TrimSpace(creatorID)
	if creatorID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "creator_id is required"})
		return user.User{}, false
	}
	account, found, err := users.FindByID(c.Request.Context(), creatorID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not load creator"})
		return user.User{}, false
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "creator not found"})
		return user.User{}, false
	}
	return account, true
}

func contextWithProbeTimeout(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), story.ProbeTimeout)
}

func writeStoryError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, story.ErrInvalid), errors.Is(err, story.ErrTooLong):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, story.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, story.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, story.ErrConflict), errors.Is(err, story.ErrBusy), errors.Is(err, story.ErrInUse):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, story.ErrProbeUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save story"})
	}
}
