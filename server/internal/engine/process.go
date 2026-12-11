package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// baseEnv is the whole environment an engine gets: no secrets from the
// server's own environment (DATABASE_URL and friends) ever reach it.
// OpenBLAS and OpenMP are held to one thread, like the engines' own Threads.
var baseEnv = []string{
	"PATH=/usr/local/bin:/usr/bin:/bin",
	"OPENBLAS_NUM_THREADS=1",
	"OMP_NUM_THREADS=1",
}

const (
	// lineBuffer holds engine output between reads. The reader never blocks
	// on it, so the engine's stdout pipe never fills.
	lineBuffer = 1024
	// maxLine caps one line of engine output.
	maxLine = 64 << 10
	// maxStderrLog caps one logged stderr line.
	maxStderrLog = 300
	// quitWait is how long Close waits after "quit" before killing.
	quitWait = 500 * time.Millisecond
)

// Process is one running engine. Its methods are not safe for concurrent use:
// the Manager runs one search at a time per process.
type Process struct {
	setup  Setup
	logger *slog.Logger
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	lines  chan string   // stdout, closed at EOF
	exited chan struct{} // closed when the process has ended
	name   string

	game    string            // last game searched, for ucinewgame
	options map[string]string // option values currently set
	dead    bool              // killed or exited: never use again
	closeMu sync.Once
}

// Start runs the setup's program directly (no shell) and completes the UCI
// handshake: uci, uciok, the setup's options, isready, readyok.
func Start(ctx context.Context, s Setup, logger *slog.Logger) (*Process, error) {
	started := time.Now()
	cmd := exec.Command(s.Path, s.Args...)
	cmd.Dir = filepath.Dir(s.Path) // engines look for their network files beside them
	cmd.Env = append(append([]string{}, baseEnv...), s.Env...)
	setProcAttr(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("engine %s: stdin: %w", s.Key, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("engine %s: stdout: %w", s.Key, err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("engine %s: stderr: %w", s.Key, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("engine %s: starting: %w", s.Key, err)
	}

	p := &Process{
		setup: s, logger: logger, cmd: cmd, stdin: stdin,
		lines:   make(chan string, lineBuffer),
		exited:  make(chan struct{}),
		options: map[string]string{},
	}
	var readers sync.WaitGroup
	readers.Add(2)
	go func() { defer readers.Done(); p.readStdout(stdout) }()
	go func() { defer readers.Done(); p.readStderr(stderr) }()
	go func() {
		readers.Wait() // Wait must not run before the pipes are drained
		err := cmd.Wait()
		close(p.exited)
		logger.Info("engine exited", "setup", s.Key, "pid", cmd.Process.Pid, "status", exitStatus(err))
	}()

	timeout := s.StartTimeout
	if timeout == 0 {
		timeout = DefaultStartTimeout
	}
	hctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := p.handshake(hctx); err != nil {
		p.kill()
		return nil, fmt.Errorf("engine %s: handshake: %w", s.Key, err)
	}
	logger.Info("engine started", "setup", s.Key, "pid", cmd.Process.Pid, "name", p.name,
		"startup_ms", time.Since(started).Milliseconds())
	return p, nil
}

func (p *Process) handshake(ctx context.Context) error {
	if err := p.send("uci"); err != nil {
		return err
	}
	if _, err := p.waitLine(ctx, func(l string) bool {
		if name, ok := strings.CutPrefix(l, "id name "); ok {
			p.name = strings.TrimSpace(name)
		}
		return l == "uciok"
	}); err != nil {
		return fmt.Errorf("waiting for uciok: %w", err)
	}
	for _, o := range p.setup.Options {
		if err := p.setOption(o); err != nil {
			return err
		}
	}
	return p.ready(ctx)
}

// Exited reports whether the process has ended (crashed, killed or quit).
func (p *Process) Exited() bool {
	select {
	case <-p.exited:
		return true
	default:
		return p.dead
	}
}

// Name is the engine's "id name".
func (p *Process) Name() string { return p.name }

// SearchRequest is one search.
type SearchRequest struct {
	Game     string   // a new game id sends "ucinewgame" first
	Moves    []string // UCI, from the start position
	Options  []Option // the level's options, set when they differ from the last search
	Limit    Limit
	Deadline time.Duration // then "stop"
	Grace    time.Duration // after "stop", wait this long for bestmove, then kill
}

// Search asks for the best move. ErrTimeout and ErrExited mean the process is
// dead (killed or crashed) and must be replaced.
func (p *Process) Search(ctx context.Context, r SearchRequest) (string, error) {
	if p.dead {
		return "", ErrExited
	}
	// Check the history before writing anything: only plain UCI moves reach
	// the engine's stdin.
	position, err := positionCommand(r.Moves)
	if err != nil {
		return "", err
	}
	p.drain() // leftovers, such as a bestmove that arrived after an earlier "stop"

	sctx, cancel := context.WithTimeout(ctx, r.Deadline)
	defer cancel()

	if r.Game != p.game {
		if err := p.send("ucinewgame"); err != nil {
			return "", err
		}
		if err := p.ready(sctx); err != nil {
			return "", p.failed(err)
		}
		p.game = r.Game
	}
	changed := false
	for _, o := range r.Options {
		if p.options[o.Name] != o.Value {
			if err := p.setOption(o); err != nil {
				return "", err
			}
			changed = true
		}
	}
	if changed {
		if err := p.ready(sctx); err != nil {
			return "", p.failed(err)
		}
	}
	if err := p.send(position); err != nil {
		return "", err
	}
	if err := p.send(r.Limit.GoCommand()); err != nil {
		return "", err
	}

	move, err := p.waitBestMove(sctx)
	if err == nil || errors.Is(err, ErrNoMove) || errors.Is(err, ErrExited) {
		return move, p.failed(err)
	}

	// Past the deadline: ask the engine to stop, give it a moment, then kill.
	if err := p.send("stop"); err != nil {
		return "", err
	}
	gctx, gcancel := context.WithTimeout(context.Background(), r.Grace)
	defer gcancel()
	move, err = p.waitBestMove(gctx)
	if err == nil || errors.Is(err, ErrNoMove) || errors.Is(err, ErrExited) {
		return move, p.failed(err)
	}
	p.logger.Warn("engine killed: no bestmove after stop", "setup", p.setup.Key, "pid", p.cmd.Process.Pid,
		"deadline_ms", r.Deadline.Milliseconds(), "grace_ms", r.Grace.Milliseconds())
	p.kill()
	return "", ErrTimeout
}

// waitBestMove reads until a "bestmove" line. A bare "bestmove" with no move
// is junk and skipped; "(none)" or anything that is not UCI is ErrNoMove.
func (p *Process) waitBestMove(ctx context.Context) (string, error) {
	var fields []string
	_, err := p.waitLine(ctx, func(l string) bool {
		f := strings.Fields(l)
		if len(f) >= 2 && f[0] == "bestmove" {
			fields = f
			return true
		}
		return false
	})
	if err != nil {
		return "", err
	}
	if !isUCIMove(fields[1]) {
		return "", fmt.Errorf("%w: %q", ErrNoMove, fields[1])
	}
	return fields[1], nil
}

// failed marks the process dead when err means it can no longer be used.
func (p *Process) failed(err error) error {
	if errors.Is(err, ErrExited) {
		p.dead = true
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		// Stuck before the search even began (ucinewgame or options): kill.
		p.kill()
		return ErrTimeout
	}
	return err
}

func (p *Process) setOption(o Option) error {
	if err := p.send("setoption name " + o.Name + " value " + o.Value); err != nil {
		return err
	}
	p.options[o.Name] = o.Value
	return nil
}

// ready sends isready and waits for readyok.
func (p *Process) ready(ctx context.Context) error {
	if err := p.send("isready"); err != nil {
		return err
	}
	_, err := p.waitLine(ctx, func(l string) bool { return l == "readyok" })
	return err
}

// send writes one line to the engine's stdin.
func (p *Process) send(line string) error {
	if p.dead {
		return ErrExited
	}
	if _, err := io.WriteString(p.stdin, line+"\n"); err != nil {
		p.dead = true
		return fmt.Errorf("%w: writing %q: %v", ErrExited, strings.Fields(line)[0], err)
	}
	return nil
}

// waitLine reads lines until match returns true, the context ends or the
// process exits.
func (p *Process) waitLine(ctx context.Context, match func(string) bool) (string, error) {
	for {
		select {
		case l, ok := <-p.lines:
			if !ok {
				p.dead = true
				return "", ErrExited
			}
			if match(l) {
				return l, nil
			}
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// drain discards lines already received.
func (p *Process) drain() {
	for {
		select {
		case _, ok := <-p.lines:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

// readStdout reads every line the engine writes. It never blocks on the
// channel: when nobody is reading, lines are dropped, so the pipe never fills
// and the engine never stalls on a write.
func (p *Process) readStdout(r io.Reader) {
	defer close(p.lines)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), maxLine)
	for sc.Scan() {
		select {
		case p.lines <- strings.TrimSpace(sc.Text()):
		default:
		}
	}
	// Anything after an over-long line is lost; keep the pipe drained anyway.
	_, _ = io.Copy(io.Discard, r)
}

// readStderr logs what the engine writes to stderr, one line at a time.
func (p *Process) readStderr(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), maxLine)
	for sc.Scan() {
		line := sc.Text()
		if len(line) > maxStderrLog {
			line = line[:maxStderrLog]
		}
		if strings.TrimSpace(line) != "" {
			p.logger.Info("engine stderr", "setup", p.setup.Key, "line", line)
		}
	}
	_, _ = io.Copy(io.Discard, r)
}

// kill ends the process now.
func (p *Process) kill() {
	p.dead = true
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	_ = p.stdin.Close()
}

// Close asks the engine to quit and kills it if it has not within quitWait.
// It is safe to call more than once.
func (p *Process) Close() {
	p.closeMu.Do(func() {
		if !p.dead {
			_ = p.send("quit")
		}
		_ = p.stdin.Close()
		select {
		case <-p.exited:
		case <-time.After(quitWait):
			p.kill()
			<-p.exited
		}
		p.dead = true
	})
}

func exitStatus(err error) string {
	if err == nil {
		return "exit 0"
	}
	return err.Error()
}
