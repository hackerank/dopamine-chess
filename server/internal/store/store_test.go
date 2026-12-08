package store

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hackerank/dopamine-chess/server/internal/auth"
	"github.com/hackerank/dopamine-chess/server/internal/db"
	"github.com/hackerank/dopamine-chess/server/internal/testdb"
)

const hashA = "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g"

var (
	magnusEmail = auth.Identifier{Kind: auth.KindEmail, Value: "magnus@example.com"}
	hikaruPhone = auth.Identifier{Kind: auth.KindPhone, Value: "+919812345678"}
)

func newStore(t *testing.T) (*Store, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.New(t)
	if _, err := db.Migrate(context.Background(), pool, db.Migrations(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	return New(pool), pool
}

func mustCreate(t *testing.T, s *Store, handle string, id auth.Identifier) User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), handle, id, hashA)
	if err != nil {
		t.Fatalf("CreateUser(%s): %v", handle, err)
	}
	return u
}

func TestCreateUser(t *testing.T) {
	s, _ := newStore(t)
	u := mustCreate(t, s, "Magnus", magnusEmail)
	if u.ID == "" || u.Handle != "Magnus" || u.Email == nil || *u.Email != magnusEmail.Value || u.Phone != nil || u.CreatedAt.IsZero() {
		t.Errorf("got %+v", u)
	}
	p := mustCreate(t, s, "Hikaru", hikaruPhone)
	if p.Phone == nil || *p.Phone != hikaruPhone.Value || p.Email != nil {
		t.Errorf("phone user: got %+v", p)
	}
}

func TestCreateUserConflicts(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	mustCreate(t, s, "Magnus", magnusEmail)
	mustCreate(t, s, "Hikaru", hikaruPhone)

	tests := []struct {
		name   string
		handle string
		id     auth.Identifier
		want   error
	}{
		{"handle in another letter case", "MAGNUS", auth.Identifier{Kind: auth.KindEmail, Value: "new@example.com"}, ErrHandleTaken},
		{"email in use", "Fabiano", magnusEmail, ErrEmailTaken},
		{"phone in use", "Fabiano", hikaruPhone, ErrPhoneTaken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := s.CreateUser(ctx, tt.handle, tt.id, hashA); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestCredentials(t *testing.T) {
	ctx := context.Background()
	s, pool := newStore(t)
	magnus := mustCreate(t, s, "Magnus", magnusEmail)
	hikaru := mustCreate(t, s, "Hikaru", hikaruPhone)
	// A bot that happens to have an email must never be found for a log-in.
	if _, err := pool.Exec(ctx, "INSERT INTO users (handle, email, is_bot) VALUES ('RookBot', 'bot@example.com', true)"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		id      auth.Identifier
		wantID  string
		wantErr error
	}{
		{"by email", magnusEmail, magnus.ID, nil},
		{"by phone", hikaruPhone, hikaru.ID, nil},
		{"unknown email", auth.Identifier{Kind: auth.KindEmail, Value: "nobody@example.com"}, "", ErrNotFound},
		{"bots cannot sign in", auth.Identifier{Kind: auth.KindEmail, Value: "bot@example.com"}, "", ErrNotFound},
		{"an email is not looked up as a phone", auth.Identifier{Kind: auth.KindPhone, Value: magnusEmail.Value}, "", ErrNotFound},
		{"SQL in the value is just a value", auth.Identifier{Kind: auth.KindEmail, Value: "' OR '1'='1"}, "", ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, hash, err := s.Credentials(ctx, tt.id)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (u.ID != tt.wantID || hash != hashA) {
				t.Errorf("got user %s with hash %q", u.ID, hash)
			}
		})
	}
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	s, pool := newStore(t)
	magnus := mustCreate(t, s, "Magnus", magnusEmail)

	live := []byte("live-session-hash")
	if err := s.CreateSession(ctx, magnus.ID, live, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if u, err := s.UserBySession(ctx, live); err != nil || u.ID != magnus.ID {
		t.Fatalf("UserBySession = %+v, %v; want Magnus", u, err)
	}

	expired := []byte("expired-session-hash")
	if err := s.CreateSession(ctx, magnus.ID, expired, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserBySession(ctx, expired); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired session: error = %v, want ErrNotFound", err)
	}

	if _, err := s.DeleteExpiredSessions(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM sessions").Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 1 {
		t.Errorf("%d sessions after deleting expired ones, want 1 (the live one)", left)
	}

	if err := s.DeleteSession(ctx, live); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserBySession(ctx, live); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted session: error = %v, want ErrNotFound", err)
	}
}

func TestRenameUser(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	magnus := mustCreate(t, s, "Magnus", magnusEmail)
	mustCreate(t, s, "Hikaru", hikaruPhone)

	if u, err := s.RenameUser(ctx, magnus.ID, "MagnusC"); err != nil || u.Handle != "MagnusC" {
		t.Errorf("rename = %+v, %v", u, err)
	}
	if _, err := s.RenameUser(ctx, magnus.ID, "hikaru"); !errors.Is(err, ErrHandleTaken) {
		t.Errorf("rename to another user's handle in lower case: error = %v, want ErrHandleTaken", err)
	}
	if u, err := s.RenameUser(ctx, magnus.ID, "MAGNUSC"); err != nil || u.Handle != "MAGNUSC" {
		t.Errorf("changing the case of your own handle should work: %+v, %v", u, err)
	}
}

// Security review L2: a password change ends every session of the user,
// the current one included, and starts one fresh session in its place.
func TestChangePasswordReplacesAllSessions(t *testing.T) {
	ctx := context.Background()
	s, pool := newStore(t)
	magnus := mustCreate(t, s, "Magnus", magnusEmail)
	hikaru := mustCreate(t, s, "Hikaru", hikaruPhone)
	later := time.Now().Add(time.Hour)
	for _, h := range []string{"phone", "laptop", "tablet"} {
		if err := s.CreateSession(ctx, magnus.ID, []byte(h), later); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateSession(ctx, hikaru.ID, []byte("hikaru"), later); err != nil {
		t.Fatal(err)
	}

	if err := s.ChangePassword(ctx, magnus.ID, "new-hash", []byte("fresh"), later); err != nil {
		t.Fatal(err)
	}

	if hash, err := s.PasswordHash(ctx, magnus.ID); err != nil || hash != "new-hash" {
		t.Errorf("PasswordHash = %q, %v; want the new hash", hash, err)
	}
	rows, _ := pool.Query(ctx, "SELECT token_hash FROM sessions ORDER BY token_hash")
	var left []string
	for rows.Next() {
		var h []byte
		if err := rows.Scan(&h); err != nil {
			t.Fatal(err)
		}
		left = append(left, string(h))
	}
	if len(left) != 2 || left[0] != "fresh" || left[1] != "hikaru" {
		t.Errorf("sessions left = %v, want [fresh hikaru]: all of Magnus's old ones end, one new one starts", left)
	}
}

// Security review L3: the janitor removes expired sessions of every user,
// including people who never log in again.
func TestDeleteExpiredSessionsForEveryone(t *testing.T) {
	ctx := context.Background()
	s, pool := newStore(t)
	magnus := mustCreate(t, s, "Magnus", magnusEmail)
	hikaru := mustCreate(t, s, "Hikaru", hikaruPhone)
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	for _, sess := range []struct {
		user, hash string
		expires    time.Time
	}{
		{magnus.ID, "m-old", past}, {magnus.ID, "m-live", future},
		{hikaru.ID, "h-old-1", past}, {hikaru.ID, "h-old-2", past},
	} {
		if err := s.CreateSession(ctx, sess.user, []byte(sess.hash), sess.expires); err != nil {
			t.Fatal(err)
		}
	}

	deleted, err := s.DeleteExpiredSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 3 {
		t.Errorf("deleted %d sessions, want 3", deleted)
	}
	var left []byte
	if err := pool.QueryRow(ctx, "SELECT token_hash FROM sessions").Scan(&left); err != nil || string(left) != "m-live" {
		t.Errorf("left %q (%v), want only m-live", left, err)
	}
}
