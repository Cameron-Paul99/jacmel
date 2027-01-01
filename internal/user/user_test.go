package user

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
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
}

func TestNewRejectsInvalidSignup(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []Signup{
		{Email: "not-an-email", Username: "ada_lovelace", Password: "correct-horse", BirthDate: "1815-12-10"},
		{Email: "ada@example.com", Username: "a", Password: "correct-horse", BirthDate: "1815-12-10"},
		{Email: "ada@example.com", Username: "ada_lovelace", Password: "short", BirthDate: "1815-12-10"},
		{Email: "ada@example.com", Username: "ada_lovelace", Password: "correct-horse", BirthDate: "12/10/1815"},
		{Email: "ada@example.com", Username: "ada_lovelace", Password: "correct-horse", BirthDate: "2027-01-02"},
	}
	for _, input := range cases {
		if _, err := New(input, now); !errors.Is(err, ErrInvalid) {
			t.Fatalf("New(%+v) error = %v, want invalid", input, err)
		}
	}
}
