package config

import "testing"

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "defaults when nothing is set",
			env:  map[string]string{},
			want: Config{Port: "8080", Commit: "dev"},
		},
		{
			name: "values from the environment",
			env: map[string]string{
				"PORT":                   "3000",
				"DATABASE_URL":           "postgres://u:p@localhost:5432/db",
				"RAILWAY_GIT_COMMIT_SHA": "abc123",
			},
			want: Config{Port: "3000", DatabaseURL: "postgres://u:p@localhost:5432/db", Commit: "abc123"},
		},
		{name: "non-numeric port", env: map[string]string{"PORT": "http"}, wantErr: true},
		{name: "port out of range", env: map[string]string{"PORT": "70000"}, wantErr: true},
		{name: "port zero", env: map[string]string{"PORT": "0"}, wantErr: true},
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
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
