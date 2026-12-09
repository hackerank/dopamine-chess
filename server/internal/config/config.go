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
	// BotsEnabled (BOTS_ENABLED, default false) is the kill switch: while
	// false, bots play random legal moves and never call the API.
	BotsEnabled bool
	// AnthropicAPIKey (ANTHROPIC_API_KEY) is required while BotsEnabled.
	// Never log this value; it never leaves the server.
	AnthropicAPIKey string
	// BotModel (BOT_MODEL, default claude-haiku-5-5) is the model bots ask.
	BotModel string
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

	switch v := getenv("BOTS_ENABLED"); v {
	case "", "false":
		cfg.BotsEnabled = false // the safe default: no API calls, no spend
	case "true":
		cfg.BotsEnabled = true
	default:
		return Config{}, fmt.Errorf("BOTS_ENABLED must be true or false, got %q", v)
	}

	cfg.BotModel = getenv("BOT_MODEL")
	if cfg.BotModel == "" {
		cfg.BotModel = "claude-haiku-5-5"
	}

	// The key is read only when it will be used, so a server with bots off
	// never holds it.
	if cfg.BotsEnabled {
		cfg.AnthropicAPIKey = getenv("ANTHROPIC_API_KEY")
		if cfg.AnthropicAPIKey == "" {
			return Config{}, errors.New("BOTS_ENABLED is true, so ANTHROPIC_API_KEY is required " +
				"(or set BOTS_ENABLED=false: bots then play random legal moves without the API)")
		}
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
