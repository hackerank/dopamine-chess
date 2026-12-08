package httpapi

import (
	"mime"
	"net/http"
	"slices"
	"strings"
)

// sameOriginJSON refuses state-changing API requests (anything but GET, HEAD
// and OPTIONS under /api/) unless they are JSON and carry an allowed Origin.
//
// Why both: a cross-site attack is usually an HTML form or a "simple" fetch
// from another site. The browser attaches our cookie to it, but such requests
// can only be form-encoded or text/plain, and the browser always sets Origin
// to the attacking page. Requiring JSON and our Origin closes both doors;
// SameSite=Lax on the cookie is a second lock on the same door.
func sameOriginJSON(allowed []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || isSafeMethod(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
			writeError(w, http.StatusForbidden, "Requests must be sent as JSON.")
			return
		}
		if origin := r.Header.Get("Origin"); !slices.Contains(allowed, origin) {
			writeError(w, http.StatusForbidden, "Cross-site request refused.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isSafeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
