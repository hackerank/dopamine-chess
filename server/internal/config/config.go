// Package config reads the server's settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"strconv"
)

// Config holds every setting the server needs. It is built once at startup.
type Config struct {
	// Port is the TCP port to listen on (PORT, default 8080).
	Port string
	// DatabaseURL is the Postgres connection string (DATABASE_URL, required).
	// Never log this value.
	DatabaseURL string
	// Commit is the deployed git commit (RAILWAY_GIT_COMMIT_SHA, default "dev").
	Commit string
}

// Load builds a Config using getenv (pass os.Getenv; tests pass a fake).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Port:        getenv("PORT"),
		DatabaseURL: getenv("DATABASE_URL"),
		Commit:      getenv("RAILWAY_GIT_COMMIT_SHA"),
	}
	if cfg.Port == "" {
		cfg.Port = "8080"
	}
	if cfg.Commit == "" {
		cfg.Commit = "dev"
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required (locally: cp .env.example .env, then make db-up)")
	}

	n, err := strconv.Atoi(cfg.Port)
	if err != nil || n < 1 || n > 65535 {
		return Config{}, fmt.Errorf("PORT must be a number between 1 and 65535, got %q", cfg.Port)
	}
	return cfg, nil
}
