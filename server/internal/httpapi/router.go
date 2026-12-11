// Package httpapi wires the HTTP routes, handlers and middleware.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/auth"
	"github.com/hackerank/dopamine-chess/server/internal/bots"
	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/ratelimit"
	"github.com/hackerank/dopamine-chess/server/internal/store"
	"github.com/hackerank/dopamine-chess/server/internal/workgate"
)

// Pinger is the one thing the health check needs from the database.
// *pgxpool.Pool satisfies it; tests use small fakes.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Deps are the handler's dependencies.
type Deps struct {
	Logger *slog.Logger
	// DB is nil when no database is configured. Assign it only when a pool
	// exists: a nil *pgxpool.Pool stored in an interface is not == nil.
	DB     Pinger
	Commit string
	// Web serves the built React app (and the SPA fallback).
	Web http.Handler

	// Store holds accounts and sessions. Routes that need it are only reached
	// with a session or a log-in, so tests of other routes may leave it nil.
	Store *store.Store
	// AllowedOrigins are the only origins whose state-changing requests are accepted.
	AllowedOrigins []string
	// CookieSecure marks the session cookie Secure (off only for local http).
	CookieSecure bool
	// TrustRealIP reads the client IP from X-Real-IP (on Railway only).
	TrustRealIP bool
	// Limits are the rate limiters; zero value means DefaultLimits().
	Limits Limits
	// NewHandle generates default handles; nil means auth.GenerateHandle.
	NewHandle func() (string, error)
	// HashGate caps simultaneous argon2id jobs; nil means DefaultHashSlots.
	HashGate *workgate.Gate
	// HashWait is how long a request waits for a slot before 503; 0 means 5s.
	HashWait time.Duration

	// Engines is the catalog of engine opponents and their levels.
	Engines []engine.Engine
	// EngineOnline reports whether an engine passed its startup check; nil
	// means every engine is offline (outside the Docker image).
	EngineOnline func(engineID string) bool
	// EnginesEnabled is the kill switch: false starts no new engine games.
	EnginesEnabled bool
	// Player makes the engine's moves (random legal ones when switched off).
	Player *bots.Player
	// GamesPerDay caps new engine games per player per 24 hours; 0 means 20.
	GamesPerDay int
}

// DefaultHashSlots is how many argon2id jobs may run at once. Each uses about
// 19 MiB, so 4 slots cap that memory near 76 MiB however many requests arrive.
// A fixed number rather than runtime.NumCPU(): containers can report the
// host's cores, not their own share.
const DefaultHashSlots = 4

// Limits are the in-memory rate limiters for log-in and sign-up.
type Limits struct {
	LoginPerIdentifier *ratelimit.Limiter
	LoginPerIP         *ratelimit.Limiter
	SignupPerIP        *ratelimit.Limiter
}

// DefaultLimits: 10 failed log-ins per identifier and 50 per IP every 15
// minutes; 10 sign-ups per IP per hour.
func DefaultLimits() Limits {
	return Limits{
		LoginPerIdentifier: ratelimit.New(10, 15*time.Minute),
		LoginPerIP:         ratelimit.New(50, 15*time.Minute),
		SignupPerIP:        ratelimit.New(10, time.Hour),
	}
}

// NewHandler returns the server's root handler: all routes plus, from the
// outside in, request logging, security headers, the cross-site check and
// session loading.
func NewHandler(d Deps) http.Handler {
	a := &api{
		logger:       d.Logger,
		db:           d.DB,
		commit:       d.Commit,
		store:        d.Store,
		limits:       d.Limits,
		cookieSecure: d.CookieSecure,
		trustRealIP:  d.TrustRealIP,
		newHandle:    d.NewHandle,
		hashGate:     d.HashGate,
		hashWait:     d.HashWait,

		engines:         d.Engines,
		engineAvailable: d.EngineOnline,
		enginesEnabled:  d.EnginesEnabled,
		player:          d.Player,
		gamesPerDay:     d.GamesPerDay,
	}
	if a.player == nil {
		a.player = bots.NewPlayer(nil, d.Logger) // no engines: random legal moves
	}
	if a.gamesPerDay == 0 {
		a.gamesPerDay = DefaultGamesPerDay
	}
	if a.limits.LoginPerIdentifier == nil || a.limits.LoginPerIP == nil || a.limits.SignupPerIP == nil {
		a.limits = DefaultLimits()
	}
	if a.newHandle == nil {
		a.newHandle = auth.GenerateHandle
	}
	if a.hashGate == nil {
		a.hashGate = workgate.New(DefaultHashSlots)
	}
	if a.hashWait == 0 {
		a.hashWait = 5 * time.Second
	}

	web := d.Web
	if web == nil {
		web = http.NotFoundHandler()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /api/version", a.version)
	mux.HandleFunc("POST /api/position", a.position)

	// Accounts. Everything that changes an account is under /api/me and acts
	// on the session's own user: there is no user id in any URL to tamper with.
	mux.HandleFunc("POST /api/auth/signup", a.signup)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/me", a.requireAuth(a.me))
	mux.HandleFunc("PATCH /api/me", a.requireAuth(a.rename))
	mux.HandleFunc("POST /api/me/password", a.requireAuth(a.changePassword))

	// Engine games. Every route needs a session, and every /api/games/{id}
	// route answers 404 to anyone who is not a player in that game.
	mux.HandleFunc("GET /api/bots", a.requireAuth(a.listBots))
	mux.HandleFunc("POST /api/games", a.requireAuth(a.createGame))
	mux.HandleFunc("GET /api/games/{id}", a.requireAuth(a.getGame))
	mux.HandleFunc("POST /api/games/{id}/moves", a.requireAuth(a.playMove))
	mux.HandleFunc("POST /api/games/{id}/bot-turn", a.requireAuth(a.botTurn))
	mux.HandleFunc("POST /api/games/{id}/resign", a.requireAuth(a.resign))

	// Unknown API paths get a JSON 404 instead of index.html, so typos fail loudly.
	mux.HandleFunc("GET /api", a.apiNotFound)
	mux.HandleFunc("GET /api/", a.apiNotFound)
	// Everything else is the web app; unknown paths fall back to index.html.
	mux.Handle("GET /", web)

	var h http.Handler = mux
	h = a.loadSession(h)
	h = sameOriginJSON(d.AllowedOrigins, h) // reject cross-site requests before any database work
	h = securityHeaders(d.CookieSecure, h)  // on every response, refusals included
	return logRequests(d.Logger, h)
}
