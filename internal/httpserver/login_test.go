package httpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Cameron-Paul99/jacmel/internal/user"
)

func TestPasswordLogin(t *testing.T) {
	store := &user.MemoryStore{}
	signup := []byte(`{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)
	created := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(signup))
	req.Header.Set("Content-Type", "application/json")
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(created, req)
	if created.Code != http.StatusCreated {
		t.Fatalf("signup status = %d, body = %s", created.Code, created.Body.String())
	}

	for _, login := range []string{"ada@example.com", "ada_lovelace", "Ada@Example.com"} {
		body, err := json.Marshal(map[string]string{"login": login, "password": "correct-horse"})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		rec := httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login %q status = %d, body = %s", login, rec.Code, rec.Body.String())
		}
		var account user.User
		if err := json.Unmarshal(rec.Body.Bytes(), &account); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if account.Username != "ada_lovelace" || account.Email != "ada@example.com" {
			t.Fatalf("login %q user = %+v", login, account)
		}
		if bytes.Contains(rec.Body.Bytes(), []byte("correct-horse")) || bytes.Contains(rec.Body.Bytes(), []byte("password_hash")) {
			t.Fatal("login response included a password")
		}
	}
}

func TestPasswordLoginAcceptsEmailOrUsernameField(t *testing.T) {
	store := &user.MemoryStore{}
	signup := []byte(`{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(signup))
	req.Header.Set("Content-Type", "application/json")
	created := httptest.NewRecorder()
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(created, req)
	if created.Code != http.StatusCreated {
		t.Fatalf("signup status = %d", created.Code)
	}

	for _, body := range [][]byte{
		[]byte(`{"email":"ada@example.com","password":"correct-horse"}`),
		[]byte(`{"username":"ada_lovelace","password":"correct-horse"}`),
	} {
		rec := httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
	}
}

func TestPasswordLoginRejectsBadCredentials(t *testing.T) {
	store := &user.MemoryStore{}
	signup := []byte(`{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(signup))
	req.Header.Set("Content-Type", "application/json")
	created := httptest.NewRecorder()
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(created, req)
	if created.Code != http.StatusCreated {
		t.Fatalf("signup status = %d", created.Code)
	}

	for _, body := range [][]byte{
		[]byte(`{"login":"ada_lovelace","password":"wrong-password"}`),
		[]byte(`{"login":"missing_user","password":"correct-horse"}`),
	} {
		rec := httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusUnauthorized, rec.Body.String())
		}
	}
}
