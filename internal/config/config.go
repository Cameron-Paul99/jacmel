package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const defaultPort = 8080

// Config holds process settings loaded from the environment.
type Config struct {
	Port            int
	AuthStateSecret string
	CORSOrigins     []string
	MongoURI        string
	Google          GoogleAuth
	Apple           AppleAuth
}

// GoogleAuth is the Google OAuth client configuration.
type GoogleAuth struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

// AppleAuth is the Sign in with Apple client configuration.
type AppleAuth struct {
	ClientID    string
	TeamID      string
	KeyID       string
	PrivateKey  string
	RedirectURL string
}

// Configured reports whether Google login can run.
func (g GoogleAuth) Configured() bool {
	return g.ClientID != "" && g.ClientSecret != "" && g.RedirectURL != ""
}

// Configured reports whether Apple login can run.
func (a AppleAuth) Configured() bool {
	return a.ClientID != "" && a.TeamID != "" && a.KeyID != "" && a.PrivateKey != "" && a.RedirectURL != ""
}

// Load reads configuration from the environment.
func Load() (Config, error) {
	port := defaultPort
	if raw := os.Getenv("PORT"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 65535 {
			return Config{}, fmt.Errorf("invalid PORT %q", raw)
		}
		port = parsed
	}

	privateKey, err := loadApplePrivateKey()
	if err != nil {
		return Config{}, err
	}

	return Config{
		Port:            port,
		AuthStateSecret: os.Getenv("AUTH_STATE_SECRET"),
		CORSOrigins:     splitCSV(os.Getenv("CORS_ALLOWED_ORIGINS")),
		MongoURI:        strings.TrimSpace(os.Getenv("MONGO_URI")),
		Google: GoogleAuth{
			ClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
			ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
			RedirectURL:  os.Getenv("GOOGLE_REDIRECT_URL"),
		},
		Apple: AppleAuth{
			ClientID:    os.Getenv("APPLE_CLIENT_ID"),
			TeamID:      os.Getenv("APPLE_TEAM_ID"),
			KeyID:       os.Getenv("APPLE_KEY_ID"),
			PrivateKey:  privateKey,
			RedirectURL: os.Getenv("APPLE_REDIRECT_URL"),
		},
	}, nil
}

// Addr is the listen address for the HTTP server.
func (c Config) Addr() string {
	return fmt.Sprintf(":%d", c.Port)
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func loadApplePrivateKey() (string, error) {
	if raw := strings.TrimSpace(os.Getenv("APPLE_PRIVATE_KEY")); raw != "" {
		return strings.ReplaceAll(raw, `\n`, "\n"), nil
	}
	path := strings.TrimSpace(os.Getenv("APPLE_PRIVATE_KEY_PATH"))
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read APPLE_PRIVATE_KEY_PATH: %w", err)
	}
	return string(data), nil
}
