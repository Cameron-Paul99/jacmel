package user

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Cameron-Paul99/jacmel/internal/auth"
	"github.com/Cameron-Paul99/jacmel/internal/database"
)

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
	found.Username = "ada_l"
	saved, err := store.Save(ctx, found)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if saved.Username != "ada_l" {
		t.Fatalf("saved username = %q", saved.Username)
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
	if google.ID == "" || google.Name != "Person Example" || google.Picture == "" || google.GoogleSubject != "google-user" {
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
	if updated.ID != google.ID || updated.Picture != "https://example.com/updated.png" || updated.Locale != "en-US" || updated.Name != "Person Example" {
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
}
