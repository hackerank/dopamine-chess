package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// State-changing requests must be JSON and come from an allowed origin. A
// classic cross-site attack is an HTML form posted from another site: it can
// carry the victim's cookie, but it cannot send application/json, and the
// browser always attaches the attacking page's Origin.
func TestSameOriginJSON(t *testing.T) {
	const body = `{"moves": []}`
	tests := []struct {
		name        string
		method      string
		path        string
		origin      string // "" means no header
		contentType string
		wantStatus  int
	}{
		{"our origin, JSON", http.MethodPost, "/api/position", testOrigin, "application/json", 200},
		{"JSON with a charset", http.MethodPost, "/api/position", testOrigin, "application/json; charset=utf-8", 200},
		{"no Origin header", http.MethodPost, "/api/position", "", "application/json", 403},
		{"another site's origin", http.MethodPost, "/api/position", "https://evil.example", "application/json", 403},
		{"our host on another port", http.MethodPost, "/api/position", "http://localhost:9999", "application/json", 403},
		{"the string null (sandboxed iframe)", http.MethodPost, "/api/position", "null", "application/json", 403},
		{"a form post", http.MethodPost, "/api/position", testOrigin, "application/x-www-form-urlencoded", 403},
		{"text/plain (the other form-safe type)", http.MethodPost, "/api/position", testOrigin, "text/plain", 403},
		{"no content type", http.MethodPost, "/api/position", testOrigin, "", 403},
		{"cross-site PATCH", http.MethodPatch, "/api/me", "https://evil.example", "application/json", 403},
		{"cross-site log-in", http.MethodPost, "/api/auth/login", "https://evil.example", "application/json", 403},
		{"GET is not state-changing", http.MethodGet, "/api/version", "", "", 200},
		{"pages outside /api are not checked", http.MethodGet, "/play", "https://evil.example", "", 200},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(body))
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			rec := httptest.NewRecorder()
			newTestHandler(nil, &logs).ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus == 403 && !strings.Contains(rec.Body.String(), `"error"`) {
				t.Errorf("403 should be a JSON error, got %s", rec.Body.String())
			}
		})
	}
}
