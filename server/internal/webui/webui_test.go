package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	built := fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>Dopamine Chess</title>")},
		"assets/index-abc1.js": {Data: []byte("console.log('app')")},
		"pieces/wK.svg":        {Data: []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")},
	}

	tests := []struct {
		name        string
		fsys        fstest.MapFS
		path        string
		wantStatus  int
		wantBody    string // substring
		wantCache   string
		wantTypeHas string // substring of Content-Type
	}{
		{
			name: "root serves index.html", fsys: built, path: "/",
			wantStatus: 200, wantBody: "Dopamine Chess", wantCache: cacheNoCache, wantTypeHas: "text/html",
		},
		{
			name: "client-side route falls back to index.html", fsys: built, path: "/play/42",
			wantStatus: 200, wantBody: "Dopamine Chess", wantCache: cacheNoCache, wantTypeHas: "text/html",
		},
		{
			name: "hashed asset is cached forever", fsys: built, path: "/assets/index-abc1.js",
			wantStatus: 200, wantBody: "console.log", wantCache: cacheImmutable, wantTypeHas: "javascript",
		},
		{
			name: "missing asset is a 404, not index.html", fsys: built, path: "/assets/gone.js",
			wantStatus: 404,
		},
		{
			name: "piece image is served with a short cache", fsys: built, path: "/pieces/wK.svg",
			wantStatus: 200, wantBody: "<svg", wantCache: cacheShort, wantTypeHas: "image/svg+xml",
		},
		{
			name: "path traversal stays inside the filesystem", fsys: built, path: "/../../etc/passwd",
			wantStatus: 200, wantBody: "Dopamine Chess",
		},
		{
			name: "no build yet gives a clear 503", fsys: fstest.MapFS{".gitkeep": {}}, path: "/",
			wantStatus: 503, wantBody: "web app not built",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Handler(tt.fsys).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body = %q, want it to contain %q", rec.Body.String(), tt.wantBody)
			}
			if tt.wantCache != "" {
				if got := rec.Header().Get("Cache-Control"); got != tt.wantCache {
					t.Errorf("Cache-Control = %q, want %q", got, tt.wantCache)
				}
			}
			if tt.wantTypeHas != "" {
				if got := rec.Header().Get("Content-Type"); !strings.Contains(got, tt.wantTypeHas) {
					t.Errorf("Content-Type = %q, want it to contain %q", got, tt.wantTypeHas)
				}
			}
		})
	}
}

// The committed dist/ holds only .gitkeep, so Dist must still be usable.
func TestDistIsReadable(t *testing.T) {
	if _, err := Dist().Open("."); err != nil {
		t.Fatalf("Dist().Open(\".\"): %v", err)
	}
}
