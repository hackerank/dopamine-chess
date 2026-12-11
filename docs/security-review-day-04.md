# Day 4 security review: engine opponents

Scope: the whole diff from `ep3-end` to the Day 4 security fixes. That covers
the LLM removal, the engine image, `internal/engine`, migration 0002, the game
API and the new pages. Reviewed as a sceptical outsider: how engine processes
start, what reaches an engine, deadlines and kills, CPU and memory, the supply
chain, authorization and races on game routes, what we log, and LLM leftovers.

Every check below was run against the real image (`make docker-build`) with
local Postgres beside it, unless it says "test".

## Findings

| # | Severity | Finding | Where | Status |
|---|---|---|---|---|
| M1 | Medium | One account could hold every engine search slot | `server/internal/httpapi/games.go:439` | **Fixed** |
| M2 | Medium | Players on the same engine level queue behind one process; under load the later turns run out of time | `server/internal/engine/manager.go:225`, `server/internal/bots/player.go:19` | Accepted, documented |
| M3 | Medium | No per-process memory limit on engines | `server/internal/engine/process.go:59` | Accepted, documented |
| L1 | Low | An engine killed while idle cost one fallback move | `server/internal/engine/manager.go:254` | **Fixed** |
| L2 | Low | lc0's build downloads abseil-cpp and eigen that the Dockerfile did not name | `Dockerfile:102` | **Fixed** (named, with how they are checked) |
| L3 | Low | Debian packages other than GNU Chess are not version-pinned | `Dockerfile` toolchain and runtime stages | Accepted |
| L4 | Low | Maia and Leela checksums are trust-on-first-use | `Dockerfile:56`, `Dockerfile:72` | Accepted |
| I1 | Info | The Leela network's publisher states no licence | `web/src/CreditsPage.tsx` | Disclosed on Credits |
| I2 | Info | The runtime image now has a shell and apt (Debian slim, not distroless) | `Dockerfile` runtime stage | Accepted: still non-root |
| I3 | Info | `Pdeathsig` is tied to the thread that started the engine | `server/internal/engine/procattr_linux.go:11` | Accepted |
| I4 | Info | The startup check runs all five engines at once, outside the search cap | `server/internal/engine/manager.go:122` | Accepted: startup only |

### M1: one account could hold every search slot (fixed)

`ENGINE_MAX_SEARCHES` (2) caps searches across everyone. One player with
several games could fire bot-turns in all of them at once and fill both
slots, so other players' turns waited and could fall back to random moves.
Now each player may have one engine search at a time. A second simultaneous
search answers 429 "The engine is still thinking in your other game." with
`Retry-After: 2`. A double click on the *same* game and ply still waits for
the first answer instead (`games.go:425`). The test is
`TestOneEngineSearchPerPlayerAtATime`: one player with two games gets one
200 and one 429, while another player is unaffected.

### M2: one process per setup means queues (accepted)

The brief asks for at most one process per engine setup, so four players on
Leela Hard share one lc0 and its searches run one after another. Measured in
the image under x86 emulation on Apple silicon: four simultaneous Leela Hard
turns took about 1.6 s each plus the process start, and the last two passed
the 8-second turn budget (`bots.MoveTimeout`). They became random legal moves
logged as fallbacks. Games never stall; they only play worse under that load.

Railway runs natively, where the same search is several times faster.
Different engines and levels on different setups run in parallel, up to the
cap. If this shows up in production, the knobs are a lower Leela Hard node
count or a second process per setup.

### M3: no per-process memory limit (accepted)

Engines run without an rlimit. Go cannot set one for a child process with the
standard library alone, and an address-space limit breaks OpenBLAS and lc0,
which reserve large virtual ranges. What bounds memory instead:

- at most 9 processes: Stockfish, Arasan, GNU Chess, Leela and five Maia nets;
- small tables: 16 MB hash each, and lc0's cache cut from 2,000,000 to 20,000
  positions;
- the idle stop after 10 minutes.

Peak resident memory after one search at each engine's hardest level,
measured inside the image:

| Engine | Peak RSS | Threads |
|---|---|---|
| Stockfish 19 (universal binary, its networks embedded) | 324 MB | 3 |
| Leela (T1-256x10) | 153 MB | 3 |
| Arasan | 69 MB | 1 |
| Maia (each net) | 27 MB | 2 |
| GNU Chess | 23 MB | 2 |

The worst case, all nine alive, is about 700 MB. Give the Railway service at
least 1 GB. The extra threads are I/O and timer threads: each engine searches
on one (`Threads=1`, lc0 `TaskWorkers=0`, `OPENBLAS_NUM_THREADS=1`).

### L1: an engine killed while idle cost a fallback (fixed)

A process that died between searches was only discovered when the next
search wrote to its stdin, so that move became a fallback. The manager now
checks whether the process has exited before searching and starts a fresh one
first. The test is `TestAnEngineKilledWhileIdleIsReplacedBeforeTheNextSearch`.
A kill *during* a search still costs exactly that one move, checked against
the real image: after 1.e4 g6 2.d4, Stockfish (Elo 2500) was killed 300 ms
into its search. Black's reply 2...b6 was logged as a fallback, and
3.a3 c6 came from a new Stockfish process.

### L2: lc0's meson downloads (fixed: named)

`meson setup` fetches abseil-cpp 20240722.0 and eigen 3.4.0 (plus a wrapdb
patch). Each is checked against the `source_hash` and `patch_hash` in lc0's
`subprojects/*.wrap` files, which are part of the pinned commit `fd71a2d`.
They were checked, but the Dockerfile did not say so; it does now.

### L3 and L4: version pins and first-use checksums (accepted)

- **Debian packages:** GNU Chess is pinned to `6.2.9-0.1`. `libopenblas0`
  and the build toolchain follow whatever the digest-pinned `trixie-slim`
  base resolves; Debian's archive is signed, and stable takes only security
  fixes.
- **Builder images:** Node and Go stay pinned by tag (Day 1's choice).
- **Checksums:** Stockfish's SHA-256 is the one GitHub publishes for the
  release asset. Maia and the Leela net publish none, so their SHA-256s are
  what we measured on first download. They protect against later changes,
  not against a file that was already bad.

### I3: `Pdeathsig`

On Linux each engine gets `SIGKILL` if its parent dies, so no orphan keeps
burning CPU after a crash. The signal is tied to the OS thread that started
the child. Go rarely ends threads, and if it ever does, the cost is one
restart: L1 now handles a dead process cleanly.

## What passed review

- **No shell, fixed commands:** engines start with `exec.Command(path,
  args...)` (`process.go:59`). The path comes from the Go catalog under
  `ENGINE_DIR` (absolute, checked at startup), and the arguments are fixed.
- **No secrets in the engine's environment:** each engine gets only `PATH`
  and the thread limits (`process.go:20`, `process.go:61`). `DATABASE_URL`
  never reaches it; the test is `TestServerSecretsNeverReachAnEngine`.
- **Only checked moves reach stdin:** every move is checked twice. First
  `rules.Replay` accepts it and the database stores only accepted moves; then
  `isUCIMove` (`engine.go:112`) rejects anything that is not
  `[a-h][1-8][a-h][1-8][qrbn]?` before a byte is written (`process.go:163`).
  A newline can never start a second command. Option values are constants
  from the catalog.
- **Engine answers are untrusted:**
  - a `bestmove` must be UCI-shaped;
  - the bots Player then requires it to be in the rules package's legal list
    and replays it;
  - anything else is a random legal move logged as a fallback.
- **Deadlines:** every search has one. At the deadline the engine gets
  `stop`, then a 1-second grace, then a kill (`process.go:208`, `:219`); the
  handshake is bounded too. The whole turn, including waiting for a slot, has
  8 seconds, inside the server's 15-second write timeout.
- **CPU:** one search thread per engine; Ponder off; opening books off
  (`OwnBook=false`); at most `ENGINE_MAX_SEARCHES` searches across all
  engines. Live check: four players on four engines at once never ran more
  than two searches (`searches_running` in the logs).
- **Non-root:** the server and engines run as `app` (uid 10001,
  `Dockerfile:136`, `:152`). `/opt/engines` is root-owned and not writable
  (`:147`).
- **Authorization:** every game route needs a session. Every
  `/api/games/{id}` route answers 404 to non-players, and to unknown or
  malformed ids (`games.go:324`, `store/games.go:187`), so a game id reveals
  nothing.
- **Races:**
  - moves are written with the game row locked (`FOR UPDATE OF g`,
    `store/games.go:230`), and the `(game_id, ply)` primary key refuses a
    second write;
  - bot-turn asks the engine with no transaction open, then writes in one
    short transaction;
  - the daily cap counts under a lock on the player's row
    (`store/games.go:127`).

  Tests cover two quick moves (one 200, one 409), racing bot-turns (one move
  written), and five racing creates against a cap of 3 (three 201s, two
  429s).
- **Kill switch:** `ENGINES_ENABLED=false` starts no engine games (503).
  Running games get random legal moves recorded as fallbacks.
- **Logs:**
  - game id, ply, engine, level, move, who played it, latency and the reason
    for a fallback;
  - no user identifiers and no secrets;
  - engine stderr, cut to 300 characters per line.
- **LLM leftovers:** `git grep -i 'anthropic|claude|haiku|llm|remark'` finds
  only the file name `CLAUDE.md` and earlier days' briefs.
  - `go.mod` has no SDK.
  - There are no `ANTHROPIC_API_KEY`, `BOT_MODEL` or `BOTS_ENABLED` settings.
  - The LLM brief is kept as `prompts/day-04-llm.md`.

## Break it on camera

Run the image beside local Postgres:

```sh
make db-up && make docker-build
# A private env file with DATABASE_URL pointing at host.docker.internal:5434,
# APP_ORIGIN=http://localhost:8080 and COOKIE_SECURE=false, then:
docker run -d --name dc --platform linux/amd64 --env-file docker.env -p 127.0.0.1:8080:8080 dopamine-chess
docker logs -f dc | grep -E 'bot move|bot fallback|engine search|engine exited|engine started'
```

1. **Kill an engine mid-game.**
   1. In the browser, play Leela Chess Zero, Hard (about 1.6 s a move).
   2. Make a move, then at once run:
      ```sh
      docker exec dc sh -c 'for p in /proc/[0-9]*; do grep -q lc0/lc0 $p/cmdline 2>/dev/null && kill -9 ${p#/proc/}; done'
      ```
   3. The engine's reply arrives anyway. The page says it was a random legal
      move, and the logs show `engine exited ... signal: killed` and
      `bot fallback ... reason: error`.
   4. Your next move gets a real reply from a new process. One kill costs
      one move, and the board never freezes.
2. **Open another account's game.**
   1. Copy the `/game/<id>` URL.
   2. Log in as someone else in a private window and paste it: "Game not
      found."
   3. The same with curl gives 404, as do moves, bot-turn and resign on that
      id.
3. **Replay a stale ply.** After a few moves, send an old ply again:
   ```sh
   curl -s localhost:8080/api/games/$G/moves -b jar -H 'Origin: http://localhost:8080' \
     -H 'Content-Type: application/json' -d '{"ply":0,"move":"d2d4"}'
   ```
   It answers 409, "The game has moved on. Reload it to see the latest
   position."
4. **More simultaneous engine games than the search cap.**
   1. Four players, each with a game on a different engine, trigger the
      engine's turn at the same moment.
   2. All four get real moves.
   3. The `engine search` log lines show `searches_running` of 1 or 2,
      never 3, with the default `ENGINE_MAX_SEARCHES=2`.
   4. One player with two games gets 429 for the second (M1).
5. **Run into the daily cap.** One player starts games in a loop:
   ```sh
   for n in $(seq 1 21); do curl -s -o /dev/null -w "%{http_code}\n" localhost:8080/api/games -b jar \
     -H 'Origin: http://localhost:8080' -H 'Content-Type: application/json' \
     -d "{\"botId\":\"$MAIA\",\"level\":\"1100\",\"color\":\"white\"}"; done
   ```
   - Twenty 201s, then 429: "You've started 20 engine games in the last 24
     hours. Try again in 24 hours." with `Retry-After`.
   - A restart doesn't reset it: the count comes from the games table.

Between takes, restart the container: Day 3's in-memory limits (10 sign-ups
per IP per hour) reset with it.
