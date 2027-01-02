package httpserver

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Cameron-Paul99/jacmel/internal/user"
)

type permissionRequest struct {
	ID string `json:"id"`
}

type permissionAsk struct {
	ID         string `json:"id"`
	Permission string `json:"permission"`
	Status     string `json:"status"`
	Ask        bool   `json:"ask"`
	Message    string `json:"message"`
}

func registerPermissionRoutes(r *gin.Engine, users user.Accounts) {
	r.POST("/permissions/camera", askPermission(users, user.PermissionCamera))
	r.POST("/permissions/audio", askPermission(users, user.PermissionAudio))
	r.POST("/permissions/notifications", askPermission(users, user.PermissionNotifications))
	r.POST("/permissions/location", askPermission(users, user.PermissionLocation))
}

func askPermission(users user.Accounts, name string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if users == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "user storage is unavailable"})
			return
		}

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSignupBody)
		var input permissionRequest
		if err := c.ShouldBindJSON(&input); err != nil {
			writeBindError(c, err, "id is required")
			return
		}
		if input.ID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "id is required"})
			return
		}

		saved, err := users.RequestPermission(c.Request.Context(), input.ID, name, time.Now())
		if errors.Is(err, user.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, user.ErrInvalid) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not request permission"})
			return
		}

		c.JSON(http.StatusOK, permissionAsk{
			ID:         saved.ID,
			Permission: name,
			Status:     user.PermissionRequested,
			Ask:        true,
			Message:    user.PermissionPrompt(name),
		})
	}
}
