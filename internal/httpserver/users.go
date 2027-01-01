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
	r.POST("/users/profile", setProfile(users))
}

type profileUpdate struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	BirthDate string `json:"birth_date"`
}

func setProfile(users user.Accounts) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input profileUpdate
		account, ok := loadUserForUpdate(c, users, &input)
		if !ok {
			return
		}
		if input.Username == "" && input.BirthDate == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "username or birth_date is required"})
			return
		}
		if input.Username != "" {
			username, err := user.NormalizeUsername(input.Username)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			account.Username = username
		}
		if input.BirthDate != "" {
			birthDate, err := user.NormalizeBirthDate(input.BirthDate, time.Now())
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			account.BirthDate = birthDate
		}
		account.UpdatedAt = time.Now().UTC()
		saveUser(c, users, account)
	}
}

func loadUserForUpdate(c *gin.Context, users user.Accounts, input *profileUpdate) (user.User, bool) {
	if users == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "user storage is unavailable"})
		return user.User{}, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSignupBody)
	if err := c.ShouldBindJSON(input); err != nil {
		writeBindError(c, err, "id and username or birth_date are required")
		return user.User{}, false
	}
	if input.ID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id and username or birth_date are required"})
		return user.User{}, false
	}

	account, found, err := users.FindByID(c.Request.Context(), input.ID)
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
