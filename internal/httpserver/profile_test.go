package httpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Cameron-Paul99/jacmel/internal/user"
)

func TestSetUsernameAndBirthDate(t *testing.T) {
	store := &user.MemoryStore{}
	created := createTestUser(t, store, `{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)

	body, err := json.Marshal(map[string]string{"id": created.ID, "username": "ada_l", "birth_date": "1815-12-11"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	updated := postJSON(t, store, "/users/profile", body, http.StatusOK)
	if updated.Username != "ada_l" || updated.BirthDate != "1815-12-11" || updated.ID != created.ID {
		t.Fatalf("profile update = %+v", updated)
	}

	usernameOnly, err := json.Marshal(map[string]string{"id": created.ID, "username": "ada_lovelace"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	updated = postJSON(t, store, "/users/profile", usernameOnly, http.StatusOK)
	if updated.Username != "ada_lovelace" || updated.BirthDate != "1815-12-11" {
		t.Fatalf("username-only update = %+v", updated)
	}
}

func TestSetUsernameRejectsDuplicateAndInvalid(t *testing.T) {
	store := &user.MemoryStore{}
	first := createTestUser(t, store, `{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)
	second := createTestUser(t, store, `{"email":"grace@example.com","username":"grace_hopper","password":"correct-horse","birth_date":"1906-12-09"}`)

	dup, err := json.Marshal(map[string]string{"id": second.ID, "username": first.Username})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	postJSON(t, store, "/users/profile", dup, http.StatusConflict)

	bad, err := json.Marshal(map[string]string{"id": second.ID, "username": "no"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	postJSON(t, store, "/users/profile", bad, http.StatusBadRequest)

	missing, err := json.Marshal(map[string]string{"id": "missing", "birth_date": "1906-12-09"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	postJSON(t, store, "/users/profile", missing, http.StatusNotFound)

	future, err := json.Marshal(map[string]string{"id": second.ID, "birth_date": "2099-01-01"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	postJSON(t, store, "/users/profile", future, http.StatusBadRequest)
}

func createTestUser(t *testing.T, store *user.MemoryStore, body string) user.User {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var account user.User
	if err := json.Unmarshal(rec.Body.Bytes(), &account); err != nil {
		t.Fatalf("decode signup: %v", err)
	}
	return account
}

func postJSON(t *testing.T, store *user.MemoryStore, path string, body []byte, want int) user.User {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s status = %d, want %d, body = %s", path, rec.Code, want, rec.Body.String())
	}
	if want != http.StatusOK {
		return user.User{}
	}
	var account user.User
	if err := json.Unmarshal(rec.Body.Bytes(), &account); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return account
}
