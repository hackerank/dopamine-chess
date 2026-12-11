package engine

import (
	"path/filepath"
	"strconv"
	"time"
)

// The levels below were tuned to answer in about 2 seconds or less on one
// thread. Option names and ranges come from each engine's own "uci" output:
//
//	Stockfish 19   option name UCI_Elo type spin default 1320 min 1320 max 3190
//	Arasan 26.1    option name UCI_Elo type spin default 3450 min 1000 max 3450
//	GNU Chess      no Elo option and no Threads option (it is single-threaded)
//	lc0 v0.32.1    option name Threads type spin default 0 min 0 max 128
//	               option name TaskWorkers type spin default -1 min -1 max 128
//	               option name MaxPrefetch type spin default 32 min 0 max 1024
//	               option name MinibatchSize type spin default 0 min 0 max 1024
//	               option name NNCacheSize type spin default 2000000 ...

const (
	// movetime levels get this long past their movetime before "stop".
	movetimeSlack = 2 * time.Second
	// depth and node levels have no clock of their own; this bounds them.
	searchDeadline = 4 * time.Second
	// smallHash is every engine's transposition table, in MB.
	smallHash = "16"
	// lc0CacheSize is lc0's neural-net cache, in positions (default 2,000,000).
	lc0CacheSize = "20000"
)

func opt(name, value string) Option { return Option{Name: name, Value: value} }

// eloLevel is a level that asks the engine to play at a target Elo.
func eloLevel(setup string, elo int, movetime time.Duration) Level {
	e := strconv.Itoa(elo)
	return Level{
		ID: e, Label: "Elo " + e, Setup: setup,
		Options:  []Option{opt("UCI_LimitStrength", "true"), opt("UCI_Elo", e)},
		Limit:    Limit{MoveTime: movetime},
		Deadline: movetime + movetimeSlack,
	}
}

// Catalog lists the engines and the process setups they run, with every
// program and file under dir (ENGINE_DIR).
func Catalog(dir string) ([]Engine, []Setup) {
	path := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }
	lc0 := path("lc0", "lc0")
	// One search thread and no helper threads (TaskWorkers=0). MaxPrefetch=0
	// and small batches make "go nodes N" cost about N evaluations: with the
	// defaults, even 5 nodes evaluated about 32 positions.
	lc0Options := func(weights string) []Option {
		return []Option{
			opt("WeightsFile", weights), opt("Backend", "blas"),
			opt("Threads", "1"), opt("TaskWorkers", "0"),
			opt("MaxPrefetch", "0"), opt("MinibatchSize", "8"),
			opt("NNCacheSize", lc0CacheSize),
		}
	}

	setups := []Setup{
		{Key: "stockfish", Path: path("stockfish", "stockfish"),
			Options: []Option{opt("Threads", "1"), opt("Hash", smallHash)}},
		{Key: "arasan", Path: path("arasan", "arasanx"),
			Options: []Option{opt("Threads", "1"), opt("Hash", smallHash), opt("OwnBook", "false")}},
		{Key: "gnuchess", Path: path("gnuchess", "gnuchess"), Args: []string{"--uci"},
			Options: []Option{opt("Hash", smallHash), opt("OwnBook", "false")}},
		{Key: "leela", Path: lc0, Options: lc0Options(path("lc0", "t1-256x10-distilled-swa-2432500.pb.gz"))},
	}

	// Maia: one setup per net, because each rating is its own weights file,
	// and always "go nodes 1": the net's first instinct is the human-like move.
	var maiaLevels []Level
	for _, rating := range []int{1100, 1300, 1500, 1700, 1900} {
		r := strconv.Itoa(rating)
		key := "maia-" + r
		setups = append(setups, Setup{Key: key, Path: lc0, Options: lc0Options(path("maia", key+".pb.gz"))})
		maiaLevels = append(maiaLevels, Level{
			ID: r, Label: "Elo " + r, Setup: key, Limit: Limit{Nodes: 1}, Deadline: searchDeadline,
		})
	}

	const sfTime = 800 * time.Millisecond
	const arasanTime = 800 * time.Millisecond
	engines := []Engine{
		{
			ID: "stockfish", Name: "Stockfish", Version: "Stockfish 19",
			Description: "The strongest engine there is, holding itself back to a target Elo.",
			Levels: []Level{
				eloLevel("stockfish", 1320, sfTime), eloLevel("stockfish", 1600, sfTime),
				eloLevel("stockfish", 1900, sfTime), eloLevel("stockfish", 2200, sfTime),
				eloLevel("stockfish", 2500, sfTime),
			},
		},
		{
			ID: "maia", Name: "Maia", Version: "maia-chess v1.0 on lc0 v0.32.1",
			Description: "A neural net trained on human games: it plays like a person of that rating.",
			Levels:      maiaLevels,
		},
		{
			ID: "arasan", Name: "Arasan", Version: "Arasan 26.1",
			Description: "A veteran engine with a classic style, aiming at a target Elo.",
			Levels: []Level{
				eloLevel("arasan", 1000, arasanTime), eloLevel("arasan", 1300, arasanTime),
				eloLevel("arasan", 1600, arasanTime), eloLevel("arasan", 1900, arasanTime),
				eloLevel("arasan", 2200, arasanTime),
			},
		},
		{
			ID: "gnuchess", Name: "GNU Chess", Version: "GNU Chess 6.2.9",
			Description: "The GNU Project's engine since 1984; easier levels search less deeply.",
			Levels: []Level{
				{ID: "easy", Label: "Easy", Setup: "gnuchess", Limit: Limit{Depth: 1}, Deadline: searchDeadline},
				{ID: "medium", Label: "Medium", Setup: "gnuchess", Limit: Limit{Depth: 5}, Deadline: searchDeadline},
				{ID: "hard", Label: "Hard", Setup: "gnuchess", Limit: Limit{Depth: 10}, Deadline: searchDeadline},
			},
		},
		{
			ID: "leela", Name: "Leela Chess Zero", Version: "lc0 v0.32.1, network T1-256x10-distilled",
			Description: "Leela Chess Zero's small neural net; easier levels look at fewer positions.",
			Levels: []Level{
				{ID: "easy", Label: "Easy", Setup: "leela", Limit: Limit{Nodes: 1}, Deadline: searchDeadline},
				{ID: "medium", Label: "Medium", Setup: "leela", Limit: Limit{Nodes: 20}, Deadline: searchDeadline},
				{ID: "hard", Label: "Hard", Setup: "leela", Limit: Limit{Nodes: 80}, Deadline: searchDeadline},
			},
		},
	}
	return engines, setups
}
