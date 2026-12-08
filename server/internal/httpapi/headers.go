package httpapi

import "net/http"

// contentSecurityPolicy allows scripts, styles, images and requests only from
// our own origin. The built app has no inline scripts or styles, so nothing
// needs 'unsafe-inline'; an injected <script> from elsewhere would not run.
// frame-ancestors 'none' forbids other sites from framing our pages.
const contentSecurityPolicy = "default-src 'self'; base-uri 'self'; form-action 'self'; " +
	"frame-ancestors 'none'; object-src 'none'"

// securityHeaders sets browser protections on every response.
//   - CSP and X-Frame-Options: no other site can load our pages in a frame and
//     trick clicks on them (clickjacking); X-Frame-Options covers old browsers.
//   - nosniff: browsers trust our Content-Type instead of guessing.
//   - Referrer-Policy: our URLs are not sent to other sites in the Referer header.
//   - HSTS, only when cookies are Secure (that is, served over https): the
//     browser refuses plain http to this host for a year.
func securityHeaders(https bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if https {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
