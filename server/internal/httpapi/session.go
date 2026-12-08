package httpapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/auth"
	"github.com/hackerank/dopamine-chess/server/internal/store"
)

const sessionLifetime = 30 * 24 * time.Hour // fixed from log-in; no renewal

// sessionCookieName is "__Host-dc_session" over https and "dc_session" on
// local http. Browsers only accept a __Host- cookie that is Secure, has
// Path=/ and no Domain, so no other subdomain can plant or override it
// (security review I2). The prefix needs Secure, so plain http cannot use it.
func sessionCookieName(secure bool) string {
	if secure {
		return "__Host-dc_session"
	}
	return "dc_session"
}

type sessionKey struct{}

// session is the logged-in user of a request and the hash of their token.
type session struct {
	user      store.User
	tokenHash []byte
}

func sessionFrom(ctx context.Context) (session, bool) {
	s, ok := ctx.Value(sessionKey{}).(session)
	return s, ok
}

// loadSession attaches the session's user to the request when the cookie
// names a live session. A missing, malformed, unknown or expired token simply
// means "not logged in"; only a database failure is an error.
func (a *api) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName(a.cookieSecure))
		if err != nil || a.store == nil {
			next.ServeHTTP(w, r)
			return
		}
		hash, err := auth.HashToken(cookie.Value)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		user, err := a.store.UserBySession(r.Context(), hash)
		switch {
		case errors.Is(err, store.ErrNotFound):
			next.ServeHTTP(w, r)
		case err != nil:
			a.logger.ErrorContext(r.Context(), "loading session", "err", err)
			writeError(w, http.StatusInternalServerError, msgInternal)
		default:
			ctx := context.WithValue(r.Context(), sessionKey{}, session{user: user, tokenHash: hash})
			next.ServeHTTP(w, r.WithContext(ctx))
		}
	})
}

// requireAuth answers 401 unless the request has a session.
func (a *api) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := sessionFrom(r.Context()); !ok {
			writeError(w, http.StatusUnauthorized, "Log in to continue.")
			return
		}
		next(w, r)
	}
}

// setSessionCookie gives the browser its token. HttpOnly keeps it away from
// JavaScript (so an XSS bug cannot steal it), SameSite=Lax stops other sites'
// forms and fetches from sending it, and Secure keeps it off plain http.
func (a *api) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(a.cookieSecure),
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionLifetime.Seconds()),
		HttpOnly: true,
		Secure:   a.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *api) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(a.cookieSecure),
		Value:    "",
		Path:     "/",
		MaxAge:   -1, // sent as Max-Age=0: delete now
		HttpOnly: true,
		Secure:   a.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// clientIP is the address rate limits count against. On Railway the edge
// proxy puts the visitor's address in X-Real-IP; anywhere else that header is
// whatever the client chose to send, so only the socket address counts.
func (a *api) clientIP(r *http.Request) string {
	if a.trustRealIP {
		if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
