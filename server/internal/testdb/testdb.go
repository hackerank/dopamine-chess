// Package testdb gives each integration test its own empty Postgres schema in
// the test database, so tests never share tables and never touch dev data.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// EnvVar names the variable holding the test database URL.
const EnvVar = "TEST_DATABASE_URL"

// New returns a pool whose search_path is a fresh schema, dropped when t ends.
// It skips the test when TEST_DATABASE_URL is unset, so `go test ./...` still
// runs without Docker; `make test` and CI always set it.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv(EnvVar)
	if url == "" {
		t.Skipf("%s is not set: skipping a test that needs Postgres (run `make test`)", EnvVar)
	}
	cfg, err := configFor(url)
	if err != nil {
		t.Fatalf("%s: %v", EnvVar, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	schema := "test_" + randomHex(t, 8)
	quoted := pgx.Identifier{schema}.Sanitize()

	admin, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	if err != nil {
		t.Fatalf("connecting to the test database: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatalf("creating schema %s: %v", schema, err)
	}

	// Every connection in the pool starts in the new schema.
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("creating pool: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("dropping schema %s: %v", schema, err)
		}
		admin.Close(ctx)
	})
	return pool
}

// configFor parses url and refuses any database whose name does not end in
// _test: tests create and drop schemas, which must never happen to dev data.
func configFor(url string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// Not wrapped: the parse error can echo the URL, password included.
		return nil, fmt.Errorf("not a valid Postgres URL")
	}
	if name := cfg.ConnConfig.Database; !strings.HasSuffix(name, "_test") {
		return nil, fmt.Errorf("database %q does not end in _test; refusing to run tests against it", name)
	}
	return cfg, nil
}

func randomHex(t testing.TB, n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("random schema name: %v", err)
	}
	return hex.EncodeToString(b)
}
