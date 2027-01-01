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
	r.POST("/users/username", setUsername(users))
	r.POST("/users/birth-date", setBirthDate(users))
}

type usernameUpdate struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type birthDateUpdate struct {
	ID        string `json:"id"`
	BirthDate string `json:"birth_date"`
}

func setUsername(users user.Accounts) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input usernameUpdate
		account, ok := loadUserForUpdate(c, users, &input, "id and username are required")
		if !ok {
			return
		}
		username, err := user.NormalizeUsername(input.Username)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		account.Username = username
		account.UpdatedAt = time.Now().UTC()
		saveUser(c, users, account)
	}
}

func setBirthDate(users user.Accounts) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input birthDateUpdate
		account, ok := loadUserForUpdate(c, users, &input, "id and birth_date are required")
		if !ok {
			return
		}
		birthDate, err := user.NormalizeBirthDate(input.BirthDate, time.Now())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		account.BirthDate = birthDate
		account.UpdatedAt = time.Now().UTC()
		saveUser(c, users, account)
	}
}

func loadUserForUpdate(c *gin.Context, users user.Accounts, input any, missing string) (user.User, bool) {
	if users == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "user storage is unavailable"})
		return user.User{}, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSignupBody)
	if err := c.ShouldBindJSON(input); err != nil {
		writeBindError(c, err, missing)
		return user.User{}, false
	}

	id := ""
	switch value := input.(type) {
	case *usernameUpdate:
		id = value.ID
	case *birthDateUpdate:
		id = value.ID
	}
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": missing})
		return user.User{}, false
	}

	account, found, err := users.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update user"})
		return user.User{}, false
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": user.ErrNotFound.Error()})
		return user.User{}, false
	}
	return account, true
}

func saveUser(c *gin.Context, users user.Accounts, account user.User) {
	saved, err := users.Save(c.Request.Context(), account)
	if errors.Is(err, user.ErrDuplicate) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if errors.Is(err, user.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not update user"})
		return
	}
	c.JSON(http.StatusOK, saved)
}

func writeBindError(c *gin.Context, err error, missing string) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request body is too large"})
		return
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": missing})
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
