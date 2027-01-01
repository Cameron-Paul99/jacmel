package user

import (
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalid      = errors.New("invalid user")
	ErrDuplicate    = errors.New("email or username already exists")
	usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{3,30}$`)
)

// User is the stored account record. More profile fields can be added later.
type User struct {
	ID           string    `bson:"-" json:"id"`
	Email        string    `bson:"email" json:"email"`
	Username     string    `bson:"username" json:"username"`
	PasswordHash string    `bson:"password_hash" json:"-"`
	BirthDate    string    `bson:"birth_date" json:"birth_date"`
	CreatedAt    time.Time `bson:"created_at" json:"created_at"`
}

// Signup is the account information accepted when creating a user.
type Signup struct {
	Email     string `json:"email"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	BirthDate string `json:"birth_date"`
}

// New builds a user with a hashed password from signup input.
func New(input Signup, now time.Time) (User, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))
	username := strings.TrimSpace(input.Username)
	birthDate := strings.TrimSpace(input.BirthDate)

	parsedEmail, err := mail.ParseAddress(email)
	if err != nil || parsedEmail.Address != email {
		return User{}, fmt.Errorf("%w: email is invalid", ErrInvalid)
	}
	if !usernamePattern.MatchString(username) {
		return User{}, fmt.Errorf("%w: username must be 3-30 letters, numbers, or underscores", ErrInvalid)
	}
	if utf8.RuneCountInString(input.Password) < 8 {
		return User{}, fmt.Errorf("%w: password must be at least 8 characters", ErrInvalid)
	}
	parsedBirthDate, err := time.Parse("2006-01-02", birthDate)
	if err != nil {
		return User{}, fmt.Errorf("%w: birth_date must be YYYY-MM-DD", ErrInvalid)
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if parsedBirthDate.After(today) {
		return User{}, fmt.Errorf("%w: birth_date cannot be in the future", ErrInvalid)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("hash password: %w", err)
	}

	return User{
		Email:        email,
		Username:     username,
		PasswordHash: string(hash),
		BirthDate:    birthDate,
		CreatedAt:    now.UTC(),
	}, nil
}
