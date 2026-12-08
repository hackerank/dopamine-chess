package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Security review L1: every response carries headers that stop other sites
// framing our pages (clickjacking), stop MIME sniffing, keep URLs out of
// Referer headers sent elsewhere, and limit where scripts and styles load from.
func TestSecurityHeaders(t *testing.T) {
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; object-src 'none'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "same-origin",
	}

	for _, secure := range []bool{false, true} {
		handler := NewHandler(Deps{
			Logger:         slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)),
			Web:            webStub,
			AllowedOrigins: []string{testOrigin},
			CookieSecure:   secure,
		})
		for _, path := range []string{"/", "/settings", "/api/version", "/api/nope", "/healthz"} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			for name, value := range want {
				if got := rec.Header().Get(name); got != value {
					t.Errorf("secure=%v %s: %s = %q, want %q", secure, path, name, got, value)
				}
			}
			hsts := rec.Header().Get("Strict-Transport-Security")
			if secure && hsts != "max-age=31536000" {
				t.Errorf("secure=%v %s: HSTS = %q, want max-age=31536000", secure, path, hsts)
			}
			if !secure && hsts != "" {
				t.Errorf("secure=%v %s: HSTS sent over plain http (%q)", secure, path, hsts)
			}
		}
	}

	// Also on responses refused before routing, such as a cross-site POST.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.Header.Set("Origin", "https://evil.example")
	newTestHandler(nil, &bytes.Buffer{}).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("refused request: status %d, X-Frame-Options %q", rec.Code, rec.Header().Get("X-Frame-Options"))
	}
}
