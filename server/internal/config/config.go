// Package config reads the server's settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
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
	// AllowedOrigins (APP_ORIGIN, required, comma-separated) are the only
	// origins whose state-changing requests are accepted.
	AllowedOrigins []string
	// CookieSecure (COOKIE_SECURE, default true) marks the session cookie Secure.
	CookieSecure bool
	// TrustRealIP: read the client IP from X-Real-IP. Only true on Railway
	// (RAILWAY_ENVIRONMENT_ID is set), whose edge sets that header.
	TrustRealIP bool
	// EngineDir (ENGINE_DIR, default /opt/engines) holds the engines, their
	// networks and weights. Outside the Docker image it does not exist, and
	// every engine is simply unavailable.
	EngineDir string
	// EnginesEnabled (ENGINES_ENABLED, default true) is the kill switch: when
	// false no new engine games start and running games get random moves.
	EnginesEnabled bool
	// EngineMaxSearches (ENGINE_MAX_SEARCHES, default 2, 1 to 16) caps
	// simultaneous engine searches across all engines.
	EngineMaxSearches int
}

// Load builds a Config using getenv (pass os.Getenv; tests pass a fake).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Port:        getenv("PORT"),
		DatabaseURL: getenv("DATABASE_URL"),
		Commit:      getenv("RAILWAY_GIT_COMMIT_SHA"),
		TrustRealIP: getenv("RAILWAY_ENVIRONMENT_ID") != "",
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

	cfg.AllowedOrigins, err = parseOrigins(getenv("APP_ORIGIN"))
	if err != nil {
		return Config{}, err
	}

	switch v := getenv("COOKIE_SECURE"); v {
	case "", "true":
		cfg.CookieSecure = true
	case "false":
		cfg.CookieSecure = false // local http only: browsers drop Secure cookies over http
	default:
		return Config{}, fmt.Errorf("COOKIE_SECURE must be true or false, got %q", v)
	}

	cfg.EngineDir = getenv("ENGINE_DIR")
	if cfg.EngineDir == "" {
		cfg.EngineDir = "/opt/engines"
	}
	// Engine programs are run from fixed paths under this directory, so it
	// must be absolute: a relative one would depend on the working directory.
	if !strings.HasPrefix(cfg.EngineDir, "/") {
		return Config{}, fmt.Errorf("ENGINE_DIR must be an absolute path, got %q", cfg.EngineDir)
	}

	switch v := getenv("ENGINES_ENABLED"); v {
	case "", "true":
		cfg.EnginesEnabled = true
	case "false":
		cfg.EnginesEnabled = false // kill switch: random legal moves, no new engine games
	default:
		return Config{}, fmt.Errorf("ENGINES_ENABLED must be true or false, got %q", v)
	}

	cfg.EngineMaxSearches = 2
	if v := getenv("ENGINE_MAX_SEARCHES"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 16 {
			return Config{}, fmt.Errorf("ENGINE_MAX_SEARCHES must be a number from 1 to 16, got %q", v)
		}
		cfg.EngineMaxSearches = n
	}

	return cfg, nil
}

// parseOrigins reads a comma-separated list of exact origins such as
// "https://chess.example.com,http://localhost:5173". Each entry must be a
// scheme and host only, because browsers send the Origin header in exactly
// that form; anything looser (wildcards, paths) would be a mistake to accept.
func parseOrigins(list string) ([]string, error) {
	if strings.TrimSpace(list) == "" {
		return nil, errors.New("APP_ORIGIN is required: the site's own origin, e.g. https://chess.example.com " +
			"(locally: http://localhost:8080,http://localhost:5173)")
	}
	var origins []string
	for _, entry := range strings.Split(list, ",") {
		entry = strings.TrimSpace(entry)
		u, err := url.Parse(entry)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.Scheme+"://"+u.Host != entry {
			return nil, fmt.Errorf("APP_ORIGIN entry %q must be a scheme and host only, like https://chess.example.com", entry)
		}
		origins = append(origins, entry)
	}
	return origins, nil
}
