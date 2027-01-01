package user

import (
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Cameron-Paul99/jacmel/internal/auth"
)

func TestNewHashesPassword(t *testing.T) {
	account, err := New(Signup{
		Email:     " Ada@Example.com ",
		Username:  "ada_lovelace",
		Password:  "correct-horse",
		BirthDate: "1815-12-10",
	}, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if account.Email != "ada@example.com" {
		t.Fatalf("email = %q", account.Email)
	}
	if account.PasswordHash == "correct-horse" || account.PasswordHash == "" {
		t.Fatal("password was not hashed")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte("correct-horse")); err != nil {
		t.Fatalf("hash does not match password: %v", err)
	}

	password := strings.Repeat("b", 72)
	if _, err := New(Signup{
		Email:     "ada@example.com",
		Username:  "ada_lovelace",
		Password:  password,
		BirthDate: "1815-12-10",
	}, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("72-byte password: %v", err)
	}
}

func TestNewRejectsInvalidSignup(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []Signup{
		{Email: "not-an-email", Username: "ada_lovelace", Password: "correct-horse", BirthDate: "1815-12-10"},
		{Email: "ada@example.com", Username: "a", Password: "correct-horse", BirthDate: "1815-12-10"},
		{Email: "ada@example.com", Username: "ada_lovelace", Password: "short", BirthDate: "1815-12-10"},
		{Email: "ada@example.com", Username: "ada_lovelace", Password: strings.Repeat("a", 73), BirthDate: "1815-12-10"},
		{Email: "ada@example.com", Username: "ada_lovelace", Password: "correct-horse", BirthDate: "12/10/1815"},
		{Email: "ada@example.com", Username: "ada_lovelace", Password: "correct-horse", BirthDate: "2027-01-02"},
	}
	for _, input := range cases {
		if _, err := New(input, now); !errors.Is(err, ErrInvalid) {
			t.Fatalf("New(%+v) error = %v, want invalid", input, err)
		}
	}
}

func TestApplyIdentityKeepsEarlierAppleName(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	var account User
	if err := account.ApplyIdentity(auth.Identity{
		Provider:      "apple",
		Subject:       "apple-user",
		Email:         "Ada@Example.com",
		EmailVerified: true,
		PrivateEmail:  true,
		Name:          "Ada Lovelace",
		GivenName:     "Ada",
		FamilyName:    "Lovelace",
	}, now); err != nil {
		t.Fatalf("ApplyIdentity: %v", err)
	}

	if err := account.ApplyIdentity(auth.Identity{
		Provider: "apple",
		Subject:  "apple-user",
	}, now.Add(time.Hour)); err != nil {
		t.Fatalf("ApplyIdentity: %v", err)
	}

	if account.Email != "ada@example.com" || account.Name != "Ada Lovelace" || account.GivenName != "Ada" || !account.PrivateEmail {
		t.Fatalf("user = %+v", account)
	}
	if account.AppleSubject != "apple-user" || account.Provider != "apple" || account.Subject != "apple-user" {
		t.Fatalf("apple identity = %+v", account)
	}

	if err := account.ApplyIdentity(auth.Identity{
		Provider: "apple",
		Subject:  "apple-other",
		Email:    "other@example.com",
	}, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("replaced subject error = %v, want conflict", err)
	}
	if err := account.ApplyIdentity(auth.Identity{
		Provider: "apple",
		Subject:  "apple-user",
		Email:    "unverified@example.com",
	}, now); err != nil {
		t.Fatalf("unverified email: %v", err)
	}
	if account.Email != "ada@example.com" || !account.EmailVerified {
		t.Fatalf("unverified email changed account = %+v", account)
	}
}
