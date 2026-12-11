package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/engine/enginetest"
)

// fakeEngines builds a catalog matching the five seeded bots, every engine a
// fake UCI process. modes overrides an engine's fake behaviour (default
// "first": the first legal move).
func fakeEngines(t *testing.T, modes map[string]string) (*engine.Manager, []engine.Engine) {
	t.Helper()
	var engines []engine.Engine
	var setups []engine.Setup
	levelIDs := map[string][]string{
		"stockfish": {"1320", "1600"}, "maia": {"1100", "1500"}, "arasan": {"1500", "1800"},
		"gnuchess": {"easy", "hard"}, "leela": {"easy", "hard"},
	}
	for _, id := range []string{"stockfish", "maia", "arasan", "gnuchess", "leela"} {
		mode := modes[id]
		if mode == "" {
			mode = enginetest.First
		}
		setups = append(setups, enginetest.Setup(id, mode))
		e := engine.Engine{ID: id, Name: strings.ToUpper(id[:1]) + id[1:], Description: "fake", Version: "test"}
		for _, l := range levelIDs[id] {
			label := "Elo " + l
			if l == "easy" || l == "hard" {
				label = strings.ToUpper(l[:1]) + l[1:]
			}
			e.Levels = append(e.Levels, engine.Level{
				ID: l, Label: label, Setup: id, Limit: engine.Limit{Depth: 1}, Deadline: time.Second,
			})
		}
		engines = append(engines, e)
	}
	m := engine.NewManager(engine.Config{
		Engines: engines, Setups: setups, MaxSearches: 2,
		StopGrace: 200 * time.Millisecond, Logger: slog.New(slog.DiscardHandler),
	})
	t.Cleanup(m.Close)
	return m, engines
}

// withEngines wires the fake engines (enabled) into a test server.
func withEngines(m *engine.Manager, engines []engine.Engine) serverOption {
	return func(d *Deps) {
		d.Engines = engines
		d.EngineOnline = m.Available
		d.EnginesEnabled = true
		d.Player = bots.NewPlayer(m, slog.New(slog.DiscardHandler))
	}
}

func newGameServer(t *testing.T, modes map[string]string, opts ...serverOption) *authServer {
	t.Helper()
	m, engines := fakeEngines(t, modes)
	return newAuthServer(t, append([]serverOption{withEngines(m, engines)}, opts...)...)
}

var playerCount int
var playerCountMu sync.Mutex

// player signs up a fresh account and returns its browser.
func (s *authServer) player(t *testing.T) *browser {
	t.Helper()
	playerCountMu.Lock()
	playerCount++
	n := playerCount
	playerCountMu.Unlock()
	b := s.browser(t, fmt.Sprintf("10.9.%d.%d", n/250, n%250+1))
	expect(t, b.signup(fmt.Sprintf("player%d-%d@example.com", n, time.Now().UnixNano()), "+91", goodPassword), 201)
	return b
}

// botID looks up the seeded bot account for an engine.
func (s *authServer) botID(t *testing.T, engineID string) string {
	t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), "SELECT user_id::text FROM bots WHERE engine = $1", engineID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (b *browser) newGame(botID, level, color string) reply {
	return b.do("POST", "/api/games", map[string]string{"botId": botID, "level": level, "color": color})
}

func (b *browser) move(id string, ply int, move string) reply {
	return b.do("POST", "/api/games/"+id+"/moves", map[string]any{"ply": ply, "move": move})
}

func (b *browser) botTurn(id string, ply int) reply {
	return b.do("POST", "/api/games/"+id+"/bot-turn", map[string]any{"ply": ply})
}

func gameID(t *testing.T, r reply) string {
	t.Helper()
	id, _ := r.body["id"].(string)
	if id == "" {
		t.Fatalf("no game id in %s", r.raw)
	}
	return id
}

func strs(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

func moveCount(t *testing.T, s *authServer, id string) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), "SELECT count(*) FROM moves WHERE game_id = $1", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// ---- Listing bots ----

func TestListBots(t *testing.T) {
	s := newGameServer(t, nil)
	b := s.player(t)
	r := b.do("GET", "/api/bots", nil)
	expect(t, r, 200)
	list, _ := r.body["bots"].([]any)
	if len(list) != 5 {
		t.Fatalf("%d bots, want 5: %s", len(list), r.raw)
	}
	first, _ := list[0].(map[string]any)
	if first["handle"] != "StockfishBot" || first["engine"] != "stockfish" || first["online"] != true {
		t.Errorf("first bot = %v", first)
	}
	levels, _ := first["levels"].([]any)
	if len(levels) != 2 || levels[0].(map[string]any)["label"] != "Elo 1320" {
		t.Errorf("levels = %v", levels)
	}
	if r.body["enginesEnabled"] != true {
		t.Errorf("enginesEnabled = %v", r.body["enginesEnabled"])
	}
	// Every game route needs a session.
	anon := s.browser(t, "10.8.0.1")
	expect(t, anon.do("GET", "/api/bots", nil), 401)
	expect(t, anon.newGame(s.botID(t, "stockfish"), "1320", "white"), 401)
}

// ---- A whole game ----

func TestShortGameEndsInCheckmateAndIsSaved(t *testing.T) {
	// The engine (white) plays 1.f3 and 2.g4; the person mates with 2...Qh4#.
	s := newGameServer(t, map[string]string{"stockfish": "script:f2f3,g2g4"})
	b := s.player(t)
	r := b.newGame(s.botID(t, "stockfish"), "1320", "black")
	expect(t, r, 201)
	id := gameID(t, r)
	if r.body["you"] != "black" || r.body["turn"] != "white" || len(strs(r.body["legalMoves"])) != 0 {
		t.Errorf("new game: you=%v turn=%v legalMoves=%v; want black, white's turn, no moves for us",
			r.body["you"], r.body["turn"], r.body["legalMoves"])
	}
	bot, _ := r.body["bot"].(map[string]any)
	if bot["engine"] != "stockfish" || bot["level"] != "1320" || bot["levelLabel"] != "Elo 1320" {
		t.Errorf("bot = %v", bot)
	}

	r = b.botTurn(id, 0)
	expect(t, r, 200)
	if got := strs(r.body["san"]); len(got) != 1 || got[0] != "f3" {
		t.Fatalf("after the engine's turn san = %v, want [f3]", got)
	}
	if len(strs(r.body["legalMoves"])) != 20 {
		t.Errorf("legal moves for us: %d, want 20", len(strs(r.body["legalMoves"])))
	}
	expect(t, b.move(id, 1, "e7e5"), 200)
	expect(t, b.botTurn(id, 2), 200)
	r = b.move(id, 3, "d8h4")
	expect(t, r, 200)
	if r.body["status"] != "checkmate" || r.body["result"] != "0-1" {
		t.Errorf("status=%v result=%v; want checkmate 0-1", r.body["status"], r.body["result"])
	}
	if got := strings.Join(strs(r.body["san"]), " "); got != "f3 e5 g4 Qh4#" {
		t.Errorf("san = %q", got)
	}

	// Saved: a fresh read and the database agree.
	r = b.do("GET", "/api/games/"+id, nil)
	expect(t, r, 200)
	if r.body["status"] != "checkmate" || r.body["result"] != "0-1" {
		t.Errorf("reloaded: status=%v result=%v", r.body["status"], r.body["result"])
	}
	var status, result string
	var playedBy []string
	if err := s.pool.QueryRow(context.Background(),
		"SELECT status, result FROM games WHERE id = $1", id).Scan(&status, &result); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.pool.Query(context.Background(), "SELECT played_by FROM moves WHERE game_id = $1 ORDER BY ply", id)
	for rows.Next() {
		var p string
		_ = rows.Scan(&p)
		playedBy = append(playedBy, p)
	}
	rows.Close()
	if status != "checkmate" || result != "0-1" || strings.Join(playedBy, ",") != "bot,human,bot,human" {
		t.Errorf("database: %s %s %v", status, result, playedBy)
	}
	// Nothing more can happen in a finished game.
	expectError(t, b.move(id, 4, "e2e4"), 409, msgGameOver)
	expectError(t, b.botTurn(id, 4), 409, msgGameOver)
	expectError(t, b.do("POST", "/api/games/"+id+"/resign", nil), 409, msgGameOver)
}

// ---- Turns and plies ----

func TestMoveRules(t *testing.T) {
	s := newGameServer(t, nil)
	b := s.player(t)
	id := gameID(t, b.newGame(s.botID(t, "maia"), "1100", "white"))

	expectError(t, b.move(id, 1, "e2e4"), 409, msgStalePly) // from the future
	r := b.move(id, 0, "e2e5")                              // illegal
	expect(t, r, 400)
	if r.body["error"] != "illegal move" || r.body["index"] != float64(0) || r.body["move"] != "e2e5" {
		t.Errorf("illegal move reply = %s", r.raw)
	}
	expect(t, b.move(id, 0, "e2e4"), 200)
	expectError(t, b.move(id, 0, "d2d4"), 409, msgStalePly)    // replaying a played ply
	expectError(t, b.move(id, 1, "e7e5"), 409, msgNotYourTurn) // the engine's turn
	expectError(t, b.botTurn(id, 2), 409, msgStalePly)         // not yet
	r = b.botTurn(id, 1)
	expect(t, r, 200)
	if len(strs(r.body["uci"])) != 2 || r.body["lastPlayedBy"] != "bot" {
		t.Errorf("after the engine: uci=%v lastPlayedBy=%v", r.body["uci"], r.body["lastPlayedBy"])
	}
	expectError(t, b.botTurn(id, 2), 409, msgNotEnginesTurn) // our turn now
	// Asking for a ply already played returns the game as it is.
	r = b.botTurn(id, 1)
	expect(t, r, 200)
	if len(strs(r.body["uci"])) != 2 {
		t.Errorf("replayed bot-turn changed the game: %v", r.body["uci"])
	}
	// Malformed bodies are 400, never 500.
	expect(t, b.do("POST", "/api/games/"+id+"/moves", map[string]any{"ply": "two", "move": "g1f3"}), 400)
	expect(t, b.do("POST", "/api/games/"+id+"/moves", map[string]any{"ply": 2, "move": "g1f3", "by": "bot"}), 400)
}

func TestTwoQuickMovesPlayOnce(t *testing.T) {
	s := newGameServer(t, nil)
	b := s.player(t)
	id := gameID(t, b.newGame(s.botID(t, "maia"), "1100", "white"))
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for _, m := range []string{"e2e4", "d2d4"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- b.move(id, 0, m).status
		}()
	}
	wg.Wait()
	close(statuses)
	got := map[int]int{}
	for st := range statuses {
		got[st]++
	}
	if got[200] != 1 || got[409] != 1 || moveCount(t, s, id) != 1 {
		t.Errorf("statuses %v, moves %d; want one 200, one 409, one move", got, moveCount(t, s, id))
	}
}

func TestTwoBotTurnsForOnePlyWriteOneMove(t *testing.T) {
	// A slow engine keeps both requests in flight at once.
	s := newGameServer(t, map[string]string{"stockfish": "slow:300ms"})
	b := s.player(t)
	id := gameID(t, b.newGame(s.botID(t, "stockfish"), "1320", "black"))
	var wg sync.WaitGroup
	replies := make(chan reply, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies <- b.botTurn(id, 0)
		}()
	}
	wg.Wait()
	close(replies)
	var moves []string
	for r := range replies {
		expect(t, r, 200)
		moves = append(moves, strings.Join(strs(r.body["uci"]), " "))
	}
	if n := moveCount(t, s, id); n != 1 {
		t.Errorf("%d moves written, want 1", n)
	}
	if len(moves) != 2 || moves[0] != moves[1] || moves[0] == "" {
		t.Errorf("both replies should show the same single move: %q", moves)
	}
}

// ---- Who may see a game ----

func TestAnotherPlayersGameIsNotFound(t *testing.T) {
	s := newGameServer(t, nil)
	owner, other := s.player(t), s.player(t)
	id := gameID(t, owner.newGame(s.botID(t, "maia"), "1100", "white"))

	for _, r := range []reply{
		other.do("GET", "/api/games/"+id, nil),
		other.move(id, 0, "e2e4"),
		other.botTurn(id, 0),
		other.do("POST", "/api/games/"+id+"/resign", nil),
		owner.do("GET", "/api/games/00000000-0000-0000-0000-000000000000", nil),
		owner.do("GET", "/api/games/not-a-uuid", nil),
		owner.do("GET", "/api/games/'%20OR%201=1--", nil),
	} {
		expectError(t, r, 404, msgGameNotFound)
	}
	if moveCount(t, s, id) != 0 {
		t.Error("another player changed the game")
	}
	expect(t, owner.do("GET", "/api/games/"+id, nil), 200)
}

// ---- Starting games ----

func TestNewGameValidation(t *testing.T) {
	s := newGameServer(t, nil)
	b := s.player(t)
	sf := s.botID(t, "stockfish")
	expectError(t, b.newGame(sf, "9999", "white"), 400, msgUnknownLevel)
	expectError(t, b.newGame(sf, "easy", "white"), 400, msgUnknownLevel) // another engine's level
	expectError(t, b.newGame("00000000-0000-0000-0000-000000000000", "1320", "white"), 400, msgUnknownBot)
	expectError(t, b.newGame("nope", "1320", "white"), 400, msgUnknownBot)
	me := b.me()
	expectError(t, b.newGame(me.body["id"].(string), "1320", "white"), 400, msgUnknownBot) // a person is not a bot
	expectError(t, b.newGame(sf, "1320", "purple"), 400, msgBadColor)

	seen := map[string]bool{}
	for range 12 {
		r := b.newGame(sf, "1600", "random")
		expect(t, r, 201)
		seen[r.body["you"].(string)] = true
	}
	if !seen["white"] || !seen["black"] {
		t.Errorf("twelve random colours gave only %v", seen)
	}
}

func TestDailyCap(t *testing.T) {
	s := newGameServer(t, nil, func(d *Deps) { d.GamesPerDay = 3 })
	b := s.player(t)
	sf := s.botID(t, "stockfish")
	// Five at once: the cap holds even when requests race.
	var wg sync.WaitGroup
	statuses := make(chan int, 5)
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- b.newGame(sf, "1320", "white").status
		}()
	}
	wg.Wait()
	close(statuses)
	got := map[int]int{}
	for st := range statuses {
		got[st]++
	}
	if got[201] != 3 || got[429] != 2 {
		t.Errorf("statuses %v, want three 201 and two 429", got)
	}
	r := b.newGame(sf, "1320", "white")
	expect(t, r, 429)
	if r.header.Get("Retry-After") == "" || !strings.Contains(r.body["error"].(string), "3 engine games") {
		t.Errorf("429 should say why and when: Retry-After=%q body=%s", r.header.Get("Retry-After"), r.raw)
	}
	// Another player has their own cap.
	expect(t, s.player(t).newGame(sf, "1320", "white"), 201)
}

func TestEnginesSwitchedOff(t *testing.T) {
	m, engines := fakeEngines(t, nil)
	s := newAuthServer(t, withEngines(m, engines), func(d *Deps) {
		d.EnginesEnabled = false
		// The kill switch: random legal moves, recorded as fallbacks.
		d.Player = bots.NewPlayer(nil, slog.New(slog.DiscardHandler))
	})
	b := s.player(t)
	expectError(t, b.newGame(s.botID(t, "stockfish"), "1320", "white"), 503, msgEnginesOff)
	r := b.do("GET", "/api/bots", nil)
	expect(t, r, 200)
	if r.body["enginesEnabled"] != false {
		t.Errorf("enginesEnabled = %v, want false", r.body["enginesEnabled"])
	}

	// A game that was already running keeps going with random legal moves.
	var userID string
	_ = s.pool.QueryRow(context.Background(), "SELECT id::text FROM users WHERE NOT is_bot LIMIT 1").Scan(&userID)
	var id string
	if err := s.pool.QueryRow(context.Background(),
		"INSERT INTO games (white_id, black_id, level) VALUES ($1, $2, '1320') RETURNING id::text",
		userID, s.botID(t, "stockfish")).Scan(&id); err != nil {
		t.Fatal(err)
	}
	expect(t, b.move(id, 0, "e2e4"), 200)
	r = b.botTurn(id, 1)
	expect(t, r, 200)
	if r.body["lastPlayedBy"] != "fallback" || len(strs(r.body["uci"])) != 2 {
		t.Errorf("with engines off the reply should be a fallback move: %s", r.raw)
	}
}

func TestOfflineEngine(t *testing.T) {
	// Maia's fake never finishes its handshake, so its startup check fails.
	m, engines := fakeEngines(t, map[string]string{"maia": enginetest.NoUCIOK})
	m.Check(context.Background())
	s := newAuthServer(t, withEngines(m, engines))
	b := s.player(t)
	expectError(t, b.newGame(s.botID(t, "maia"), "1100", "white"), 503, msgEngineOffline)
	expect(t, b.newGame(s.botID(t, "stockfish"), "1320", "white"), 201)

	r := b.do("GET", "/api/bots", nil)
	for _, x := range r.body["bots"].([]any) {
		bot := x.(map[string]any)
		if want := bot["engine"] != "maia"; bot["online"] != want {
			t.Errorf("%v online = %v, want %v", bot["engine"], bot["online"], want)
		}
	}
}

// ---- Resigning ----

func TestResign(t *testing.T) {
	s := newGameServer(t, nil)
	b := s.player(t)
	white := gameID(t, b.newGame(s.botID(t, "leela"), "easy", "white"))
	r := b.do("POST", "/api/games/"+white+"/resign", nil)
	expect(t, r, 200)
	if r.body["status"] != "resigned" || r.body["result"] != "0-1" || len(strs(r.body["legalMoves"])) != 0 {
		t.Errorf("white resigns: status=%v result=%v legal=%v", r.body["status"], r.body["result"], r.body["legalMoves"])
	}
	expectError(t, b.do("POST", "/api/games/"+white+"/resign", nil), 409, msgGameOver)
	expectError(t, b.move(white, 0, "e2e4"), 409, msgGameOver)

	black := gameID(t, b.newGame(s.botID(t, "leela"), "easy", "black"))
	r = b.do("POST", "/api/games/"+black+"/resign", nil)
	expect(t, r, 200)
	if r.body["result"] != "1-0" {
		t.Errorf("black resigns: result=%v, want 1-0", r.body["result"])
	}
}

func TestOneEngineSearchPerPlayerAtATime(t *testing.T) {
	// One player, two games, both on the engine's turn at once: only one
	// search runs, so a single account cannot take every search slot.
	s := newGameServer(t, map[string]string{"stockfish": "slow:400ms", "arasan": "slow:400ms"})
	b := s.player(t)
	g1 := gameID(t, b.newGame(s.botID(t, "stockfish"), "1320", "black"))
	g2 := gameID(t, b.newGame(s.botID(t, "arasan"), "1500", "black"))
	var wg sync.WaitGroup
	replies := make(chan reply, 2)
	for _, id := range []string{g1, g2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies <- b.botTurn(id, 0)
		}()
	}
	wg.Wait()
	close(replies)
	got := map[int]int{}
	for r := range replies {
		got[r.status]++
		if r.status == 429 {
			if r.body["error"] != msgOneSearch || r.header.Get("Retry-After") == "" {
				t.Errorf("429 reply = %s (Retry-After %q)", r.raw, r.header.Get("Retry-After"))
			}
		}
	}
	if got[200] != 1 || got[429] != 1 {
		t.Errorf("statuses %v, want one 200 and one 429", got)
	}
	// Once the first search is done, the other game's turn goes ahead.
	expect(t, b.botTurn(g1, 0), 200)
	expect(t, b.botTurn(g2, 0), 200)

	// Another player is not held up by this one.
	other := s.player(t)
	expect(t, other.botTurn(gameID(t, other.newGame(s.botID(t, "stockfish"), "1320", "black")), 0), 200)
}
