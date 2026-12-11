package engine_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/engine/enginetest"
	"github.com/hackerank/dopamine-chess/server/internal/rules"
)

func TestMain(m *testing.M) {
	enginetest.RunIfFake() // in a child process started by a test, become the fake engine
	os.Exit(m.Run())
}

// syncBuffer is a log destination that the process's stderr goroutine and the
// test may use at the same time.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newLogger() (*slog.Logger, *syncBuffer) {
	buf := &syncBuffer{}
	return slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})), buf
}

// received lists the lines the fake engine logged as received, in order.
func received(logs string) []string {
	var lines []string
	for _, l := range strings.Split(logs, "\n") {
		if i := strings.Index(l, `"line":"recv `); i >= 0 {
			rest := l[i+len(`"line":"recv `):]
			lines = append(lines, rest[:strings.Index(rest, `"`)])
		}
	}
	return lines
}

// waitFor polls cond for up to a second: stderr lines arrive asynchronously.
func waitFor(t *testing.T, cond func() bool) bool {
	t.Helper()
	for range 100 {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func search(moves ...string) engine.SearchRequest {
	return engine.SearchRequest{
		Game: "g1", Moves: moves, Limit: engine.Limit{Depth: 1},
		Deadline: 300 * time.Millisecond, Grace: 100 * time.Millisecond,
	}
}

func TestProcessHandshakeAndSearch(t *testing.T) {
	logger, logs := newLogger()
	p, err := engine.Start(context.Background(), enginetest.Setup("fake", enginetest.First), logger)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer p.Close()
	if p.Name() != "Fake UCI Engine" {
		t.Errorf("Name = %q", p.Name())
	}

	move, err := p.Search(context.Background(), search("e2e4"))
	if err != nil || move != "a7a5" {
		t.Fatalf("Search = %q, %v; want the first legal reply a7a5", move, err)
	}

	// Same game, one more move, and a level option: no second ucinewgame.
	r := search("e2e4", "a7a5", "d2d4")
	r.Options = []engine.Option{{Name: "UCI_Elo", Value: "1500"}}
	if _, err := p.Search(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	// A different game starts with ucinewgame; the unchanged option is not sent again.
	r.Game, r.Moves = "g2", nil
	if _, err := p.Search(context.Background(), r); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"uci",
		"setoption name Threads value 1",
		"setoption name Hash value 16",
		"isready",
		"ucinewgame", "isready",
		"position startpos moves e2e4", "go depth 1",
		"setoption name UCI_Elo value 1500", "isready",
		"position startpos moves e2e4 a7a5 d2d4", "go depth 1",
		"ucinewgame", "isready",
		"position startpos", "go depth 1",
	}
	if !waitFor(t, func() bool { return len(received(logs.String())) >= len(want) }) {
		t.Fatalf("engine received %q,\nwant %q", received(logs.String()), want)
	}
	if got := received(logs.String()); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("engine received\n%q\nwant\n%q", got, want)
	}
}

func TestProcessRefusesNonUCIHistory(t *testing.T) {
	logger, logs := newLogger()
	p, err := engine.Start(context.Background(), enginetest.Setup("fake", enginetest.First), logger)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.Search(context.Background(), search("e2e4", "e7e5\nquit")); !errors.Is(err, engine.ErrBadMove) {
		t.Errorf("err = %v, want ErrBadMove", err)
	}
	time.Sleep(50 * time.Millisecond)
	for _, l := range received(logs.String()) {
		if strings.HasPrefix(l, "position") || l == "quit" {
			t.Errorf("the engine received %q", l)
		}
	}
}

func TestProcessHandshakeTimeout(t *testing.T) {
	logger, _ := newLogger()
	s := enginetest.Setup("fake", enginetest.NoUCIOK)
	s.StartTimeout = 200 * time.Millisecond
	start := time.Now()
	if _, err := engine.Start(context.Background(), s, logger); err == nil {
		t.Fatal("Start succeeded without uciok")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Start took %v, want about the 200ms timeout", d)
	}
}

func TestProcessStderrIsLogged(t *testing.T) {
	logger, logs := newLogger()
	p, err := engine.Start(context.Background(), enginetest.Setup("fake-stderr", enginetest.First), logger)
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
	ok := waitFor(t, func() bool {
		s := logs.String()
		return strings.Contains(s, `"msg":"engine stderr"`) && strings.Contains(s, `"setup":"fake-stderr"`)
	})
	if !ok {
		t.Errorf("no 'engine stderr' line naming the setup in:\n%s", logs)
	}
}

// ---- The manager: one process per setup, the search cap, restarts ----

// catalog builds engines named after fake modes, one level each, on setups
// running those modes.
func catalog(modes ...string) ([]engine.Engine, []engine.Setup) {
	var engines []engine.Engine
	var setups []engine.Setup
	for _, mode := range modes {
		id := strings.NewReplacer(":", "-", ".", "-").Replace(mode)
		setups = append(setups, enginetest.Setup(id, mode))
		engines = append(engines, engine.Engine{
			ID: id, Name: id,
			Levels: []engine.Level{{
				ID: "1", Label: "One", Setup: id,
				Limit: engine.Limit{Depth: 1}, Deadline: 300 * time.Millisecond,
			}},
		})
	}
	return engines, setups
}

func newManager(t *testing.T, maxSearches int, modes ...string) (*engine.Manager, *syncBuffer) {
	t.Helper()
	logger, logs := newLogger()
	engines, setups := catalog(modes...)
	m := engine.NewManager(engine.Config{
		Engines: engines, Setups: setups, MaxSearches: maxSearches,
		IdleTimeout: time.Minute, StopGrace: 100 * time.Millisecond, Logger: logger,
	})
	t.Cleanup(m.Close)
	return m, logs
}

func choose(m *engine.Manager, engineID string, moves ...string) (string, error) {
	pos, err := rules.Replay(moves)
	if err != nil {
		return "", err
	}
	return m.Choose(context.Background(), bots.Request{GameID: "g1", Engine: engineID, Level: "1", Moves: moves}, pos.LegalMoves)
}

func TestManagerAnswers(t *testing.T) {
	m, _ := newManager(t, 2, enginetest.First, enginetest.Illegal, enginetest.Garbage,
		enginetest.GarbageOnly, enginetest.StopAnswers, enginetest.Silent, enginetest.Crash)
	// No startup check here: these fakes stand for engines that break mid-game.
	tests := []struct {
		engine   string
		wantMove string
		wantErr  error
	}{
		{"first", "a2a3", nil},
		// The manager passes the engine's answer on; the Player rejects it.
		{"illegal", "e1e8", nil},
		{"garbage", "a2a3", nil}, // junk lines are skipped until a real bestmove
		{"garbage-only", "", engine.ErrTimeout},
		{"stop-answers", "a2a3", nil}, // "stop" at the deadline makes it answer
		{"silent", "", engine.ErrTimeout},
		{"crash", "", engine.ErrExited},
	}
	for _, tt := range tests {
		t.Run(tt.engine, func(t *testing.T) {
			start := time.Now()
			move, err := choose(m, tt.engine)
			if move != tt.wantMove || !errors.Is(err, tt.wantErr) {
				t.Errorf("Choose = %q, %v; want %q, %v", move, err, tt.wantMove, tt.wantErr)
			}
			if d := time.Since(start); d > 2*time.Second {
				t.Errorf("took %v: the deadline (300ms) plus grace (100ms) should bound it", d)
			}
		})
	}
}

func TestManagerRestartsAKilledOrCrashedProcess(t *testing.T) {
	for _, mode := range []string{enginetest.Silent, enginetest.Crash} {
		t.Run(mode, func(t *testing.T) {
			m, logs := newManager(t, 2, mode)
			for i := range 2 {
				if _, err := choose(m, mode); err == nil {
					t.Fatalf("search %d: want an error", i)
				}
			}
			// Each failed search ended its process, so each search started a new one.
			if n := strings.Count(logs.String(), `"msg":"engine started"`); n != 2 {
				t.Errorf("%d processes started, want 2 (one per search)", n)
			}
		})
	}
}

func TestManagerReusesOneProcessPerSetup(t *testing.T) {
	m, logs := newManager(t, 2, enginetest.First)
	for range 3 {
		if _, err := choose(m, "first"); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(logs.String(), `"msg":"engine started"`); n != 1 {
		t.Errorf("%d processes started, want 1", n)
	}
	// Idle long enough: the process stops, and the next search starts a new one.
	if n := m.StopIdle(time.Now().Add(2 * time.Minute)); n != 1 {
		t.Errorf("StopIdle stopped %d, want 1", n)
	}
	if _, err := choose(m, "first"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(logs.String(), `"msg":"engine started"`); n != 2 {
		t.Errorf("%d processes started, want 2 after the idle stop", n)
	}
}

func TestSearchCapHoldsUnderConcurrentRequests(t *testing.T) {
	// Six setups that each take 150ms, twelve requests at once, a cap of 2.
	modes := []string{"slow:150ms", "slow:151ms", "slow:152ms", "slow:153ms", "slow:154ms", "slow:155ms"}
	m, logs := newManager(t, 2, modes...)
	if errs := m.Check(context.Background()); len(errs) != 0 {
		t.Fatalf("Check: %v", errs)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := strings.NewReplacer(":", "-", ".", "-").Replace(modes[i%len(modes)])
			pos, _ := rules.Replay(nil)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := m.Choose(ctx, bots.Request{GameID: "g", Engine: id, Level: "1"}, pos.LegalMoves); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("a search failed: %v", err)
	}
	if p := m.PeakSearches(); p != 2 {
		t.Errorf("peak simultaneous searches = %d, want exactly the cap of 2", p)
	}
	// Every search logs how many were running, so the cap can be watched live.
	lines := strings.Count(logs.String(), `"msg":"engine search"`)
	if lines != 12 {
		t.Errorf("%d 'engine search' log lines, want 12", lines)
	}
	for _, n := range []string{"0", "3", "4"} {
		if strings.Contains(logs.String(), `"searches_running":`+n+`,`) {
			t.Errorf("a search logged searches_running %s; want 1 or 2", n)
		}
	}
}

func TestCheckMarksAFailingEngineUnavailable(t *testing.T) {
	m, logs := newManager(t, 2, enginetest.First, enginetest.NoUCIOK)
	// The handshake timeout is the setup's; keep it short for the test.
	errs := m.Check(context.Background())
	if errs["first"] != nil || errs["no-uciok"] == nil {
		t.Fatalf("Check = %v; want only no-uciok to fail", errs)
	}
	if !m.Available("first") || m.Available("no-uciok") {
		t.Errorf("Available: first=%v no-uciok=%v; want true, false", m.Available("first"), m.Available("no-uciok"))
	}
	if _, err := choose(m, "no-uciok"); !errors.Is(err, engine.ErrUnavailable) {
		t.Errorf("Choose on an unavailable engine: %v, want ErrUnavailable", err)
	}
	if !strings.Contains(logs.String(), `"msg":"engine unavailable"`) {
		t.Error("a failed check should be logged as 'engine unavailable'")
	}
}

func TestUnknownEngineOrLevel(t *testing.T) {
	m, _ := newManager(t, 2, enginetest.First)
	pos, _ := rules.Replay(nil)
	for _, req := range []bots.Request{{Engine: "nope", Level: "1"}, {Engine: "first", Level: "99"}} {
		if _, err := m.Choose(context.Background(), req, pos.LegalMoves); !errors.Is(err, engine.ErrUnknownLevel) {
			t.Errorf("%+v: err = %v, want ErrUnknownLevel", req, err)
		}
	}
}

// End to end: the Player falls back to a random legal move whenever the
// engine's answer is wrong or missing, and plays the engine's move otherwise.
func TestPlayerWithFakeEngines(t *testing.T) {
	m, _ := newManager(t, 2, enginetest.First, enginetest.Illegal, enginetest.Garbage, enginetest.Silent, enginetest.Crash)
	logger, _ := newLogger()
	player := bots.NewPlayer(m, logger)
	tests := []struct {
		engine string
		want   bots.PlayedBy
	}{
		{"first", bots.PlayedByBot},
		{"illegal", bots.PlayedByFallback},
		{"garbage", bots.PlayedByBot},
		{"silent", bots.PlayedByFallback},
		{"crash", bots.PlayedByFallback},
	}
	for _, tt := range tests {
		res, err := player.Move(context.Background(), bots.Request{GameID: "g", Engine: tt.engine, Level: "1", Moves: []string{"e2e4"}})
		if err != nil {
			t.Fatalf("%s: %v", tt.engine, err)
		}
		if res.PlayedBy != tt.want {
			t.Errorf("%s: PlayedBy = %q, want %q", tt.engine, res.PlayedBy, tt.want)
		}
		if _, err := rules.Replay([]string{"e2e4", res.Move}); err != nil {
			t.Errorf("%s: played an illegal move %q", tt.engine, res.Move)
		}
	}
}

func TestCheckSearchesWithTheEasiestLevel(t *testing.T) {
	// An engine that ignores "go nodes" (GNU Chess) must not make the startup
	// check wait for its deadline: the check uses the engine's own first level.
	m, _ := newManager(t, 2, enginetest.NoNodes)
	start := time.Now()
	if errs := m.Check(context.Background()); len(errs) != 0 {
		t.Fatalf("Check: %v", errs)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the check took %v; it should answer at once with the level's depth limit", d)
	}
}

func TestServerSecretsNeverReachAnEngine(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:secret@db/prod")
	logger, logs := newLogger()
	p, err := engine.Start(context.Background(), enginetest.Setup("fake", enginetest.First), logger)
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
	waitFor(t, func() bool { return strings.Contains(logs.String(), "recv uci") })
	if strings.Contains(logs.String(), "secret-in-environment") {
		t.Error("the engine saw DATABASE_URL: engines must get only the base environment")
	}
}

func TestAnEngineKilledWhileIdleIsReplacedBeforeTheNextSearch(t *testing.T) {
	m, logs := newManager(t, 2, enginetest.First)
	if _, err := choose(m, "first"); err != nil {
		t.Fatal(err)
	}
	pid := m.ProcessPID("first")
	if pid == 0 {
		t.Fatal("no running process after a search")
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(logs.String(), `"msg":"engine exited"`) })

	// The next search notices the dead process and starts a new one: a real
	// move, not an error that would cost the player a fallback.
	if move, err := choose(m, "first"); err != nil || move == "" {
		t.Fatalf("after the kill: %q, %v; want a move from a fresh process", move, err)
	}
	if got := m.ProcessPID("first"); got == 0 || got == pid {
		t.Errorf("pid after restart = %d (was %d); want a new process", got, pid)
	}
}
