package httpserver

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Cameron-Paul99/jacmel/internal/user"
)

const maxSignupBody = 4 << 10

func registerUserRoutes(r *gin.Engine, users user.Accounts) {
	r.POST("/users", createUser(users))
}

func createUser(users user.Accounts) gin.HandlerFunc {
	return func(c *gin.Context) {
		if users == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "user storage is unavailable"})
			return
		}

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSignupBody)
		var input user.Signup
		if err := c.ShouldBindJSON(&input); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request body is too large"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "email, username, password, and birth_date are required"})
			return
		}

		account, err := user.New(input, time.Now())
		if errors.Is(err, user.ErrInvalid) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create user"})
			return
		}

		created, err := users.Create(c.Request.Context(), account)
		if errors.Is(err, user.ErrDuplicate) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create user"})
			return
		}
		c.JSON(http.StatusCreated, created)
	}
}
