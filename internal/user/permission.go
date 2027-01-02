package user

import (
	"fmt"
	"time"
)

const (
	PermissionCamera        = "camera"
	PermissionAudio         = "audio"
	PermissionNotifications = "notifications"
	PermissionLocation      = "location"
	PermissionRequested     = "requested"
)

// Permissions is the device permission state saved for a user.
type Permissions struct {
	Camera        Permission `bson:"camera,omitempty" json:"camera,omitzero"`
	Audio         Permission `bson:"audio,omitempty" json:"audio,omitzero"`
	Notifications Permission `bson:"notifications,omitempty" json:"notifications,omitzero"`
	Location      Permission `bson:"location,omitempty" json:"location,omitzero"`
}

// Permission is one saved device permission request.
type Permission struct {
	Status      string    `bson:"status,omitempty" json:"status,omitempty"`
	RequestedAt time.Time `bson:"requested_at,omitempty" json:"requested_at,omitzero"`
}

// ValidPermission reports whether name is a device permission the app can request.
func ValidPermission(name string) bool {
	switch name {
	case PermissionCamera, PermissionAudio, PermissionNotifications, PermissionLocation:
		return true
	default:
		return false
	}
}

// RequestPermission records that the app asked for a device permission.
func (u *User) RequestPermission(name string, now time.Time) error {
	if !ValidPermission(name) {
		return fmt.Errorf("%w: unknown permission", ErrInvalid)
	}
	record := Permission{Status: PermissionRequested, RequestedAt: now.UTC()}
	switch name {
	case PermissionCamera:
		u.Permissions.Camera = record
	case PermissionAudio:
		u.Permissions.Audio = record
	case PermissionNotifications:
		u.Permissions.Notifications = record
	case PermissionLocation:
		u.Permissions.Location = record
	}
	u.UpdatedAt = now.UTC()
	return nil
}

// PermissionPrompt is the message the client shows before the device permission dialog.
func PermissionPrompt(name string) string {
	switch name {
	case PermissionCamera:
		return "Allow jacmel to use your camera."
	case PermissionAudio:
		return "Allow jacmel to use your microphone."
	case PermissionNotifications:
		return "Allow jacmel to send you notifications."
	case PermissionLocation:
		return "Allow jacmel to use your location."
	default:
		return ""
	}
}
