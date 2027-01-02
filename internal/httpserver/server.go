package httpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Cameron-Paul99/jacmel/internal/auth"
	"github.com/Cameron-Paul99/jacmel/internal/story"
	"github.com/Cameron-Paul99/jacmel/internal/user"
)

// Pinger checks a dependency used by the health endpoint.
type Pinger interface {
	Ping(context.Context) error
}

// New returns the Gin engine for the jacmel backend.
// corsOrigins are extra browser origins allowed in addition to local loopback origins.
func New(logger *slog.Logger, login *auth.Service, corsOrigins []string, db Pinger, users user.Accounts, stories story.Library, prober story.Prober) *gin.Engine {
	if logger == nil {
		logger = slog.Default()
	}

	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.Use(corsMiddleware(corsOrigins))
	r.Use(requestLogger(logger))
	r.Use(gin.Recovery())

	r.GET("/healthz", healthz(db))
	r.GET("/", root)
	registerAuthRoutes(r, login, users)
	registerUserRoutes(r, users)
	registerPermissionRoutes(r, users)
	registerStoryRoutes(r, users, stories, prober)

	return r
}

func healthz(db Pinger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if db != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := db.Ping(ctx); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable", "mongodb": "down"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"status": "ok", "mongodb": "up"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}

func root(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"name":    "jacmel",
		"service": "backend",
	})
}

func registerAuthRoutes(r *gin.Engine, login *auth.Service, users user.Accounts) {
	r.GET("/auth/providers", func(c *gin.Context) {
		if login == nil {
			c.JSON(http.StatusOK, gin.H{"google": false, "apple": false})
			return
		}
		c.JSON(http.StatusOK, login.Providers())
	})
	r.GET("/auth/google/login", startLogin(login, "google"))
	r.GET("/auth/google/callback", finishLogin(login, users, "google"))
	r.GET("/auth/apple/login", startLogin(login, "apple"))
	r.GET("/auth/apple/callback", finishLogin(login, users, "apple"))
	r.POST("/auth/apple/callback", finishLogin(login, users, "apple"))
	r.POST("/auth/login", signIn(users))
}

func startLogin(login *auth.Service, provider string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if login == nil {
			writeAuthError(c, authNotConfigured(provider))
			return
		}
		authURL, err := login.StartURL(provider)
		if err != nil {
			writeAuthError(c, err)
			return
		}
		if wantsJSON(c) {
			c.JSON(http.StatusOK, gin.H{"authorization_url": authURL})
			return
		}
		c.Redirect(http.StatusFound, authURL)
	}
}

func finishLogin(login *auth.Service, users user.Accounts, provider string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if login == nil {
			writeAuthError(c, authNotConfigured(provider))
			return
		}
		if errMsg := firstNonEmpty(c.Query("error"), c.PostForm("error")); errMsg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": errMsg})
			return
		}

		identity, err := login.Complete(
			c.Request.Context(),
			provider,
			firstNonEmpty(c.Query("code"), c.PostForm("code")),
			firstNonEmpty(c.Query("state"), c.PostForm("state")),
			c.PostForm("user"),
		)
		if err != nil {
			writeAuthError(c, err)
			return
		}
		if users == nil {
			c.JSON(http.StatusOK, identity)
			return
		}

		account, err := users.UpsertIdentity(c.Request.Context(), identity, time.Now())
		if errors.Is(err, user.ErrDuplicate) || errors.Is(err, user.ErrConflict) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not save user"})
			return
		}
		c.JSON(http.StatusOK, account)
	}
}

func writeAuthError(c *gin.Context, err error) {
	status := http.StatusBadRequest
	if auth.IsNotConfigured(err) || strings.HasSuffix(err.Error(), "login is not configured") {
		status = http.StatusServiceUnavailable
	}
	c.JSON(status, gin.H{"error": err.Error()})
}

func wantsJSON(c *gin.Context) bool {
	return c.Query("format") == "json" || strings.Contains(c.GetHeader("Accept"), "application/json")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func authNotConfigured(provider string) error {
	return errors.New(provider + " login is not configured")
}

func requestLogger(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		logger.Info("request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"duration", time.Since(start),
		)
	}
}
