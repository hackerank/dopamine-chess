// Package store reads and writes accounts and sessions in Postgres.
//
// Every query is a constant string with $1, $2 ... placeholders; values travel
// separately from the SQL, so no input can change what a query does.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hackerank/dopamine-chess/server/internal/auth"
)

// User is an account as the rest of the app sees it (never the password hash).
type User struct {
	ID        string
	Handle    string
	Email     *string
	Phone     *string
	CreatedAt time.Time
}

var (
	ErrNotFound    = errors.New("not found")
	ErrHandleTaken = errors.New("handle taken")
	ErrEmailTaken  = errors.New("email taken")
	ErrPhoneTaken  = errors.New("phone taken")
)

// uniqueViolation is Postgres's error code for a unique index or constraint.
const uniqueViolation = "23505"

// Which unique constraint failed decides the error. Letting the database
// decide (instead of checking first) is the only race-free way: two sign-ups
// at the same moment cannot both pass a check and then both insert.
var constraintErrors = map[string]error{
	"users_handle_lower_unique": ErrHandleTaken,
	"users_email_unique":        ErrEmailTaken,
	"users_phone_unique":        ErrPhoneTaken,
}

// userColumns is the column list every User is scanned from.
const userColumns = "id::text, handle, email, phone, created_at"

// Store wraps the connection pool.
type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func scanUser(row pgx.Row, extra ...any) (User, error) {
	var u User
	dest := append([]any{&u.ID, &u.Handle, &u.Email, &u.Phone, &u.CreatedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	return u, nil
}

// asConflict turns a unique violation into ErrHandleTaken, ErrEmailTaken or
// ErrPhoneTaken; any other error is returned wrapped.
func asConflict(err error, doing string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		if mapped, ok := constraintErrors[pgErr.ConstraintName]; ok {
			return mapped
		}
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// CreateUser inserts a person with an email or a phone (by id.Kind).
func (s *Store) CreateUser(ctx context.Context, handle string, id auth.Identifier, passwordHash string) (User, error) {
	var email, phone *string
	if id.Kind == auth.KindEmail {
		email = &id.Value
	} else {
		phone = &id.Value
	}
	row := s.pool.QueryRow(ctx,
		`INSERT INTO users (handle, email, phone, password_hash) VALUES ($1, $2, $3, $4)
		 RETURNING `+userColumns,
		handle, email, phone, passwordHash)
	u, err := scanUser(row)
	if err != nil {
		return User{}, asConflict(err, "creating user")
	}
	return u, nil
}

// Credentials finds a person (never a bot) by email or phone and returns their
// password hash for checking.
func (s *Store) Credentials(ctx context.Context, id auth.Identifier) (User, string, error) {
	// Two fixed queries rather than one with a column name pasted in.
	query := `SELECT ` + userColumns + `, password_hash FROM users WHERE email = $1 AND NOT is_bot`
	if id.Kind == auth.KindPhone {
		query = `SELECT ` + userColumns + `, password_hash FROM users WHERE phone = $1 AND NOT is_bot`
	}
	var hash string
	u, err := scanUser(s.pool.QueryRow(ctx, query, id.Value), &hash)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return User{}, "", ErrNotFound
		}
		return User{}, "", fmt.Errorf("finding user: %w", err)
	}
	return u, hash, nil
}

// CreateSession stores a session by the hash of its token.
func (s *Store) CreateSession(ctx context.Context, userID string, tokenHash []byte, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		"INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)",
		tokenHash, userID, expiresAt)
	if err != nil {
		return fmt.Errorf("creating session: %w", err)
	}
	return nil
}

// UserBySession returns the user of an unexpired session.
func (s *Store) UserBySession(ctx context.Context, tokenHash []byte) (User, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT u.id::text, u.handle, u.email, u.phone, u.created_at
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = $1 AND s.expires_at > now()`,
		tokenHash)
	u, err := scanUser(row)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("loading session: %w", err)
	}
	return u, err
}

// DeleteSession ends one session (log out).
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if _, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE token_hash = $1", tokenHash); err != nil {
		return fmt.Errorf("deleting session: %w", err)
	}
	return nil
}

// DeleteExpiredSessions removes every expired session, for all users, and
// says how many it removed. The server's janitor runs it every hour.
func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE expires_at <= now()")
	if err != nil {
		return 0, fmt.Errorf("deleting expired sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

// RenameUser changes a handle; ErrHandleTaken if another account has it in any letter case.
func (s *Store) RenameUser(ctx context.Context, userID, handle string) (User, error) {
	row := s.pool.QueryRow(ctx,
		"UPDATE users SET handle = $2 WHERE id = $1 RETURNING "+userColumns,
		userID, handle)
	u, err := scanUser(row)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return User{}, ErrNotFound
		}
		return User{}, asConflict(err, "renaming user")
	}
	return u, nil
}

// PasswordHash returns a user's stored hash (to check the current password).
func (s *Store) PasswordHash(ctx context.Context, userID string) (string, error) {
	var hash *string
	err := s.pool.QueryRow(ctx, "SELECT password_hash FROM users WHERE id = $1", userID).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && hash == nil) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("reading password hash: %w", err)
	}
	return *hash, nil
}

// ChangePassword stores a new hash, ends every session of the user (the
// current one included) and starts one fresh session, all in one transaction:
// there is no moment when the new password is set but an old token, from this
// browser or any other, still works.
func (s *Store) ChangePassword(ctx context.Context, userID, newHash string, newTokenHash []byte, expiresAt time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback(ctx) // no effect after Commit

	if _, err := tx.Exec(ctx, "UPDATE users SET password_hash = $2 WHERE id = $1", userID, newHash); err != nil {
		return fmt.Errorf("updating password: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", userID); err != nil {
		return fmt.Errorf("ending sessions: %w", err)
	}
	if _, err := tx.Exec(ctx,
		"INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)",
		newTokenHash, userID, expiresAt); err != nil {
		return fmt.Errorf("starting the new session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("committing password change: %w", err)
	}
	return nil
}
