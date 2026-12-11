// Command server runs the Dopamine Chess HTTP service: the JSON API and the
// embedded web app, from one origin.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
	"github.com/hackerank/dopamine-chess/server/internal/config"
	"github.com/hackerank/dopamine-chess/server/internal/db"
	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/httpapi"
	"github.com/hackerank/dopamine-chess/server/internal/ratelimit"
	"github.com/hackerank/dopamine-chess/server/internal/store"
	"github.com/hackerank/dopamine-chess/server/internal/webui"
)

const shutdownTimeout = 10 * time.Second

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	// ctx is cancelled on Ctrl-C (SIGINT) or when the platform stops us (SIGTERM).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		// Deliberately not wrapping err: a parse error could echo parts of the URL.
		return errors.New("DATABASE_URL is not a valid Postgres connection string")
	}
	defer pool.Close()

	// Bring the schema up to date before serving anything. If this fails the
	// process exits, so a deploy with a broken migration never takes traffic.
	if err := prepareDatabase(ctx, pool, logger); err != nil {
		return err
	}

	// Rate-limit counters live in memory; a sweeper drops idle keys every minute.
	limits := httpapi.DefaultLimits()
	for _, l := range []*ratelimit.Limiter{limits.LoginPerIdentifier, limits.LoginPerIP, limits.SignupPerIP} {
		go l.RunSweeper(ctx, time.Minute)
	}

	// Expired sessions already count as none; the janitor deletes their rows.
	accounts := store.New(pool)
	go runSessionJanitor(ctx, accounts, logger)

	// Engines: checked once at startup. One that fails is unavailable and
	// logged, and the server starts anyway. With ENGINES_ENABLED=false
	// nothing is started and bots play random legal moves.
	catalog, setups := engine.Catalog(cfg.EngineDir)
	var chooser bots.Chooser // stays nil (random moves) unless engines are on
	online := func(string) bool { return false }
	if cfg.EnginesEnabled {
		engines := engine.NewManager(engine.Config{
			Engines: catalog, Setups: setups, MaxSearches: cfg.EngineMaxSearches, Logger: logger,
		})
		defer engines.Close()
		failed := engines.Check(ctx)
		logger.Info("engines checked", "engines", len(catalog), "unavailable", len(failed))
		go engines.RunIdleStopper(ctx)
		chooser, online = engines, engines.Available
	}
	player := bots.NewPlayer(chooser, logger)

	srv := &http.Server{
		Addr: net.JoinHostPort("0.0.0.0", cfg.Port),
		Handler: httpapi.NewHandler(httpapi.Deps{
			Logger:         logger,
			DB:             pool,
			Commit:         cfg.Commit,
			Web:            webui.Handler(webui.Dist()),
			Store:          accounts,
			AllowedOrigins: cfg.AllowedOrigins,
			CookieSecure:   cfg.CookieSecure,
			TrustRealIP:    cfg.TrustRealIP,
			Limits:         limits,
			Engines:        catalog,
			EngineOnline:   online,
			EnginesEnabled: cfg.EnginesEnabled,
			Player:         player,
		}),
		ReadHeaderTimeout: 5 * time.Second,  // slow-header (Slowloris) protection
		ReadTimeout:       15 * time.Second, // whole request, including body
		WriteTimeout:      15 * time.Second, // whole response
		IdleTimeout:       60 * time.Second, // keep-alive connections
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server listening",
			"addr", srv.Addr,
			"commit", cfg.Commit,
			"allowed_origins", cfg.AllowedOrigins,
			"cookie_secure", cfg.CookieSecure,
			"trust_real_ip", cfg.TrustRealIP,
			"engines_enabled", cfg.EnginesEnabled,
			"engine_dir", cfg.EngineDir,
			"engine_max_searches", cfg.EngineMaxSearches,
		)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		// ListenAndServe only returns early on a real failure, such as the port being taken.
		return fmt.Errorf("listening on %s: %w", srv.Addr, err)
	case <-ctx.Done():
	}

	stop() // restore default signal handling: a second Ctrl-C exits immediately
	logger.Info("shutting down", "timeout", shutdownTimeout.String())

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	logger.Info("server stopped cleanly")
	return nil
}

// startupTimeout bounds the first connection to the database.
const startupTimeout = 5 * time.Second

// prepareDatabase checks that Postgres answers, then applies pending migrations.
func prepareDatabase(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
	pingCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("connecting to the database: %w", err)
	}

	applied, err := db.Migrate(ctx, pool, db.Migrations(), logger)
	if err != nil {
		return fmt.Errorf("migrating the database: %w", err)
	}
	logger.Info("database ready", "migrations_applied", len(applied))
	return nil
}

// sessionJanitorInterval is how often expired session rows are deleted.
const sessionJanitorInterval = time.Hour

// runSessionJanitor deletes expired sessions now and then every hour, until
// ctx is cancelled. Failures are logged and retried at the next tick.
func runSessionJanitor(ctx context.Context, accounts *store.Store, logger *slog.Logger) {
	ticker := time.NewTicker(sessionJanitorInterval)
	defer ticker.Stop()
	for {
		deleted, err := accounts.DeleteExpiredSessions(ctx)
		if err != nil && ctx.Err() == nil {
			logger.Error("deleting expired sessions", "err", err)
		} else if deleted > 0 {
			logger.Info("expired sessions deleted", "count", deleted)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
