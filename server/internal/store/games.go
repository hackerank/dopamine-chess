package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Bot is an engine opponent's account.
type Bot struct {
	UserID      string
	Handle      string
	Engine      string
	Description string
}

// Player is one side of a game.
type Player struct {
	ID     string
	Handle string
	IsBot  bool
}

// Move is one stored half-move.
type Move struct {
	Ply       int
	UCI       string
	SAN       string
	PlayedBy  string // human, bot or fallback
	LatencyMS *int64 // engine time for bot moves
}

// Game is a game with its moves, the source of truth for its position.
type Game struct {
	ID        string
	White     Player
	Black     Player
	Engine    string // the bot side's engine
	Level     string
	Status    string
	Result    *string
	CreatedAt time.Time
	Moves     []Move
}

// Change is what one game action writes: an optional move, and the game's
// status and result after it.
type Change struct {
	Move   *Move
	Status string
	Result *string
}

var (
	// ErrDailyCap: the player has started their games for the day.
	ErrDailyCap = errors.New("daily game cap reached")
	// ErrPlyTaken: another request wrote this ply first.
	ErrPlyTaken = errors.New("that ply has already been played")
)

// CapError reports a reached daily cap and when the oldest counted game ages out.
type CapError struct {
	Limit      int
	RetryAfter time.Duration
}

func (e *CapError) Error() string { return ErrDailyCap.Error() }
func (e *CapError) Unwrap() error { return ErrDailyCap }

// uuidPattern: game and bot ids are checked before they reach a query, so a
// malformed id is simply "not found" rather than a database error.
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Bots lists the engine bots in Play-page order.
func (s *Store) Bots(ctx context.Context) ([]Bot, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id::text, u.handle, b.engine, b.description
		FROM bots b JOIN users u ON u.id = b.user_id
		ORDER BY b.position`)
	if err != nil {
		return nil, fmt.Errorf("listing bots: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Bot, error) {
		var b Bot
		err := r.Scan(&b.UserID, &b.Handle, &b.Engine, &b.Description)
		return b, err
	})
}

// BotByID returns the bot with that user id, or ErrNotFound (a person's id included).
func (s *Store) BotByID(ctx context.Context, id string) (Bot, error) {
	if !uuidPattern.MatchString(id) {
		return Bot{}, ErrNotFound
	}
	var b Bot
	err := s.pool.QueryRow(ctx, `
		SELECT u.id::text, u.handle, b.engine, b.description
		FROM bots b JOIN users u ON u.id = b.user_id
		WHERE b.user_id = $1`, id).Scan(&b.UserID, &b.Handle, &b.Engine, &b.Description)
	if errors.Is(err, pgx.ErrNoRows) {
		return Bot{}, ErrNotFound
	}
	if err != nil {
		return Bot{}, fmt.Errorf("loading bot: %w", err)
	}
	return b, nil
}

// CreateGame starts a game between a person and a bot, unless the person has
// already started perDay games in the last 24 hours (a *CapError).
//
// Counting from the games table means a restart cannot reset the cap. The
// person's users row is locked first, so two requests at the same moment
// count one after the other and cannot both slip under the cap.
func (s *Store) CreateGame(ctx context.Context, userID, botID, level string, userIsWhite bool, perDay int) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("creating game: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op after Commit

	if _, err := tx.Exec(ctx, "SELECT 1 FROM users WHERE id = $1 FOR UPDATE", userID); err != nil {
		return "", fmt.Errorf("locking player: %w", err)
	}
	var count int
	var oldest *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT count(*), min(created_at) FROM games
		WHERE (white_id = $1 OR black_id = $1) AND created_at > now() - interval '24 hours'`,
		userID).Scan(&count, &oldest); err != nil {
		return "", fmt.Errorf("counting games: %w", err)
	}
	if count >= perDay {
		wait := time.Hour
		if oldest != nil {
			wait = time.Until(oldest.Add(24 * time.Hour))
		}
		return "", &CapError{Limit: perDay, RetryAfter: max(wait, time.Second)}
	}

	white, black := userID, botID
	if !userIsWhite {
		white, black = botID, userID
	}
	var id string
	if err := tx.QueryRow(ctx,
		"INSERT INTO games (white_id, black_id, level) VALUES ($1, $2, $3) RETURNING id::text",
		white, black, level).Scan(&id); err != nil {
		return "", fmt.Errorf("inserting game: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("creating game: %w", err)
	}
	return id, nil
}

// gameQuery loads a game for one of its players; anyone else gets no row.
const gameQuery = `
	SELECT g.id::text, g.level, g.status, g.result, g.created_at,
	       w.id::text, w.handle, w.is_bot, k.id::text, k.handle, k.is_bot,
	       coalesce(bw.engine, bb.engine, '')
	FROM games g
	JOIN users w ON w.id = g.white_id
	JOIN users k ON k.id = g.black_id
	LEFT JOIN bots bw ON bw.user_id = g.white_id
	LEFT JOIN bots bb ON bb.user_id = g.black_id
	WHERE g.id = $1 AND (g.white_id = $2 OR g.black_id = $2)`

// Game returns the game if userID plays in it. A game that does not exist and
// one that belongs to others are the same ErrNotFound, so an id reveals nothing.
func (s *Store) Game(ctx context.Context, gameID, userID string) (Game, error) {
	return loadGame(ctx, s.pool, gameID, userID, "")
}

// queryer is what loadGame needs: the pool or a transaction.
type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func loadGame(ctx context.Context, q queryer, gameID, userID, lock string) (Game, error) {
	if !uuidPattern.MatchString(gameID) {
		return Game{}, ErrNotFound
	}
	var g Game
	err := q.QueryRow(ctx, gameQuery+lock, gameID, userID).Scan(
		&g.ID, &g.Level, &g.Status, &g.Result, &g.CreatedAt,
		&g.White.ID, &g.White.Handle, &g.White.IsBot, &g.Black.ID, &g.Black.Handle, &g.Black.IsBot,
		&g.Engine)
	if errors.Is(err, pgx.ErrNoRows) {
		return Game{}, ErrNotFound
	}
	if err != nil {
		return Game{}, fmt.Errorf("loading game: %w", err)
	}
	rows, err := q.Query(ctx,
		"SELECT ply, uci, san, played_by, latency_ms FROM moves WHERE game_id = $1 ORDER BY ply", gameID)
	if err != nil {
		return Game{}, fmt.Errorf("loading moves: %w", err)
	}
	g.Moves, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Move, error) {
		var m Move
		err := r.Scan(&m.Ply, &m.UCI, &m.SAN, &m.PlayedBy, &m.LatencyMS)
		return m, err
	})
	if err != nil {
		return Game{}, fmt.Errorf("loading moves: %w", err)
	}
	return g, nil
}

// UpdateGame runs decide on the game, locked for the length of one short
// transaction, and writes the Change it returns. decide must not do slow
// work (such as asking an engine): the row stays locked while it runs. An
// error from decide is returned unchanged and nothing is written.
func (s *Store) UpdateGame(ctx context.Context, gameID, userID string, decide func(Game) (Change, error)) (Game, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Game{}, fmt.Errorf("updating game: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op after Commit

	// FOR UPDATE OF g: concurrent actions on one game take turns, so two
	// clicks can never both pass the ply check.
	g, err := loadGame(ctx, tx, gameID, userID, " FOR UPDATE OF g")
	if err != nil {
		return Game{}, err
	}
	change, err := decide(g)
	if err != nil {
		return Game{}, err
	}
	if change.Move != nil {
		m := *change.Move
		if _, err := tx.Exec(ctx,
			"INSERT INTO moves (game_id, ply, uci, san, played_by, latency_ms) VALUES ($1, $2, $3, $4, $5, $6)",
			gameID, m.Ply, m.UCI, m.SAN, m.PlayedBy, m.LatencyMS); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
				return Game{}, ErrPlyTaken // the primary key refused a second write of this ply
			}
			return Game{}, fmt.Errorf("inserting move: %w", err)
		}
		g.Moves = append(g.Moves, m)
	}
	if _, err := tx.Exec(ctx,
		"UPDATE games SET status = $2, result = $3, updated_at = now() WHERE id = $1",
		gameID, change.Status, change.Result); err != nil {
		return Game{}, fmt.Errorf("updating game: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Game{}, fmt.Errorf("updating game: %w", err)
	}
	g.Status, g.Result = change.Status, change.Result
	return g, nil
}
