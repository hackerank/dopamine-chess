package engine

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hackerank/dopamine-chess/server/internal/bots"
)

func TestCatalog(t *testing.T) {
	engines, setups := Catalog("/opt/engines")

	ids := []string{}
	for _, e := range engines {
		ids = append(ids, e.ID)
	}
	if strings.Join(ids, ",") != "stockfish,maia,arasan,gnuchess,leela" {
		t.Fatalf("engines = %v, want stockfish, maia, arasan, gnuchess, leela", ids)
	}

	bySetup := map[string]Setup{}
	for _, s := range setups {
		if _, dup := bySetup[s.Key]; dup {
			t.Errorf("setup %q twice", s.Key)
		}
		bySetup[s.Key] = s
		if !strings.HasPrefix(s.Path, "/opt/engines/") {
			t.Errorf("setup %s runs %q, outside ENGINE_DIR", s.Key, s.Path)
		}
		for _, f := range setupFiles(s) {
			if !strings.HasPrefix(f, "/opt/engines/") {
				t.Errorf("setup %s loads %q, outside ENGINE_DIR", s.Key, f)
			}
		}
		// One thread each. GNU Chess has no Threads option: it is single-threaded.
		if s.Key != "gnuchess" && !hasOption(s.Options, "Threads", "1") {
			t.Errorf("setup %s does not run with Threads=1", s.Key)
		}
		// Opening books are out of scope: engines that have one keep it off.
		if (s.Key == "arasan" || s.Key == "gnuchess") && !hasOption(s.Options, "OwnBook", "false") {
			t.Errorf("setup %s should set OwnBook=false", s.Key)
		}
		// lc0's default cache is two million positions; keep it small.
		if s.Path == "/opt/engines/lc0/lc0" && !hasOption(s.Options, "NNCacheSize", "20000") {
			t.Errorf("setup %s should set a small NNCacheSize", s.Key)
		}
		// lc0 starts helper threads unless TaskWorkers is 0, and evaluates 32
		// extra positions per batch unless MaxPrefetch is 0.
		if s.Path == "/opt/engines/lc0/lc0" && (!hasOption(s.Options, "TaskWorkers", "0") || !hasOption(s.Options, "MaxPrefetch", "0")) {
			t.Errorf("setup %s should set TaskWorkers=0 and MaxPrefetch=0", s.Key)
		}
	}

	eloLabel := regexp.MustCompile(`^Elo [0-9]{4}$`)
	named := map[string]bool{"Easy": true, "Medium": true, "Hard": true}
	for _, e := range engines {
		if e.Name == "" || e.Description == "" || e.Version == "" {
			t.Errorf("%s: name, description and version are required", e.ID)
		}
		if len(e.Levels) < 3 {
			t.Errorf("%s: %d levels, want at least 3", e.ID, len(e.Levels))
		}
		seen := map[string]bool{}
		for _, l := range e.Levels {
			if seen[l.ID] {
				t.Errorf("%s: level %q twice", e.ID, l.ID)
			}
			seen[l.ID] = true
			if _, ok := bySetup[l.Setup]; !ok {
				t.Errorf("%s %s: no setup %q", e.ID, l.ID, l.Setup)
			}
			// Elo labels only where the engine aims at an Elo or the net was
			// trained at that rating; the others are Easy, Medium and Hard.
			switch e.ID {
			case "stockfish", "arasan", "maia":
				if !eloLabel.MatchString(l.Label) {
					t.Errorf("%s %s: label %q, want \"Elo NNNN\"", e.ID, l.ID, l.Label)
				}
			default:
				if !named[l.Label] {
					t.Errorf("%s %s: label %q, want Easy, Medium or Hard", e.ID, l.ID, l.Label)
				}
			}
			// Every search must end, stop included, inside one bot turn.
			if l.Deadline <= 0 || l.Deadline+DefaultStopGrace > bots.MoveTimeout {
				t.Errorf("%s %s: deadline %v plus grace does not fit in a %v turn", e.ID, l.ID, l.Deadline, bots.MoveTimeout)
			}
			if l.Limit.MoveTime >= l.Deadline {
				t.Errorf("%s %s: movetime %v is not inside the deadline %v", e.ID, l.ID, l.Limit.MoveTime, l.Deadline)
			}
			if e.ID == "maia" && l.Limit.Nodes != 1 {
				t.Errorf("maia %s: go nodes %d, want 1", l.ID, l.Limit.Nodes)
			}
			if e.ID == "stockfish" || e.ID == "arasan" {
				if !hasOption(l.Options, "UCI_LimitStrength", "true") || !hasOption(l.Options, "UCI_Elo", l.ID) {
					t.Errorf("%s %s: want UCI_LimitStrength=true and UCI_Elo=%s", e.ID, l.ID, l.ID)
				}
			}
		}
	}
	// Maia 1100 and Maia 1900 are different setups (different weights).
	maia := engines[1]
	if maia.Levels[0].Setup == maia.Levels[len(maia.Levels)-1].Setup {
		t.Error("Maia levels should each have their own setup")
	}
}

func hasOption(opts []Option, name, value string) bool {
	for _, o := range opts {
		if o.Name == name && o.Value == value {
			return true
		}
	}
	return false
}
