package user

import (
	"context"
	"errors"
	"testing"
	"time"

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
}
