package config

import (
	"testing"
)

func TestLoadDefaultPort(t *testing.T) {
	t.Setenv("PORT", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 8080 {
		t.Fatalf("Port = %d, want 8080", cfg.Port)
	}
	if cfg.Addr() != ":8080" {
		t.Fatalf("Addr = %q, want :8080", cfg.Addr())
	}
}

func TestLoadCustomPort(t *testing.T) {
	t.Setenv("PORT", "9090")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 9090 {
		t.Fatalf("Port = %d, want 9090", cfg.Port)
	}
}

func TestLoadInvalidPort(t *testing.T) {
	t.Setenv("PORT", "nope")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid PORT")
	}
}

func TestLoadGoogleAndAppleAuth(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("GOOGLE_CLIENT_ID", "google-client")
	t.Setenv("GOOGLE_CLIENT_SECRET", "google-secret")
	t.Setenv("GOOGLE_REDIRECT_URL", "http://localhost:8080/auth/google/callback")
	t.Setenv("APPLE_CLIENT_ID", "apple-client")
	t.Setenv("APPLE_TEAM_ID", "TEAM")
	t.Setenv("APPLE_KEY_ID", "KEY")
	t.Setenv("APPLE_PRIVATE_KEY", "line1\\nline2")
	t.Setenv("APPLE_REDIRECT_URL", "http://localhost:8080/auth/apple/callback")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Google.Configured() {
		t.Fatal("expected Google to be configured")
	}
	if !cfg.Apple.Configured() {
		t.Fatal("expected Apple to be configured")
	}
	if cfg.Apple.PrivateKey != "line1\nline2" {
		t.Fatalf("Apple private key = %q", cfg.Apple.PrivateKey)
	}
}

func TestLoadMongoURI(t *testing.T) {
	t.Setenv("MONGO_URI", " mongodb://127.0.0.1:27017/jacmel ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.MongoURI != "mongodb://127.0.0.1:27017/jacmel" {
		t.Fatalf("MongoURI = %q", cfg.MongoURI)
	}
}

func TestLoadCORSOrigins(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", " https://app.example.com, http://localhost:7357 ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.CORSOrigins) != 2 || cfg.CORSOrigins[0] != "https://app.example.com" || cfg.CORSOrigins[1] != "http://localhost:7357" {
		t.Fatalf("CORSOrigins = %#v", cfg.CORSOrigins)
	}
}
