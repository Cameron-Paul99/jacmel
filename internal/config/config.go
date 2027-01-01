package config

import (
	"fmt"
	"os"
	"strconv"
)

const defaultPort = 8080

// Config holds process settings loaded from the environment.
type Config struct {
	Port int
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
	return Config{Port: port}, nil
}

// Addr is the listen address for the HTTP server.
func (c Config) Addr() string {
	return fmt.Sprintf(":%d", c.Port)
}
