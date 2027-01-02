package user

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Cameron-Paul99/jacmel/internal/auth"
	"github.com/Cameron-Paul99/jacmel/internal/database"
)

func TestEnsureIndexesOnFreshDatabase(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := database.Connect(ctx, "mongodb://127.0.0.1:27017/jacmel_user_fresh_index_test")
	if err != nil {
		t.Skipf("local MongoDB is not reachable: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Database().Drop(context.Background())
		_ = client.Close(context.Background())
	})
	if err := client.Database().Drop(ctx); err != nil {
		t.Fatalf("drop database: %v", err)
	}

	store := NewStore(client.Database())
	if err := store.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes on a fresh database: %v", err)
	}

	account, err := New(Signup{
		Email:     "fresh@example.com",
		Username:  "fresh_user",
		Password:  "correct-horse",
		BirthDate: "1815-12-10",
	}, time.Now())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := store.Create(ctx, account); err != nil {
		t.Fatalf("Create after fresh indexes: %v", err)
	}
	if _, err := store.Create(ctx, account); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate Create error = %v, want duplicate", err)
	}
}

func TestMongoStoreCreatesUser(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := database.Connect(ctx, "mongodb://127.0.0.1:27017/jacmel_user_test")
	if err != nil {
		t.Skipf("local MongoDB is not reachable: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Database().Drop(context.Background())
		_ = client.Close(context.Background())
	})

	store := NewStore(client.Database())
	if err := store.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	account, err := New(Signup{
		Email:     "ada@example.com",
		Username:  "ada_lovelace",
		Password:  "correct-horse",
		BirthDate: "1815-12-10",
	}, time.Now())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	created, err := store.Create(ctx, account)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected stored user id")
	}

	if _, err := store.Create(ctx, account); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate Create error = %v, want duplicate", err)
	}

	found, ok, err := store.FindByID(ctx, created.ID)
	if err != nil || !ok || found.Username != "ada_lovelace" {
		t.Fatalf("FindByID = %+v, found = %v, err = %v", found, ok, err)
	}
	username := "ada_l"
	saved, err := store.UpdateProfile(ctx, created.ID, ProfilePatch{Username: &username}, time.Now())
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if saved.Username != "ada_l" || saved.BirthDate != "1815-12-10" || saved.Email != "ada@example.com" {
		t.Fatalf("updated user = %+v", saved)
	}
}

func TestUpdateProfileKeepsProviderFields(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := database.Connect(ctx, "mongodb://127.0.0.1:27017/jacmel_user_profile_test")
	if err != nil {
		t.Skipf("local MongoDB is not reachable: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Database().Drop(context.Background())
		_ = client.Close(context.Background())
	})

	store := NewStore(client.Database())
	if err := store.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	account, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider:      "google",
		Subject:       "google-user",
		Email:         "person@example.com",
		EmailVerified: true,
		Name:          "Person Example",
		Picture:       "https://example.com/person.png",
	}, now)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	username := "person_one"
	birthDate := "1815-12-10"
	updated, err := store.UpdateProfile(ctx, account.ID, ProfilePatch{Username: &username, BirthDate: &birthDate}, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if updated.Username != username || updated.BirthDate != birthDate || updated.Picture != "https://example.com/person.png" || updated.GoogleSubject != "google-user" || updated.Name != "Person Example" {
		t.Fatalf("profile update = %+v", updated)
	}

	again, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider: "google",
		Subject:  "google-user",
		Picture:  "https://example.com/updated.png",
	}, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("google update: %v", err)
	}
	if again.Username != username || again.BirthDate != birthDate || again.Picture != "https://example.com/updated.png" || again.Name != "Person Example" {
		t.Fatalf("login after profile update = %+v", again)
	}
}

func TestMongoStoreRequestsPermissions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := database.Connect(ctx, "mongodb://127.0.0.1:27017/jacmel_user_permission_test")
	if err != nil {
		t.Skipf("local MongoDB is not reachable: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Database().Drop(context.Background())
		_ = client.Close(context.Background())
	})

	store := NewStore(client.Database())
	if err := store.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	account, err := New(Signup{
		Email:     "ada@example.com",
		Username:  "ada_lovelace",
		Password:  "correct-horse",
		BirthDate: "1815-12-10",
	}, now)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	created, err := store.Create(ctx, account)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	camera, err := store.RequestPermission(ctx, created.ID, PermissionCamera, now)
	if err != nil {
		t.Fatalf("camera permission: %v", err)
	}
	audio, err := store.RequestPermission(ctx, created.ID, PermissionAudio, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("audio permission: %v", err)
	}
	location, err := store.RequestPermission(ctx, created.ID, PermissionLocation, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("location permission: %v", err)
	}
	if camera.Permissions.Camera.Status != PermissionRequested {
		t.Fatalf("camera permission = %+v", camera.Permissions)
	}
	if audio.Permissions.Camera.Status != PermissionRequested || audio.Permissions.Audio.Status != PermissionRequested {
		t.Fatalf("saved permissions = %+v", audio.Permissions)
	}
	if location.Permissions.Camera.Status != PermissionRequested || location.Permissions.Audio.Status != PermissionRequested || location.Permissions.Location.Status != PermissionRequested {
		t.Fatalf("location permission = %+v", location.Permissions)
	}
	if location.Permissions.Notifications.Status != "" || location.Username != "ada_lovelace" {
		t.Fatalf("permission request changed other fields: %+v", location)
	}

	if _, err := store.RequestPermission(ctx, "missing", PermissionNotifications, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user error = %v, want not found", err)
	}
}

func TestMongoStoreSavesProviderProfiles(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := database.Connect(ctx, "mongodb://127.0.0.1:27017/jacmel_user_oauth_test")
	if err != nil {
		t.Skipf("local MongoDB is not reachable: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Database().Drop(context.Background())
		_ = client.Close(context.Background())
	})

	store := NewStore(client.Database())
	if err := store.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	google, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider:      "google",
		Subject:       "google-user",
		Email:         "person@example.com",
		EmailVerified: true,
		Name:          "Person Example",
		GivenName:     "Person",
		FamilyName:    "Example",
		Picture:       "https://example.com/person.png",
		Locale:        "en",
	}, now)
	if err != nil {
		t.Fatalf("google upsert: %v", err)
	}
	if google.ID == "" || google.Name != "Person Example" || google.Picture == "" || google.GoogleSubject != "google-user" || google.Provider != "google" || google.Subject != "google-user" {
		t.Fatalf("google user = %+v", google)
	}

	updated, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider: "google",
		Subject:  "google-user",
		Picture:  "https://example.com/updated.png",
		Locale:   "en-US",
	}, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("google update: %v", err)
	}
	if updated.ID != google.ID || updated.Picture != "https://example.com/updated.png" || updated.Locale != "en-US" || updated.Name != "Person Example" || updated.Provider != "google" || updated.Subject != "google-user" {
		t.Fatalf("updated google user = %+v", updated)
	}

	apple, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider:      "apple",
		Subject:       "apple-user",
		Email:         "apple@example.com",
		EmailVerified: true,
		PrivateEmail:  true,
		Name:          "Ada Lovelace",
		GivenName:     "Ada",
		FamilyName:    "Lovelace",
	}, now)
	if err != nil {
		t.Fatalf("apple upsert: %v", err)
	}
	again, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider: "apple",
		Subject:  "apple-user",
	}, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("apple update: %v", err)
	}
	if again.ID != apple.ID || again.Name != "Ada Lovelace" || again.Email != "apple@example.com" || !again.PrivateEmail || again.AppleSubject != "apple-user" {
		t.Fatalf("apple user = %+v", again)
	}

	second, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider: "apple",
		Subject:  "apple-other",
	}, now)
	if err != nil {
		t.Fatalf("second apple user: %v", err)
	}
	if second.ID == apple.ID {
		t.Fatal("users without email were stored as the same account")
	}

	passwordUser, err := New(Signup{
		Email:     "owner@example.com",
		Username:  "owner_user",
		Password:  "correct-horse",
		BirthDate: "1815-12-10",
	}, now)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	created, err := store.Create(ctx, passwordUser)
	if err != nil {
		t.Fatalf("Create password user: %v", err)
	}
	if _, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider:      "google",
		Subject:       "google-owner",
		Email:         "owner@example.com",
		EmailVerified: true,
	}, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("unverified account link error = %v, want conflict", err)
	}
	found, ok, err := store.FindByLogin(ctx, "owner@example.com")
	if err != nil || !ok || found.ID != created.ID || found.GoogleSubject != "" {
		t.Fatalf("password user after refused link = %+v, found = %v, err = %v", found, ok, err)
	}

	if _, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider:      "google",
		Subject:       "google-other",
		Email:         "person@example.com",
		EmailVerified: true,
	}, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("replaced google subject error = %v, want conflict", err)
	}

	changed, err := store.UpsertIdentity(ctx, auth.Identity{
		Provider:      "google",
		Subject:       "google-user",
		Email:         "owner@example.com",
		EmailVerified: true,
		Picture:       "https://example.com/changed.png",
	}, now.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("login with an email owned by another account: %v", err)
	}
	if changed.ID != google.ID || changed.Email != "person@example.com" || changed.Picture != "https://example.com/changed.png" || changed.Provider != "google" || changed.Subject != "google-user" {
		t.Fatalf("login after email conflict = %+v", changed)
	}
}
