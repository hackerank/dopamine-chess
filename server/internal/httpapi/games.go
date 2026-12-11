package httpapi

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
	"github.com/hackerank/dopamine-chess/server/internal/engine"
	"github.com/hackerank/dopamine-chess/server/internal/rules"
	"github.com/hackerank/dopamine-chess/server/internal/store"
)

const (
	msgGameNotFound   = "Game not found."
	msgGameOver       = "The game is over."
	msgNotYourTurn    = "It's not your turn."
	msgNotEnginesTurn = "It's not the engine's turn."
	msgStalePly       = "The game has moved on. Reload it to see the latest position."
	msgEnginesOff     = "Engine games are switched off right now. Try again later."
	msgEngineOffline  = "That engine is offline right now. Pick another one."
	msgUnknownBot     = "Pick one of the engines."
	msgUnknownLevel   = "Pick one of that engine's levels."
	msgBadColor       = "Colour must be white, black or random."
	msgOneSearch      = "The engine is still thinking in your other game. Try again in a moment."

	// DefaultGamesPerDay caps new engine games per player per 24 hours.
	DefaultGamesPerDay = 20
)

// Errors a game action's decision can return; each maps to one response.
var (
	errGameOver      = errors.New("game over")
	errStalePly      = errors.New("stale ply")
	errNotYourTurn   = errors.New("not your turn")
	errAlreadyPlayed = errors.New("ply already played")
)

// ---- Responses ----

type playerJSON struct {
	ID     string `json:"id"`
	Handle string `json:"handle"`
	IsBot  bool   `json:"isBot"`
}

type botRefJSON struct {
	Engine     string `json:"engine"`
	Name       string `json:"name"`
	Level      string `json:"level"`
	LevelLabel string `json:"levelLabel"`
}

// gameResponse is a game as its player sees it. The position is always the
// server's replay of the stored moves.
type gameResponse struct {
	ID           string     `json:"id"`
	White        playerJSON `json:"white"`
	Black        playerJSON `json:"black"`
	You          string     `json:"you"` // "white" or "black"
	Bot          botRefJSON `json:"bot"`
	UCI          []string   `json:"uci"`
	SAN          []string   `json:"san"`
	FEN          string     `json:"fen"`
	Turn         string     `json:"turn"`
	Check        bool       `json:"check"`
	Status       string     `json:"status"`
	Result       *string    `json:"result"`
	LegalMoves   []string   `json:"legalMoves"` // only on the caller's turn
	Ply          int        `json:"ply"`        // moves played so far: the next move's ply
	LastPlayedBy *string    `json:"lastPlayedBy"`
}

type levelJSON struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type botJSON struct {
	ID          string      `json:"id"`
	Handle      string      `json:"handle"`
	Engine      string      `json:"engine"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Version     string      `json:"version"`
	Online      bool        `json:"online"`
	Levels      []levelJSON `json:"levels"`
}

type botsResponse struct {
	Bots           []botJSON `json:"bots"`
	EnginesEnabled bool      `json:"enginesEnabled"`
}

// ---- Requests ----

type newGameRequest struct {
	BotID string `json:"botId"`
	Level string `json:"level"`
	Color string `json:"color"`
}

type moveRequest struct {
	Ply  int    `json:"ply"`
	Move string `json:"move"`
}

type botTurnRequest struct {
	Ply int `json:"ply"`
}

// ---- Helpers ----

func (a *api) engineByID(id string) (engine.Engine, bool) {
	for _, e := range a.engines {
		if e.ID == id {
			return e, true
		}
	}
	return engine.Engine{}, false
}

func (a *api) engineOnline(id string) bool {
	return a.enginesEnabled && a.engineAvailable != nil && a.engineAvailable(id)
}

// youIn is the caller's colour in g.
func youIn(g store.Game, userID string) rules.Color {
	if g.White.ID == userID {
		return rules.White
	}
	return rules.Black
}

func uciOf(g store.Game) []string {
	moves := make([]string, len(g.Moves))
	for i, m := range g.Moves {
		moves[i] = m.UCI
	}
	return moves
}

// toGameResponse replays the stored moves to describe the game.
func (a *api) toGameResponse(g store.Game, userID string) (gameResponse, error) {
	moves := uciOf(g)
	pos, err := rules.Replay(moves)
	if err != nil {
		return gameResponse{}, fmt.Errorf("replaying stored game %s: %w", g.ID, err)
	}
	you := youIn(g, userID)
	res := gameResponse{
		ID:     g.ID,
		White:  playerJSON{ID: g.White.ID, Handle: g.White.Handle, IsBot: g.White.IsBot},
		Black:  playerJSON{ID: g.Black.ID, Handle: g.Black.Handle, IsBot: g.Black.IsBot},
		You:    string(you),
		Bot:    botRefJSON{Engine: g.Engine, Level: g.Level, Name: g.Engine, LevelLabel: g.Level},
		UCI:    moves,
		SAN:    pos.SAN,
		FEN:    pos.FEN,
		Turn:   string(pos.Turn),
		Check:  pos.Check,
		Status: g.Status,
		Result: g.Result,
		Ply:    len(moves),
	}
	if e, ok := a.engineByID(g.Engine); ok {
		res.Bot.Name = e.Name
		if l, ok := e.Level(g.Level); ok {
			res.Bot.LevelLabel = l.Label
		}
	}
	res.LegalMoves = []string{}
	if g.Status == string(rules.StatusPlaying) && pos.Turn == you {
		res.LegalMoves = pos.LegalMoves
	}
	if res.SAN == nil {
		res.SAN = []string{}
	}
	if n := len(g.Moves); n > 0 {
		res.LastPlayedBy = &g.Moves[n-1].PlayedBy
	}
	return res, nil
}

func (a *api) writeGame(w http.ResponseWriter, r *http.Request, status int, g store.Game, userID string) {
	res, err := a.toGameResponse(g, userID)
	if err != nil {
		a.fail(w, r, "describing game", err)
		return
	}
	a.writeJSON(w, status, res)
}

// statusAfter is the stored status and result for a replayed position.
func statusAfter(pos rules.Position) (string, *string) {
	var result string
	switch pos.Status {
	case rules.StatusPlaying:
		return string(pos.Status), nil
	case rules.StatusCheckmate:
		result = "0-1"
		if pos.Winner == rules.White {
			result = "1-0"
		}
	default:
		result = "1/2-1/2"
	}
	return string(pos.Status), &result
}

// ---- Handlers ----

// listBots lists every engine with its levels; an engine that failed its
// startup check, or every engine while they are switched off, is offline.
func (a *api) listBots(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.Bots(r.Context())
	if err != nil {
		a.fail(w, r, "listing bots", err)
		return
	}
	res := botsResponse{Bots: []botJSON{}, EnginesEnabled: a.enginesEnabled}
	for _, b := range list {
		e, ok := a.engineByID(b.Engine)
		if !ok {
			continue // a bot whose engine this server does not know
		}
		bj := botJSON{
			ID: b.UserID, Handle: b.Handle, Engine: e.ID, Name: e.Name,
			Description: b.Description, Version: e.Version, Online: a.engineOnline(e.ID),
		}
		for _, l := range e.Levels {
			bj.Levels = append(bj.Levels, levelJSON{ID: l.ID, Label: l.Label})
		}
		res.Bots = append(res.Bots, bj)
	}
	a.writeJSON(w, http.StatusOK, res)
}

// createGame starts a game against an engine bot.
func (a *api) createGame(w http.ResponseWriter, r *http.Request) {
	s, _ := sessionFrom(r.Context())
	var req newGameRequest
	if !a.decode(w, r, &req) {
		return
	}
	if !a.enginesEnabled {
		writeError(w, http.StatusServiceUnavailable, msgEnginesOff)
		return
	}
	var userIsWhite bool
	switch req.Color {
	case "white":
		userIsWhite = true
	case "black":
		userIsWhite = false
	case "random":
		userIsWhite = rand.IntN(2) == 0 // fairness, not secrecy: math/rand is fine
	default:
		writeError(w, http.StatusBadRequest, msgBadColor)
		return
	}
	bot, err := a.store.BotByID(r.Context(), req.BotID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusBadRequest, msgUnknownBot)
		return
	}
	if err != nil {
		a.fail(w, r, "loading bot", err)
		return
	}
	e, ok := a.engineByID(bot.Engine)
	if !ok {
		writeError(w, http.StatusBadRequest, msgUnknownBot)
		return
	}
	if _, ok := e.Level(req.Level); !ok {
		writeError(w, http.StatusBadRequest, msgUnknownLevel)
		return
	}
	if !a.engineOnline(e.ID) {
		writeError(w, http.StatusServiceUnavailable, msgEngineOffline)
		return
	}

	id, err := a.store.CreateGame(r.Context(), s.user.ID, bot.UserID, req.Level, userIsWhite, a.gamesPerDay)
	var capErr *store.CapError
	if errors.As(err, &capErr) {
		seconds := max(1, int(math.Ceil(capErr.RetryAfter.Seconds())))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf(
			"You've started %d engine games in the last 24 hours. Try again in %s.", capErr.Limit, humanWaitLong(seconds)))
		return
	}
	if err != nil {
		a.fail(w, r, "creating game", err)
		return
	}
	g, err := a.store.Game(r.Context(), id, s.user.ID)
	if err != nil {
		a.fail(w, r, "loading new game", err)
		return
	}
	a.logger.InfoContext(r.Context(), "game created", "game", id, "engine", e.ID, "engine_level", req.Level)
	a.writeGame(w, r, http.StatusCreated, g, s.user.ID)
}

// humanWaitLong is humanWait that also counts in hours.
func humanWaitLong(seconds int) string {
	if seconds < 3600 {
		return humanWait(seconds)
	}
	return plural((seconds+3599)/3600, "hour")
}

// getGame returns a game to one of its players; to anyone else it does not exist.
func (a *api) getGame(w http.ResponseWriter, r *http.Request) {
	s, _ := sessionFrom(r.Context())
	g, err := a.store.Game(r.Context(), r.PathValue("id"), s.user.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, msgGameNotFound)
		return
	}
	if err != nil {
		a.fail(w, r, "loading game", err)
		return
	}
	a.writeGame(w, r, http.StatusOK, g, s.user.ID)
}

// playMove records the caller's move. The move must be for the current ply,
// on the caller's turn, in a game still in progress, and legal.
func (a *api) playMove(w http.ResponseWriter, r *http.Request) {
	s, _ := sessionFrom(r.Context())
	var req moveRequest
	if !a.decode(w, r, &req) {
		return
	}
	var illegal *rules.MoveError
	g, err := a.store.UpdateGame(r.Context(), r.PathValue("id"), s.user.ID, func(g store.Game) (store.Change, error) {
		switch {
		case g.Status != string(rules.StatusPlaying):
			return store.Change{}, errGameOver
		case req.Ply != len(g.Moves):
			return store.Change{}, errStalePly
		case (len(g.Moves)%2 == 0) != (youIn(g, s.user.ID) == rules.White):
			return store.Change{}, errNotYourTurn
		}
		pos, err := rules.Replay(append(uciOf(g), req.Move))
		if errors.As(err, &illegal) {
			return store.Change{}, err
		}
		if err != nil {
			return store.Change{}, err
		}
		status, result := statusAfter(pos)
		return store.Change{
			Move:   &store.Move{Ply: req.Ply, UCI: req.Move, SAN: pos.SAN[req.Ply], PlayedBy: "human"},
			Status: status, Result: result,
		}, nil
	})
	switch {
	case err == nil:
		a.writeGame(w, r, http.StatusOK, g, s.user.ID)
	case illegal != nil:
		a.writeJSON(w, http.StatusBadRequest, moveErrorResponse{Error: string(illegal.Reason), Index: req.Ply, Move: req.Move})
	default:
		a.gameError(w, r, err)
	}
}

// gameError answers the errors game actions share.
func (a *api) gameError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, msgGameNotFound)
	case errors.Is(err, errGameOver):
		writeError(w, http.StatusConflict, msgGameOver)
	case errors.Is(err, errStalePly), errors.Is(err, store.ErrPlyTaken):
		writeError(w, http.StatusConflict, msgStalePly)
	case errors.Is(err, errNotYourTurn):
		writeError(w, http.StatusConflict, msgNotYourTurn)
	default:
		a.fail(w, r, "updating game", err)
	}
}

// botTurn makes the engine's move at ply. It is idempotent: if that ply has
// been played already, it returns the game as it is. The engine is asked
// with no transaction open; the move is then written in one short one, and
// the (game_id, ply) primary key refuses a second writer.
func (a *api) botTurn(w http.ResponseWriter, r *http.Request) {
	s, _ := sessionFrom(r.Context())
	var req botTurnRequest
	if !a.decode(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	g, err := a.store.Game(r.Context(), id, s.user.ID)
	if err != nil {
		a.gameError(w, r, err)
		return
	}
	switch {
	case req.Ply < len(g.Moves):
		a.writeGame(w, r, http.StatusOK, g, s.user.ID) // already played: nothing to do
		return
	case g.Status != string(rules.StatusPlaying):
		writeError(w, http.StatusConflict, msgGameOver)
		return
	case req.Ply > len(g.Moves):
		writeError(w, http.StatusConflict, msgStalePly)
		return
	case (req.Ply%2 == 0) == (youIn(g, s.user.ID) == rules.White):
		writeError(w, http.StatusConflict, msgNotEnginesTurn)
		return
	}

	// One engine search per game and ply at a time in this process: a second
	// request (a double click, a refresh) waits for the first one's answer
	// instead of starting another search.
	done, first := a.turns.start(id, req.Ply)
	if !first {
		select {
		case <-done:
		case <-r.Context().Done():
			return
		}
		a.reloadGame(w, r, id, s.user.ID)
		return
	}
	defer a.turns.finish(id, req.Ply)

	// One engine search per player at a time, so one account with several
	// games cannot take every search slot from everyone else.
	if !a.turns.claimPlayer(s.user.ID) {
		w.Header().Set("Retry-After", "2")
		writeError(w, http.StatusTooManyRequests, msgOneSearch)
		return
	}
	defer a.turns.releasePlayer(s.user.ID)

	res, err := a.player.Move(r.Context(), bots.Request{
		GameID: id, Ply: req.Ply, Engine: g.Engine, Level: g.Level, Moves: uciOf(g),
	})
	if err != nil {
		a.fail(w, r, "choosing the engine's move", err)
		return
	}
	g, err = a.store.UpdateGame(r.Context(), id, s.user.ID, func(g store.Game) (store.Change, error) {
		switch {
		case len(g.Moves) != req.Ply:
			return store.Change{}, errAlreadyPlayed
		case g.Status != string(rules.StatusPlaying):
			return store.Change{}, errGameOver // resigned while the engine thought
		}
		pos, err := rules.Replay(append(uciOf(g), res.Move))
		if err != nil {
			return store.Change{}, fmt.Errorf("the player returned an illegal move: %w", err)
		}
		status, result := statusAfter(pos)
		latency := res.LatencyMS
		return store.Change{
			Move: &store.Move{
				Ply: req.Ply, UCI: res.Move, SAN: pos.SAN[req.Ply],
				PlayedBy: string(res.PlayedBy), LatencyMS: &latency,
			},
			Status: status, Result: result,
		}, nil
	})
	switch {
	case err == nil:
		a.writeGame(w, r, http.StatusOK, g, s.user.ID)
	case errors.Is(err, errAlreadyPlayed), errors.Is(err, store.ErrPlyTaken):
		a.reloadGame(w, r, id, s.user.ID) // someone else wrote this ply first
	default:
		a.gameError(w, r, err)
	}
}

func (a *api) reloadGame(w http.ResponseWriter, r *http.Request, id, userID string) {
	g, err := a.store.Game(r.Context(), id, userID)
	if err != nil {
		a.gameError(w, r, err)
		return
	}
	a.writeGame(w, r, http.StatusOK, g, userID)
}

// resign ends a game in progress; the other side wins.
func (a *api) resign(w http.ResponseWriter, r *http.Request) {
	s, _ := sessionFrom(r.Context())
	g, err := a.store.UpdateGame(r.Context(), r.PathValue("id"), s.user.ID, func(g store.Game) (store.Change, error) {
		if g.Status != string(rules.StatusPlaying) {
			return store.Change{}, errGameOver
		}
		result := "1-0"
		if youIn(g, s.user.ID) == rules.White {
			result = "0-1"
		}
		return store.Change{Status: "resigned", Result: &result}, nil
	})
	if err != nil {
		a.gameError(w, r, err)
		return
	}
	a.writeGame(w, r, http.StatusOK, g, s.user.ID)
}

// ---- One engine turn at a time per game and ply ----

// turnGuard tracks bot turns in progress in this process: per game and ply,
// and per player.
type turnGuard struct {
	mu      sync.Mutex
	running map[string]chan struct{}
	players map[string]bool
}

// claimPlayer marks the player as having a search running; false if they
// already have one.
func (t *turnGuard) claimPlayer(userID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.players == nil {
		t.players = map[string]bool{}
	}
	if t.players[userID] {
		return false
	}
	t.players[userID] = true
	return true
}

func (t *turnGuard) releasePlayer(userID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.players, userID)
}

func turnKey(gameID string, ply int) string { return gameID + "/" + strconv.Itoa(ply) }

// start registers a turn. first is true for the request that should do the
// work; the others wait on done.
func (t *turnGuard) start(gameID string, ply int) (done <-chan struct{}, first bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running == nil {
		t.running = map[string]chan struct{}{}
	}
	key := turnKey(gameID, ply)
	if ch, ok := t.running[key]; ok {
		return ch, false
	}
	ch := make(chan struct{})
	t.running[key] = ch
	return ch, true
}

func (t *turnGuard) finish(gameID string, ply int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := turnKey(gameID, ply)
	close(t.running[key])
	delete(t.running, key)
}
