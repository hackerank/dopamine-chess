// Package db owns the database schema: numbered SQL migrations compiled into
// the binary and applied in order at startup.
package db

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// migration is one numbered SQL file, e.g. 0001_users_sessions.sql.
type migration struct {
	version int
	name    string // file name without ".sql"
	sql     string
}

// fileName is the only accepted migration name: four digits, an underscore,
// a lower-case name, ".sql". Strict names make the order obvious at a glance.
var fileName = regexp.MustCompile(`^([0-9]{4})_([a-z0-9_]+)\.sql$`)

// lockKey identifies our Postgres advisory lock. Any fixed number works as long
// as nothing else in the database uses the same one.
const lockKey int64 = 4_242_001

// loadMigrations reads and orders the migration files in fsys.
func loadMigrations(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("reading migrations: %w", err)
	}

	migrations := []migration{}
	seen := map[int]string{}
	for _, entry := range entries {
		match := fileName.FindStringSubmatch(entry.Name())
		if entry.IsDir() || match == nil {
			return nil, fmt.Errorf("migration %q must be a file named NNNN_lower_case_name.sql", entry.Name())
		}
		version, _ := strconv.Atoi(match[1]) // four digits always parse
		if version == 0 {
			return nil, fmt.Errorf("migration %q: numbering starts at 0001", entry.Name())
		}
		if other, dup := seen[version]; dup {
			return nil, fmt.Errorf("migrations %q and %q share the number %04d", other, entry.Name(), version)
		}
		seen[version] = entry.Name()

		body, err := fs.ReadFile(fsys, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("reading migration %q: %w", entry.Name(), err)
		}
		migrations = append(migrations, migration{
			version: version,
			name:    strings.TrimSuffix(entry.Name(), ".sql"),
			sql:     string(body),
		})
	}

	slices.SortFunc(migrations, func(a, b migration) int { return cmp.Compare(a.version, b.version) })
	return migrations, nil
}

// Migrate applies every migration in fsys that schema_migrations has not
// recorded yet, in version order, and returns the names it applied.
//
// Each migration runs in its own transaction together with its row in
// schema_migrations, so it is either fully applied and recorded, or not at
// all. The whole run holds a Postgres advisory lock, so two servers starting
// at the same moment take turns instead of racing.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, logger *slog.Logger) ([]string, error) {
	migrations, err := loadMigrations(fsys)
	if err != nil {
		return nil, err
	}

	// The advisory lock belongs to one connection, so hold one for the whole run.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquiring a connection: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey); err != nil {
		return nil, fmt.Errorf("taking the migration lock: %w", err)
	}
	defer func() {
		// context.Background: release the lock even if ctx was cancelled.
		if _, err := conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lockKey); err != nil {
			logger.Error("releasing the migration lock", "err", err)
		}
	}()

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    integer PRIMARY KEY,
			name       text NOT NULL,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
		return nil, fmt.Errorf("creating schema_migrations: %w", err)
	}

	rows, err := conn.Query(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("reading schema_migrations: %w", err)
	}
	done, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return nil, fmt.Errorf("reading schema_migrations: %w", err)
	}

	applied := []string{}
	for _, m := range migrations {
		if slices.Contains(done, m.version) {
			continue
		}
		if err := apply(ctx, conn, m); err != nil {
			return applied, fmt.Errorf("migration %s failed and was rolled back: %w", m.name, err)
		}
		logger.Info("migration applied", "name", m.name)
		applied = append(applied, m.name)
	}
	return applied, nil
}

// apply runs one migration and records it, in a single transaction.
func apply(ctx context.Context, conn *pgxpool.Conn, m migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback(ctx) // no effect once Commit has succeeded

	// Exec without arguments uses Postgres's simple protocol, which allows a
	// file to contain several statements.
	if _, err := tx.Exec(ctx, m.sql); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		"INSERT INTO schema_migrations (version, name) VALUES ($1, $2)", m.version, m.name); err != nil {
		return fmt.Errorf("recording the migration: %w", err)
	}
	return tx.Commit(ctx)
}
