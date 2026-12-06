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

	"github.com/hackerank/dopamine-chess/server/internal/config"
	"github.com/hackerank/dopamine-chess/server/internal/httpapi"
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

	// The database is optional locally. pgxpool.New does not connect yet, so
	// the server starts even while Postgres is down; /healthz reports it.
	var db httpapi.Pinger
	if cfg.DatabaseURL != "" {
		pool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
		if err != nil {
			// Deliberately not wrapping err: a parse error could echo parts of the URL.
			return errors.New("DATABASE_URL is set but is not a valid Postgres connection string")
		}
		defer pool.Close()
		db = pool
	}

	srv := &http.Server{
		Addr: net.JoinHostPort("0.0.0.0", cfg.Port),
		Handler: httpapi.NewHandler(httpapi.Deps{
			Logger: logger,
			DB:     db,
			Commit: cfg.Commit,
			Web:    webui.Handler(webui.Dist()),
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
			"database_configured", db != nil,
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
