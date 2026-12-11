package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEngineBotsAreSeeded(t *testing.T) {
	ctx := context.Background()
	pool := migrated(t)

	rows, err := pool.Query(ctx, `
		SELECT u.handle, b.engine, u.is_bot, u.email IS NULL, u.phone IS NULL, u.password_hash IS NULL, b.description <> ''
		FROM bots b JOIN users u ON u.id = b.user_id
		ORDER BY b.position`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	want := [][2]string{
		{"StockfishBot", "stockfish"}, {"MaiaBot", "maia"}, {"ArasanBot", "arasan"},
		{"GnuChessBot", "gnuchess"}, {"LeelaBot", "leela"},
	}
	i := 0
	for rows.Next() {
		var handle, eng string
		var isBot, noEmail, noPhone, noHash, hasDescription bool
		if err := rows.Scan(&handle, &eng, &isBot, &noEmail, &noPhone, &noHash, &hasDescription); err != nil {
			t.Fatal(err)
		}
		if i >= len(want) || handle != want[i][0] || eng != want[i][1] {
			t.Errorf("bot %d = %s/%s, want %v", i, handle, eng, want)
		}
		if !isBot || !noEmail || !noPhone || !noHash || !hasDescription {
			t.Errorf("%s: is_bot=%v, no email=%v, no phone=%v, no password=%v, description=%v; want all true",
				handle, isBot, noEmail, noPhone, noHash, hasDescription)
		}
		i++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if i != len(want) {
		t.Errorf("%d bots, want %d", i, len(want))
	}
}

// gameFixture inserts a person and returns their id and the Stockfish bot's.
func gameFixture(t *testing.T, ctx context.Context, pool *pgxpool.Pool) (human, bot string) {
	t.Helper()
	if err := pool.QueryRow(ctx,
		"INSERT INTO users (handle, email, password_hash) VALUES ('Tal', 't@example.com', $1) RETURNING id",
		someHash).Scan(&human); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT user_id FROM bots WHERE engine = 'stockfish'").Scan(&bot); err != nil {
		t.Fatal(err)
	}
	return human, bot
}

func TestGamesTableRules(t *testing.T) {
	ctx := context.Background()
	pool := migrated(t)
	human, bot := gameFixture(t, ctx, pool)

	insert := func(white, black, level, status string, result any) error {
		_, err := pool.Exec(ctx,
			"INSERT INTO games (white_id, black_id, level, status, result) VALUES ($1, $2, $3, $4, $5)",
			white, black, level, status, result)
		return err
	}
	tests := []struct {
		name     string
		white    string
		black    string
		level    string
		status   string
		result   any
		wantCode string
	}{
		{"a new game", human, bot, "1320", "playing", nil, ok},
		{"a finished game", bot, human, "1320", "checkmate", "1-0", ok},
		{"a draw", human, bot, "easy", "stalemate", "1/2-1/2", ok},
		{"a resignation", human, bot, "easy", "resigned", "0-1", ok},
		{"unknown status", human, bot, "1320", "abandoned", "0-1", checkViolated},
		{"unknown result", human, bot, "1320", "checkmate", "2-0", checkViolated},
		{"playing with a result", human, bot, "1320", "playing", "1-0", checkViolated},
		{"finished without a result", human, bot, "1320", "checkmate", nil, checkViolated},
		{"a draw status with a win", human, bot, "1320", "stalemate", "1-0", checkViolated},
		{"playing yourself", human, human, "1320", "playing", nil, checkViolated},
		{"an empty level", human, bot, "", "playing", nil, checkViolated},
		{"a missing player", human, "00000000-0000-0000-0000-000000000000", "1320", "playing", nil, foreignKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codeOf(insert(tt.white, tt.black, tt.level, tt.status, tt.result)); got != tt.wantCode {
				t.Errorf("code = %q, want %q", got, tt.wantCode)
			}
		})
	}
}

func TestMovesTableRules(t *testing.T) {
	ctx := context.Background()
	pool := migrated(t)
	human, bot := gameFixture(t, ctx, pool)
	var game string
	if err := pool.QueryRow(ctx,
		"INSERT INTO games (white_id, black_id, level) VALUES ($1, $2, '1320') RETURNING id", human, bot).Scan(&game); err != nil {
		t.Fatal(err)
	}
	insert := func(ply int, uci, san, playedBy string) error {
		_, err := pool.Exec(ctx,
			"INSERT INTO moves (game_id, ply, uci, san, played_by, latency_ms) VALUES ($1, $2, $3, $4, $5, 12)",
			game, ply, uci, san, playedBy)
		return err
	}
	if err := insert(0, "e2e4", "e4", "human"); err != nil {
		t.Fatalf("a valid move: %v", err)
	}
	tests := []struct {
		name     string
		ply      int
		uci      string
		playedBy string
		wantCode string
	}{
		{"the same ply twice", 0, "d2d4", "human", uniqueViolated},
		{"a bot move", 1, "e7e5", "bot", ok},
		{"a fallback move", 2, "g1f3", "fallback", ok},
		{"a promotion", 3, "a7a8q", "bot", ok},
		{"unknown played_by", 4, "b1c3", "llm", checkViolated},
		{"not UCI", 4, "Nc3", "human", checkViolated},
		{"a newline in the move", 4, "b1c3\nquit", "human", checkViolated},
		{"a negative ply", -1, "b1c3", "human", checkViolated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codeOf(insert(tt.ply, tt.uci, "x", tt.playedBy)); got != tt.wantCode {
				t.Errorf("code = %q, want %q", got, tt.wantCode)
			}
		})
	}

	// Deleting a game deletes its moves.
	if _, err := pool.Exec(ctx, "DELETE FROM games WHERE id = $1", game); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM moves").Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d moves left after deleting their game", left)
	}
}

func TestBotsTableRules(t *testing.T) {
	ctx := context.Background()
	pool := migrated(t)
	human, _ := gameFixture(t, ctx, pool)
	// Only a bot account can be a bot, and each engine has one bot.
	var botID string
	if err := pool.QueryRow(ctx, "INSERT INTO users (handle, is_bot) VALUES ('SpareBot', true) RETURNING id").Scan(&botID); err != nil {
		t.Fatal(err)
	}
	insert := func(user, eng string) error {
		_, err := pool.Exec(ctx, "INSERT INTO bots (user_id, engine, description, position) VALUES ($1, $2, 'd', 9)", user, eng)
		return err
	}
	if got := codeOf(insert(botID, "stockfish")); got != uniqueViolated {
		t.Errorf("a second Stockfish bot: code %q, want %q", got, uniqueViolated)
	}
	if got := codeOf(insert(human, "spare")); got != checkViolated && got != foreignKey {
		t.Errorf("a person as a bot: code %q, want a violation", got)
	}
}
