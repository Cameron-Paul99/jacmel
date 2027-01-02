package httpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Cameron-Paul99/jacmel/internal/user"
)

func TestAskDevicePermissions(t *testing.T) {
	store := &user.MemoryStore{}
	created := createTestUser(t, store, `{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)

	cases := []struct {
		path       string
		permission string
		message    string
	}{
		{"/permissions/camera", user.PermissionCamera, "Allow jacmel to use your camera."},
		{"/permissions/audio", user.PermissionAudio, "Allow jacmel to use your microphone."},
		{"/permissions/notifications", user.PermissionNotifications, "Allow jacmel to send you notifications."},
		{"/permissions/location", user.PermissionLocation, "Allow jacmel to use your location."},
	}
	for _, tc := range cases {
		body, err := json.Marshal(map[string]string{"id": created.ID})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		ask := postPermission(t, store, tc.path, body, http.StatusOK)
		if ask.ID != created.ID || ask.Permission != tc.permission || ask.Status != user.PermissionRequested || !ask.Ask || ask.Message != tc.message {
			t.Fatalf("%s response = %+v", tc.path, ask)
		}
	}

	saved := store.Stored()
	if len(saved) != 1 {
		t.Fatalf("stored users = %d", len(saved))
	}
	got := saved[0].Permissions
	if got.Camera.Status != user.PermissionRequested || got.Audio.Status != user.PermissionRequested || got.Notifications.Status != user.PermissionRequested || got.Location.Status != user.PermissionRequested {
		t.Fatalf("saved permissions = %+v", got)
	}
	if got.Camera.RequestedAt.IsZero() || got.Audio.RequestedAt.IsZero() || got.Notifications.RequestedAt.IsZero() || got.Location.RequestedAt.IsZero() {
		t.Fatalf("permission request times were not saved: %+v", got)
	}
}

func TestAskPermissionKeepsOtherPermissions(t *testing.T) {
	store := &user.MemoryStore{}
	created := createTestUser(t, store, `{"email":"ada@example.com","username":"ada_lovelace","password":"correct-horse","birth_date":"1815-12-10"}`)
	body, err := json.Marshal(map[string]string{"id": created.ID})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	postPermission(t, store, "/permissions/camera", body, http.StatusOK)
	postPermission(t, store, "/permissions/audio", body, http.StatusOK)

	got := store.Stored()[0].Permissions
	if got.Camera.Status != user.PermissionRequested || got.Audio.Status != user.PermissionRequested {
		t.Fatalf("saved permissions = %+v", got)
	}
	if got.Notifications.Status != "" || got.Location.Status != "" {
		t.Fatalf("unset permissions were changed: %+v", got)
	}
}

func TestAskPermissionRejectsMissingUserAndBody(t *testing.T) {
	store := &user.MemoryStore{}

	missingID := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/permissions/camera", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(missingID, req)
	if missingID.Code != http.StatusBadRequest {
		t.Fatalf("missing id status = %d, want %d", missingID.Code, http.StatusBadRequest)
	}

	unknown, err := json.Marshal(map[string]string{"id": "missing"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	postPermission(t, store, "/permissions/audio", unknown, http.StatusNotFound)

	unavailable := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/permissions/notifications", bytes.NewReader([]byte(`{"id":"1"}`)))
	req.Header.Set("Content-Type", "application/json")
	New(nil, nil, nil, nil, nil, nil, nil).ServeHTTP(unavailable, req)
	if unavailable.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want %d", unavailable.Code, http.StatusServiceUnavailable)
	}
}

func TestAskPermissionRejectsLargeBody(t *testing.T) {
	body := []byte(`{"id":"1","extra":"` + string(bytes.Repeat([]byte("x"), 5000)) + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/permissions/camera", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, &user.MemoryStore{}, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
}

func postPermission(t *testing.T, store *user.MemoryStore, path string, body []byte, want int) permissionAsk {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	New(nil, nil, nil, nil, store, nil, nil).ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s status = %d, want %d, body = %s", path, rec.Code, want, rec.Body.String())
	}
	if want != http.StatusOK {
		return permissionAsk{}
	}
	var ask permissionAsk
	if err := json.Unmarshal(rec.Body.Bytes(), &ask); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return ask
}
