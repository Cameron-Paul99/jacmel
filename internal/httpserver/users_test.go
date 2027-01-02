package httpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Cameron-Paul99/jacmel/internal/user"
)

func TestCreateUser(t *testing.T) {
	store := &user.MemoryStore{}
	body := []byte(`{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var created user.User
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if created.Email != "ada@example.com" || created.Username != "ada_lovelace" || created.BirthDate != "1815-12-10" {
		t.Fatalf("created user = %+v", created)
	}
	if created.PasswordHash != "" {
		t.Fatal("response included password hash")
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"permissions"`)) {
		t.Fatal("signup response included empty permissions")
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("correct-horse")) {
		t.Fatal("response included password")
	}
}

func TestCreateUserRejectsDuplicate(t *testing.T) {
	store := &user.MemoryStore{}
	body := []byte(`{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)

	first := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(first, req)
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d", first.Code)
	}

	second := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(second, req)
	if second.Code != http.StatusConflict {
		t.Fatalf("second status = %d, want %d", second.Code, http.StatusConflict)
	}
}

func TestCreateUserRejectsLongPassword(t *testing.T) {
	body := []byte(`{"email":"ada@example.com","username":"ada_lovelace","password":"` + strings.Repeat("a", 73) + `","birth_date":"1815-12-10"}`)
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, &user.MemoryStore{}, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("password must be at most 72 bytes")) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("bcrypt")) {
		t.Fatal("response included hashing error")
	}
}

func TestCreateUserRejectsLargeBody(t *testing.T) {
	body := []byte(`{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10","extra":"` + strings.Repeat("x", 5000) + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, &user.MemoryStore{}, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
}

func TestCreateUserRejectsInvalidBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader([]byte(`{"email":"ada@example.com"}`)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, &user.MemoryStore{}, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
