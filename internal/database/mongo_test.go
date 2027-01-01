package database

import (
	"context"
	"testing"
	"time"
)

func TestConnectRequiresURI(t *testing.T) {
	if _, err := Connect(context.Background(), " "); err == nil {
		t.Fatal("expected error for empty MONGO_URI")
	}
}

func TestDatabaseName(t *testing.T) {
	tests := map[string]string{
		"mongodb://127.0.0.1:27017":                         "jacmel",
		"mongodb://127.0.0.1:27017/":                        "jacmel",
		"mongodb://127.0.0.1:27017/jacmel":                  "jacmel",
		"mongodb://127.0.0.1:27017/social?retryWrites=true": "social",
		"mongodb+srv://cluster.example/app":                 "app",
	}
	for uri, want := range tests {
		if got := databaseName(uri); got != want {
			t.Fatalf("databaseName(%q) = %q, want %q", uri, got, want)
		}
	}
}

func TestConnectLocalMongo(t *testing.T) {
	uri := "mongodb://127.0.0.1:27017/jacmel"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	client, err := Connect(ctx, uri)
	if err != nil {
		t.Skipf("local MongoDB is not reachable: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Close(context.Background())
	})
	if client.Name() != "jacmel" {
		t.Fatalf("database = %q, want jacmel", client.Name())
	}
	if err := client.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestConnectRejectsUnreachableServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := Connect(ctx, "mongodb://127.0.0.1:1/jacmel"); err == nil {
		t.Fatal("expected connection failure")
	}
}
