package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
	"github.com/hackerank/dopamine-chess/server/internal/workgate"
)

const (
	// DefaultMaxSearches caps simultaneous searches across all engines.
	DefaultMaxSearches = 2
	// DefaultIdleTimeout stops a process nobody has used for this long.
	DefaultIdleTimeout = 10 * time.Minute
	// DefaultStopGrace is how long a search may run on after "stop".
	DefaultStopGrace = time.Second
	// checkTimeout bounds one engine's startup check.
	checkTimeout = 30 * time.Second
)

// Config configures a Manager.
type Config struct {
	Engines     []Engine
	Setups      []Setup
	MaxSearches int           // simultaneous searches across all engines; 0 means DefaultMaxSearches
	IdleTimeout time.Duration // stop a process unused this long; 0 means DefaultIdleTimeout
	StopGrace   time.Duration // after "stop", wait this long for bestmove, then kill; 0 means DefaultStopGrace
	Logger      *slog.Logger
}

// slot holds the one process of one setup. lock is a channel rather than a
// sync.Mutex so that waiting for it can end with the request's context.
type slot struct {
	setup    Setup
	lock     chan struct{}
	proc     *Process
	lastUsed time.Time
}

// Manager owns the engine processes: at most one per setup, started on first
// use, one search at a time each, all searches together capped by a gate, and
// stopped after a while unused. It implements bots.Chooser.
type Manager struct {
	engines map[string]Engine
	order   []string // engine ids in catalog order
	slots   map[string]*slot
	gate    *workgate.Gate
	idle    time.Duration
	grace   time.Duration
	logger  *slog.Logger

	mu     sync.Mutex
	failed map[string]error // engines that failed their check

	active atomic.Int32
	peak   atomic.Int32
}

// NewManager builds a Manager; it starts no process until one is needed.
func NewManager(cfg Config) *Manager {
	m := &Manager{
		engines: map[string]Engine{},
		slots:   map[string]*slot{},
		gate:    workgate.New(orDefault(cfg.MaxSearches, DefaultMaxSearches)),
		idle:    orDefault(cfg.IdleTimeout, DefaultIdleTimeout),
		grace:   orDefault(cfg.StopGrace, DefaultStopGrace),
		logger:  cfg.Logger,
		failed:  map[string]error{},
	}
	for _, s := range cfg.Setups {
		m.slots[s.Key] = &slot{setup: s, lock: make(chan struct{}, 1)}
	}
	for _, e := range cfg.Engines {
		m.engines[e.ID] = e
		m.order = append(m.order, e.ID)
	}
	return m
}

func orDefault[T int | time.Duration](v, def T) T {
	if v <= 0 {
		return def
	}
	return v
}

// Engines lists the catalog in order.
func (m *Manager) Engines() []Engine {
	out := make([]Engine, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.engines[id])
	}
	return out
}

// Available reports whether the engine exists and has not failed its check.
func (m *Manager) Available(engineID string) bool {
	if _, ok := m.engines[engineID]; !ok {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.failed[engineID] == nil
}

// Check gives every engine a quick startup check: its files exist, it
// completes the handshake and answers one shallow search. Engines that fail
// are marked unavailable and logged; the map holds their errors.
func (m *Manager) Check(ctx context.Context) map[string]error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	errs := map[string]error{}
	for _, id := range m.order {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			name, err := m.check(ctx, m.engines[id])
			m.mu.Lock()
			if err != nil {
				m.failed[id] = err
			} else {
				delete(m.failed, id)
			}
			m.mu.Unlock()
			if err != nil {
				mu.Lock()
				errs[id] = err
				mu.Unlock()
				m.logger.Error("engine unavailable", "engine", id, "err", err)
				return
			}
			m.logger.Info("engine ready", "engine", id, "name", name, "check_ms", time.Since(started).Milliseconds())
		}()
	}
	wg.Wait()
	return errs
}

func (m *Manager) check(ctx context.Context, e Engine) (string, error) {
	if len(e.Levels) == 0 {
		return "", errors.New("no levels")
	}
	// Every setup the engine uses must exist; the first one is also started
	// and searches once with the easiest level, a limit it is known to obey.
	for _, l := range e.Levels {
		s, ok := m.slots[l.Setup]
		if !ok {
			return "", fmt.Errorf("level %s: no setup %q", l.ID, l.Setup)
		}
		for _, path := range append([]string{s.setup.Path}, setupFiles(s.setup)...) {
			if _, err := os.Stat(path); err != nil {
				return "", fmt.Errorf("level %s: %w", l.ID, err)
			}
		}
	}
	cctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	p, err := Start(cctx, m.slots[e.Levels[0].Setup].setup, m.logger)
	if err != nil {
		return "", err
	}
	defer p.Close()
	move, err := p.Search(cctx, SearchRequest{
		Game: "startup-check", Limit: e.Levels[0].Limit, Options: e.Levels[0].Options,
		Deadline: 10 * time.Second, Grace: m.grace,
	})
	if err != nil {
		return "", fmt.Errorf("shallow search: %w", err)
	}
	if move == "" {
		return "", ErrNoMove
	}
	return p.Name(), nil
}

// setupFiles are the files a setup's options name, such as a weights file.
func setupFiles(s Setup) []string {
	var files []string
	for _, o := range s.Options {
		if o.Name == "WeightsFile" {
			files = append(files, o.Value)
		}
	}
	return files
}

// Choose implements bots.Chooser: it asks the level's engine for a move. The
// answer is the engine's and may be wrong; the bots.Player checks it.
func (m *Manager) Choose(ctx context.Context, req bots.Request, _ []string) (string, error) {
	e, ok := m.engines[req.Engine]
	if !ok {
		return "", ErrUnknownLevel
	}
	level, ok := e.Level(req.Level)
	if !ok {
		return "", ErrUnknownLevel
	}
	if !m.Available(e.ID) {
		return "", ErrUnavailable
	}
	s, ok := m.slots[level.Setup]
	if !ok {
		return "", ErrUnknownLevel
	}

	// One search at a time per process...
	select {
	case s.lock <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-s.lock }()

	// ...and at most MaxSearches across all engines.
	var move string
	var err error
	gateErr := m.gate.Do(ctx, func() {
		now := m.active.Add(1)
		for {
			old := m.peak.Load()
			if now <= old || m.peak.CompareAndSwap(old, now) {
				break
			}
		}
		defer m.active.Add(-1)
		started := time.Now()
		move, err = m.search(ctx, s, req, level)
		outcome := "ok"
		if err != nil {
			outcome = err.Error()
		}
		// One line per search: searches_running shows the cap holding.
		m.logger.Info("engine search", "game", req.GameID, "ply", req.Ply, "engine", e.ID,
			"engine_level", level.ID, "searches_running", now, "ms", time.Since(started).Milliseconds(),
			"outcome", outcome)
	})
	if gateErr != nil {
		return "", gateErr
	}
	return move, err
}

// search runs one search on the slot's process, starting one if needed and
// dropping it when it died.
func (m *Manager) search(ctx context.Context, s *slot, req bots.Request, level Level) (string, error) {
	if s.proc != nil && s.proc.Exited() {
		// Killed or crashed while idle: replace it now rather than fail this
		// search, so a dead idle engine costs no fallback move.
		m.logger.Warn("engine found dead; restarting", "setup", s.setup.Key)
		s.proc.Close()
		s.proc = nil
	}
	if s.proc == nil {
		p, err := Start(ctx, s.setup, m.logger)
		if err != nil {
			return "", err
		}
		s.proc = p
	}
	s.lastUsed = time.Now()
	move, err := s.proc.Search(ctx, SearchRequest{
		Game: req.GameID, Moves: req.Moves, Options: level.Options,
		Limit: level.Limit, Deadline: level.Deadline, Grace: m.grace,
	})
	if s.proc.dead {
		// Killed after a deadline, or crashed: the next search starts a fresh one.
		s.proc.Close()
		s.proc = nil
	}
	return move, err
}

// StopIdle stops processes unused since before now minus the idle timeout and
// returns how many it stopped. A process in the middle of a search is skipped.
func (m *Manager) StopIdle(now time.Time) int {
	stopped := 0
	for _, s := range m.slots {
		select {
		case s.lock <- struct{}{}:
		default:
			continue // busy
		}
		if s.proc != nil && now.Sub(s.lastUsed) >= m.idle {
			m.logger.Info("engine stopped: idle", "setup", s.setup.Key, "idle", now.Sub(s.lastUsed).Round(time.Second).String())
			s.proc.Close()
			s.proc = nil
			stopped++
		}
		<-s.lock
	}
	return stopped
}

// RunIdleStopper calls StopIdle every minute until ctx ends.
func (m *Manager) RunIdleStopper(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			m.StopIdle(now)
		}
	}
}

// ProcessPID is the process id running a setup, or 0 when none is running.
func (m *Manager) ProcessPID(setupKey string) int {
	s, ok := m.slots[setupKey]
	if !ok {
		return 0
	}
	s.lock <- struct{}{}
	defer func() { <-s.lock }()
	if s.proc == nil {
		return 0
	}
	return s.proc.cmd.Process.Pid
}

// PeakSearches is the most searches that ever ran at once.
func (m *Manager) PeakSearches() int { return int(m.peak.Load()) }

// Close stops every process, waiting for running searches to finish.
func (m *Manager) Close() {
	for _, s := range m.slots {
		s.lock <- struct{}{}
		if s.proc != nil {
			s.proc.Close()
			s.proc = nil
		}
		<-s.lock
	}
}
