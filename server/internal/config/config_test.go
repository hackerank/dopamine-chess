package config

import (
	"reflect"
	"testing"
)

func TestLoad(t *testing.T) {
	// The minimum a valid environment needs.
	base := func(extra map[string]string) map[string]string {
		env := map[string]string{
			"DATABASE_URL": "postgres://u:p@localhost:5432/db",
			"APP_ORIGIN":   "http://localhost:8080",
		}
		for k, v := range extra {
			env[k] = v
		}
		return env
	}

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "defaults for everything optional",
			env:  base(nil),
			want: Config{
				Port: "8080", DatabaseURL: "postgres://u:p@localhost:5432/db", Commit: "dev",
				AllowedOrigins: []string{"http://localhost:8080"}, CookieSecure: true, TrustRealIP: false,
				EngineDir: "/opt/engines", EnginesEnabled: true, EngineMaxSearches: 2,
			},
		},
		{
			name: "values from the environment",
			env: base(map[string]string{
				"PORT":                   "3000",
				"RAILWAY_GIT_COMMIT_SHA": "abc123",
				"APP_ORIGIN":             "http://localhost:8080, http://localhost:5173",
				"COOKIE_SECURE":          "false",
				"ENGINE_DIR":             "/srv/engines",
				"ENGINES_ENABLED":        "false",
				"ENGINE_MAX_SEARCHES":    "4",
			}),
			want: Config{
				Port: "3000", DatabaseURL: "postgres://u:p@localhost:5432/db", Commit: "abc123",
				AllowedOrigins: []string{"http://localhost:8080", "http://localhost:5173"}, CookieSecure: false,
				EngineDir: "/srv/engines", EnginesEnabled: false, EngineMaxSearches: 4,
			},
		},
		{
			name: "on Railway the X-Real-IP header is trusted",
			env:  base(map[string]string{"RAILWAY_ENVIRONMENT_ID": "env-123", "APP_ORIGIN": "https://chess.example.com"}),
			want: Config{
				Port: "8080", DatabaseURL: "postgres://u:p@localhost:5432/db", Commit: "dev",
				AllowedOrigins: []string{"https://chess.example.com"}, CookieSecure: true, TrustRealIP: true,
				EngineDir: "/opt/engines", EnginesEnabled: true, EngineMaxSearches: 2,
			},
		},

		{name: "ENGINES_ENABLED must be true or false", env: base(map[string]string{"ENGINES_ENABLED": "no"}), wantErr: true},
		{name: "ENGINE_MAX_SEARCHES must be a number", env: base(map[string]string{"ENGINE_MAX_SEARCHES": "two"}), wantErr: true},
		{name: "ENGINE_MAX_SEARCHES at least 1", env: base(map[string]string{"ENGINE_MAX_SEARCHES": "0"}), wantErr: true},
		{name: "ENGINE_MAX_SEARCHES at most 16", env: base(map[string]string{"ENGINE_MAX_SEARCHES": "17"}), wantErr: true},
		{name: "ENGINE_DIR must be absolute", env: base(map[string]string{"ENGINE_DIR": "engines"}), wantErr: true},
		{name: "DATABASE_URL is required", env: map[string]string{"APP_ORIGIN": "http://localhost:8080"}, wantErr: true},
		{name: "APP_ORIGIN is required", env: map[string]string{"DATABASE_URL": "postgres://x"}, wantErr: true},
		{name: "origin with a path", env: base(map[string]string{"APP_ORIGIN": "https://chess.example.com/play"}), wantErr: true},
		{name: "origin with a trailing slash", env: base(map[string]string{"APP_ORIGIN": "https://chess.example.com/"}), wantErr: true},
		{name: "origin without a scheme", env: base(map[string]string{"APP_ORIGIN": "chess.example.com"}), wantErr: true},
		{name: "origin with another scheme", env: base(map[string]string{"APP_ORIGIN": "ftp://chess.example.com"}), wantErr: true},
		{name: "wildcard origin", env: base(map[string]string{"APP_ORIGIN": "*"}), wantErr: true},
		{name: "empty entry in the list", env: base(map[string]string{"APP_ORIGIN": "http://localhost:8080,,"}), wantErr: true},
		{name: "COOKIE_SECURE must be true or false", env: base(map[string]string{"COOKIE_SECURE": "no"}), wantErr: true},
		{name: "non-numeric port", env: base(map[string]string{"PORT": "http"}), wantErr: true},
		{name: "port out of range", env: base(map[string]string{"PORT": "70000"}), wantErr: true},
		{name: "port zero", env: base(map[string]string{"PORT": "0"}), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string { return tt.env[key] }

			got, err := Load(getenv)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Load() error = nil, want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
