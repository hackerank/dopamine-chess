package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// fakePinger returns a fixed error from Ping (nil means healthy).
type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

// webStub stands in for the web app so router tests don't depend on webui.
var webStub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("web app"))
})

// testOrigin is the one origin test handlers accept for state-changing requests.
const testOrigin = "http://localhost:8080"

// newTestHandler builds the handler with a logger that writes into logs.
func newTestHandler(db Pinger, logs *bytes.Buffer) http.Handler {
	return NewHandler(Deps{
		Logger:         slog.New(slog.NewJSONHandler(logs, nil)),
		DB:             db,
		Commit:         "abc123",
		Web:            webStub,
		AllowedOrigins: []string{testOrigin},
	})
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHealthz(t *testing.T) {
	tests := []struct {
		name       string
		db         Pinger // nil means "no DATABASE_URL"
		wantStatus int
		wantBody   healthResponse
	}{
		{
			name:       "no database configured",
			db:         nil,
			wantStatus: http.StatusOK,
			wantBody:   healthResponse{Status: "ok", DB: "unconfigured"},
		},
		{
			name:       "database reachable",
			db:         fakePinger{},
			wantStatus: http.StatusOK,
			wantBody:   healthResponse{Status: "ok", DB: "ok"},
		},
		{
			name:       "database ping fails",
			db:         fakePinger{err: errors.New("dial tcp: secret-driver-detail")},
			wantStatus: http.StatusServiceUnavailable,
			wantBody:   healthResponse{Status: "unavailable", DB: "error"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			rec := get(t, newTestHandler(tt.db, &logs), "/healthz")

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			var got healthResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("body is not JSON: %v (%q)", err, rec.Body.String())
			}
			if got != tt.wantBody {
				t.Errorf("body = %+v, want %+v", got, tt.wantBody)
			}
			if strings.Contains(rec.Body.String(), "secret-driver-detail") {
				t.Errorf("response leaks the driver error: %q", rec.Body.String())
			}
		})
	}
}

// TestHealthzUnreachableDatabase uses a real pgx pool pointed at a closed port,
// so it exercises the same code path as production with the database down.
func TestHealthzUnreachableDatabase(t *testing.T) {
	const password = "not-a-real-password"
	pool, err := pgxpool.New(context.Background(),
		"postgres://tester:"+password+"@127.0.0.1:1/testdb?connect_timeout=1")
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)

	var logs bytes.Buffer
	rec := get(t, newTestHandler(pool, &logs), "/healthz")

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	body := rec.Body.String()
	for _, leak := range []string{password, "127.0.0.1", "tester", "testdb"} {
		if strings.Contains(body, leak) {
			t.Errorf("response contains %q: %s", leak, body)
		}
	}
	if !strings.Contains(logs.String(), "database ping failed") {
		t.Errorf("expected the ping failure to be logged, logs: %s", logs.String())
	}
	if strings.Contains(logs.String(), password) {
		t.Errorf("logs contain the password")
	}
}

func TestVersion(t *testing.T) {
	var logs bytes.Buffer
	rec := get(t, newTestHandler(nil, &logs), "/api/version")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var got versionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if got.Commit != "abc123" {
		t.Errorf("commit = %q, want %q", got.Commit, "abc123")
	}
}

func TestRouting(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantBody   string // substring
	}{
		{"root goes to the web app", http.MethodGet, "/", 200, "web app"},
		{"client-side route goes to the web app", http.MethodGet, "/play/42", 200, "web app"},
		{"unknown API path is a JSON 404", http.MethodGet, "/api/nope", 404, `"error":"not found"`},
		{"bare /api is a JSON 404", http.MethodGet, "/api", 404, `"error":"not found"`},
		{"wrong method on a known route", http.MethodPost, "/api/version", 405, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Origin", testOrigin)
			req.Header.Set("Content-Type", "application/json")
			newTestHandler(nil, &logs).ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body = %q, want it to contain %q", rec.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestRequestLogLine(t *testing.T) {
	var logs bytes.Buffer
	get(t, newTestHandler(nil, &logs), "/api/version?token=hidden")

	var line map[string]any
	if err := json.Unmarshal(logs.Bytes(), &line); err != nil {
		t.Fatalf("log line is not one JSON object: %v (%q)", err, logs.String())
	}
	for _, key := range []string{"method", "path", "status", "duration_ms"} {
		if _, ok := line[key]; !ok {
			t.Errorf("log line missing %q: %v", key, line)
		}
	}
	if line["path"] != "/api/version" {
		t.Errorf("path = %v, want /api/version (no query string)", line["path"])
	}
	if line["status"] != float64(200) {
		t.Errorf("status = %v, want 200", line["status"])
	}
}
