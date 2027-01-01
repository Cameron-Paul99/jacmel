package httpserver

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/Cameron-Paul99/jacmel/internal/user"
)

// dummyPasswordHash is compared when no account matches, so a missing user
// takes a similar amount of time to a wrong password.
var dummyPasswordHash = mustDummyHash()

type passwordLogin struct {
	Login    string `json:"login"`
	Email    string `json:"email"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func signIn(users user.Accounts) gin.HandlerFunc {
	return func(c *gin.Context) {
		if users == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "user storage is unavailable"})
			return
		}

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSignupBody)
		var input passwordLogin
		if err := c.ShouldBindJSON(&input); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request body is too large"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "username or email, and password, are required"})
			return
		}

		login := strings.TrimSpace(input.Login)
		if login == "" {
			login = strings.TrimSpace(input.Email)
		}
		if login == "" {
			login = strings.TrimSpace(input.Username)
		}
		if login == "" || input.Password == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "username or email, and password, are required"})
			return
		}

		account, found, err := users.FindByLogin(c.Request.Context(), login)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not sign in"})
			return
		}
		if !found || account.PasswordHash == "" {
			_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(input.Password))
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid login or password"})
			return
		}
		if !account.CheckPassword(input.Password) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid login or password"})
			return
		}
		c.JSON(http.StatusOK, account)
	}
}

func mustDummyHash() string {
	hash, err := bcrypt.GenerateFromPassword([]byte("dummy-password"), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	return string(hash)
}
