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

	"github.com/Cameron-Paul99/jacmel/internal/auth"
)

var (
	ErrInvalid      = errors.New("invalid user")
	ErrDuplicate    = errors.New("email or username already exists")
	ErrConflict     = errors.New("account cannot be linked")
	ErrNotFound     = errors.New("user not found")
	usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{3,30}$`)
)

// User is the stored account record. More profile fields can be added later.
type User struct {
	ID            string      `bson:"-" json:"id"`
	Email         string      `bson:"email,omitempty" json:"email,omitempty"`
	Username      string      `bson:"username,omitempty" json:"username,omitempty"`
	PasswordHash  string      `bson:"password_hash,omitempty" json:"-"`
	BirthDate     string      `bson:"birth_date,omitempty" json:"birth_date,omitempty"`
	Name          string      `bson:"name,omitempty" json:"name,omitempty"`
	GivenName     string      `bson:"given_name,omitempty" json:"given_name,omitempty"`
	FamilyName    string      `bson:"family_name,omitempty" json:"family_name,omitempty"`
	Picture       string      `bson:"picture,omitempty" json:"picture,omitempty"`
	Locale        string      `bson:"locale,omitempty" json:"locale,omitempty"`
	EmailVerified bool        `bson:"email_verified,omitempty" json:"email_verified,omitempty"`
	PrivateEmail  bool        `bson:"private_email,omitempty" json:"private_email,omitempty"`
	GoogleSubject string      `bson:"google_subject,omitempty" json:"-"`
	AppleSubject  string      `bson:"apple_subject,omitempty" json:"-"`
	Permissions   Permissions `bson:"permissions,omitempty" json:"permissions,omitempty"`
	Provider      string      `bson:"-" json:"provider,omitempty"`
	Subject       string      `bson:"-" json:"subject,omitempty"`
	CreatedAt     time.Time   `bson:"created_at" json:"created_at"`
	UpdatedAt     time.Time   `bson:"updated_at" json:"updated_at"`
}

// ProfilePatch is the profile fields to change.
// A nil field is left unchanged.
type ProfilePatch struct {
	Username  *string
	BirthDate *string
}

func (p ProfilePatch) fields(now time.Time) (map[string]any, error) {
	if p.Username == nil && p.BirthDate == nil {
		return nil, fmt.Errorf("%w: username or birth_date is required", ErrInvalid)
	}
	set := map[string]any{"updated_at": now.UTC()}
	if p.Username != nil {
		set["username"] = *p.Username
	}
	if p.BirthDate != nil {
		set["birth_date"] = *p.BirthDate
	}
	return set, nil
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
	username, err = NormalizeUsername(username)
	if err != nil {
		return User{}, err
	}
	if utf8.RuneCountInString(input.Password) < 8 {
		return User{}, fmt.Errorf("%w: password must be at least 8 characters", ErrInvalid)
	}
	if len(input.Password) > 72 {
		return User{}, fmt.Errorf("%w: password must be at most 72 bytes", ErrInvalid)
	}
	birthDate, err = NormalizeBirthDate(birthDate, now)
	if err != nil {
		return User{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("hash password: %w", err)
	}

	created := now.UTC()
	return User{
		Email:        email,
		Username:     username,
		PasswordHash: string(hash),
		BirthDate:    birthDate,
		CreatedAt:    created,
		UpdatedAt:    created,
	}, nil
}

// CheckPassword reports whether password matches the stored hash.
func (u User) CheckPassword(password string) bool {
	if u.PasswordHash == "" || password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
}

// NormalizeUsername trims and checks a username.
func NormalizeUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if !usernamePattern.MatchString(username) {
		return "", fmt.Errorf("%w: username must be 3-30 letters, numbers, or underscores", ErrInvalid)
	}
	return username, nil
}

// NormalizeBirthDate checks a birth date in YYYY-MM-DD form.
func NormalizeBirthDate(birthDate string, now time.Time) (string, error) {
	birthDate = strings.TrimSpace(birthDate)
	parsedBirthDate, err := time.Parse("2006-01-02", birthDate)
	if err != nil {
		return "", fmt.Errorf("%w: birth_date must be YYYY-MM-DD", ErrInvalid)
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if parsedBirthDate.After(today) {
		return "", fmt.Errorf("%w: birth_date cannot be in the future", ErrInvalid)
	}
	return birthDate, nil
}

// NormalizeEmail lowercases and trims an email address.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ApplyIdentity copies Google or Apple profile details onto the user.
// Empty values are ignored so a later Apple login does not erase a name saved earlier.
// Only a verified provider email is stored, and an existing provider subject is not replaced.
func (u *User) ApplyIdentity(identity auth.Identity, now time.Time) error {
	if err := u.providerConflict(identity); err != nil {
		return err
	}
	if identity.EmailVerified {
		if email := NormalizeEmail(identity.Email); email != "" {
			u.Email = email
			u.EmailVerified = true
		}
	}
	if identity.Name != "" {
		u.Name = identity.Name
	}
	if identity.GivenName != "" {
		u.GivenName = identity.GivenName
	}
	if identity.FamilyName != "" {
		u.FamilyName = identity.FamilyName
	}
	if identity.Picture != "" {
		u.Picture = identity.Picture
	}
	if identity.Locale != "" {
		u.Locale = identity.Locale
	}
	if identity.PrivateEmail {
		u.PrivateEmail = true
	}
	switch identity.Provider {
	case "google":
		u.GoogleSubject = identity.Subject
	case "apple":
		u.AppleSubject = identity.Subject
	}
	u.RememberLogin(identity)
	u.UpdatedAt = now.UTC()
	if u.CreatedAt.IsZero() {
		u.CreatedAt = u.UpdatedAt
	}
	return nil
}

func (u *User) providerConflict(identity auth.Identity) error {
	switch identity.Provider {
	case "google":
		if u.GoogleSubject != "" && u.GoogleSubject != identity.Subject {
			return ErrConflict
		}
	case "apple":
		if u.AppleSubject != "" && u.AppleSubject != identity.Subject {
			return ErrConflict
		}
	}
	return nil
}

// RememberLogin copies the provider and subject from this login onto the user.
// Those fields are returned to the client and are not stored.
func (u *User) RememberLogin(identity auth.Identity) {
	u.Provider = identity.Provider
	u.Subject = identity.Subject
}

// CanLinkEmail reports whether a verified provider email may be attached to this account.
// Password signups do not verify email, so they are not linked automatically.
func (u User) CanLinkEmail(identity auth.Identity) bool {
	return identity.EmailVerified && u.EmailVerified && u.Email != "" && u.Email == NormalizeEmail(identity.Email)
}
