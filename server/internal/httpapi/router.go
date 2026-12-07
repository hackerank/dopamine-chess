// Package httpapi wires the HTTP routes, handlers and middleware.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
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
}

// NewHandler returns the server's root handler: all routes plus request logging.
func NewHandler(d Deps) http.Handler {
	a := &api{logger: d.Logger, db: d.DB, commit: d.Commit}

	web := d.Web
	if web == nil {
		web = http.NotFoundHandler()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /api/version", a.version)
	mux.HandleFunc("POST /api/position", a.position)
	// Unknown API paths get a JSON 404 instead of index.html, so typos fail loudly.
	mux.HandleFunc("GET /api", a.apiNotFound)
	mux.HandleFunc("GET /api/", a.apiNotFound)
	// Everything else is the web app; unknown paths fall back to index.html.
	mux.Handle("GET /", web)

	return logRequests(d.Logger, mux)
}
