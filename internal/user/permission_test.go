package user

import (
	"errors"
	"testing"
	"time"
)

func TestRequestPermission(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	account := User{ID: "1"}
	if err := account.RequestPermission(PermissionCamera, now); err != nil {
		t.Fatalf("RequestPermission: %v", err)
	}
	if account.Permissions.Camera.Status != PermissionRequested || !account.Permissions.Camera.RequestedAt.Equal(now) {
		t.Fatalf("camera permission = %+v", account.Permissions.Camera)
	}
	if account.Permissions.Audio.Status != "" || account.Permissions.Notifications.Status != "" || account.Permissions.Location.Status != "" {
		t.Fatalf("other permissions = %+v", account.Permissions)
	}

	if err := account.RequestPermission(PermissionLocation, now); err != nil {
		t.Fatalf("location permission: %v", err)
	}
	if account.Permissions.Location.Status != PermissionRequested || account.Permissions.Camera.Status != PermissionRequested {
		t.Fatalf("location request changed other permissions: %+v", account.Permissions)
	}

	if err := account.RequestPermission("contacts", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown permission error = %v, want invalid", err)
	}
}

func TestPermissionPrompt(t *testing.T) {
	if PermissionPrompt(PermissionCamera) == "" || PermissionPrompt(PermissionAudio) == "" || PermissionPrompt(PermissionNotifications) == "" || PermissionPrompt(PermissionLocation) == "" {
		t.Fatal("expected a prompt for each device permission")
	}
	if PermissionPrompt("contacts") != "" {
		t.Fatal("unexpected prompt for an unknown permission")
	}
}
