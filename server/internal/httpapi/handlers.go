package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/store"
	"github.com/hackerank/dopamine-chess/server/internal/workgate"
)

// dbPingTimeout bounds how long /healthz waits for the database.
const dbPingTimeout = 2 * time.Second

type api struct {
	logger       *slog.Logger
	db           Pinger
	commit       string
	store        *store.Store
	limits       Limits
	cookieSecure bool
	trustRealIP  bool
	newHandle    func() (string, error)
	hashGate     *workgate.Gate
	hashWait     time.Duration

	engines         []engine.Engine
	engineAvailable func(engineID string) bool
	enginesEnabled  bool
	player          *bots.Player
	gamesPerDay     int
	turns           turnGuard
}

type healthResponse struct {
	Status string `json:"status"` // "ok" (200) or "unavailable" (503)
	DB     string `json:"db"`     // "ok", "unconfigured" or "error"
}

type versionResponse struct {
	Commit string `json:"commit"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func (a *api) healthz(w http.ResponseWriter, r *http.Request) {
	if a.db == nil {
		a.writeJSON(w, http.StatusOK, healthResponse{Status: "ok", DB: "unconfigured"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), dbPingTimeout)
	defer cancel()

	if err := a.db.Ping(ctx); err != nil {
		// The driver error goes to the log only; the response stays generic.
		a.logger.ErrorContext(ctx, "database ping failed", "err", err)
		a.writeJSON(w, http.StatusServiceUnavailable, healthResponse{Status: "unavailable", DB: "error"})
		return
	}
	a.writeJSON(w, http.StatusOK, healthResponse{Status: "ok", DB: "ok"})
}

func (a *api) version(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, versionResponse{Commit: a.commit})
}

func (a *api) apiNotFound(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusNotFound, errorResponse{Error: "not found"})
}

// writeJSON sends v as JSON. These responses describe live state, so they are never cached.
func (a *api) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The status line is already sent, so logging is all we can do.
		a.logger.Error("writing JSON response", "err", err)
	}
}
