package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hackerank/dopamine-chess/server/internal/testdb"
)

// Postgres error codes the schema is expected to raise.
const (
	ok             = ""
	uniqueViolated = "23505"
	checkViolated  = "23514"
	notNull        = "23502"
	foreignKey     = "23503"
)

// A stand-in hash: the database only requires one to be present, not its format.
const someHash = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g"

// migrated returns a pool on a fresh schema with the real migrations applied.
func migrated(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := testdb.New(t)
	if _, err := Migrate(context.Background(), pool, Migrations(), discard); err != nil {
		t.Fatalf("migrating: %v", err)
	}
	return pool
}

// user is one row to insert; nil means SQL NULL.
type user struct {
	handle any
	email  any
	phone  any
	hash   any
	isBot  bool
}

func insertUser(ctx context.Context, pool *pgxpool.Pool, u user) error {
	_, err := pool.Exec(ctx,
		"INSERT INTO users (handle, email, phone, password_hash, is_bot) VALUES ($1, $2, $3, $4, $5)",
		u.handle, u.email, u.phone, u.hash, u.isBot)
	return err
}

func codeOf(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	if err != nil {
		return "not a Postgres error: " + err.Error()
	}
	return ok
}

func TestUsersTableRules(t *testing.T) {
	magnus := user{handle: "Magnus", email: "magnus@example.com", hash: someHash}

	tests := []struct {
		name     string
		existing []user
		insert   user
		wantCode string
	}{
		{name: "human with an email", insert: user{handle: "BoldBishop482", email: "a@example.com", hash: someHash}, wantCode: ok},
		{name: "human with a phone", insert: user{handle: "CalmKnight007", phone: "+919812345678", hash: someHash}, wantCode: ok},
		{name: "bot needs no email, phone or password", insert: user{handle: "RookBot", isBot: true}, wantCode: ok},

		{name: "handle is required", insert: user{email: "a@example.com", hash: someHash}, wantCode: notNull},
		{name: "handle too short", insert: user{handle: "ab", email: "a@example.com", hash: someHash}, wantCode: checkViolated},
		{name: "handle too long", insert: user{handle: strings.Repeat("a", 21), email: "a@example.com", hash: someHash}, wantCode: checkViolated},
		{name: "handle starts with a digit", insert: user{handle: "1Magnus", email: "a@example.com", hash: someHash}, wantCode: checkViolated},
		{name: "handle with a space", insert: user{handle: "Mag nus", email: "a@example.com", hash: someHash}, wantCode: checkViolated},
		{name: "handle of exactly 20 characters", insert: user{handle: strings.Repeat("a", 20), email: "a@example.com", hash: someHash}, wantCode: ok},

		{name: "phone without +", insert: user{handle: "Phoney", phone: "919812345678", hash: someHash}, wantCode: checkViolated},
		{name: "phone with too few digits", insert: user{handle: "Phoney", phone: "+1234567", hash: someHash}, wantCode: checkViolated},
		{name: "phone with too many digits", insert: user{handle: "Phoney", phone: "+1234567890123456", hash: someHash}, wantCode: checkViolated},
		{name: "phone country code starting with 0", insert: user{handle: "Phoney", phone: "+0123456789", hash: someHash}, wantCode: checkViolated},

		{name: "human without email or phone", insert: user{handle: "Ghost", hash: someHash}, wantCode: checkViolated},
		{name: "human without a password hash", insert: user{handle: "Ghost", email: "g@example.com"}, wantCode: checkViolated},

		{name: "handle taken in another letter case", existing: []user{magnus}, insert: user{handle: "magnus", email: "other@example.com", hash: someHash}, wantCode: uniqueViolated},
		{name: "email already in use", existing: []user{magnus}, insert: user{handle: "Other", email: "magnus@example.com", hash: someHash}, wantCode: uniqueViolated},
		{
			name:     "phone already in use",
			existing: []user{{handle: "First", phone: "+919812345678", hash: someHash}},
			insert:   user{handle: "Second", phone: "+919812345678", hash: someHash},
			wantCode: uniqueViolated,
		},
		{
			name:     "many users without an email",
			existing: []user{{handle: "First", phone: "+919812345678", hash: someHash}},
			insert:   user{handle: "Second", phone: "+919812345679", hash: someHash},
			wantCode: ok,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			pool := migrated(t)
			for _, u := range tt.existing {
				if err := insertUser(ctx, pool, u); err != nil {
					t.Fatalf("setup insert: %v", err)
				}
			}
			if got := codeOf(insertUser(ctx, pool, tt.insert)); got != tt.wantCode {
				t.Errorf("insert error code = %q, want %q", got, tt.wantCode)
			}
		})
	}
}

func TestUsersDefaults(t *testing.T) {
	ctx := context.Background()
	pool := migrated(t)

	var id string
	var isBot bool
	var hasCreatedAt bool
	err := pool.QueryRow(ctx,
		`INSERT INTO users (handle, email, password_hash) VALUES ('Tal', 't@example.com', $1)
		 RETURNING id::text, is_bot, created_at IS NOT NULL`, someHash).Scan(&id, &isBot, &hasCreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 36 || isBot || !hasCreatedAt {
		t.Errorf("got id=%q is_bot=%v created_at set=%v; want a uuid, false, true", id, isBot, hasCreatedAt)
	}
}

func TestSessionsTableRules(t *testing.T) {
	ctx := context.Background()
	pool := migrated(t)

	var userID string
	if err := pool.QueryRow(ctx,
		"INSERT INTO users (handle, email, password_hash) VALUES ('Tal', 't@example.com', $1) RETURNING id",
		someHash).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	insertSession := func(hash []byte, user string) error {
		_, err := pool.Exec(ctx,
			"INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, now() + interval '30 days')",
			hash, user)
		return err
	}

	if err := insertSession([]byte("hash-one"), userID); err != nil {
		t.Fatalf("valid session: %v", err)
	}
	if got := codeOf(insertSession([]byte("hash-one"), userID)); got != uniqueViolated {
		t.Errorf("duplicate token hash: code %q, want %q", got, uniqueViolated)
	}
	if got := codeOf(insertSession([]byte("hash-two"), "00000000-0000-0000-0000-000000000000")); got != foreignKey {
		t.Errorf("session for a missing user: code %q, want %q", got, foreignKey)
	}

	// Deleting the user deletes their sessions.
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM sessions").Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d sessions left after deleting their user, want 0", left)
	}
}
