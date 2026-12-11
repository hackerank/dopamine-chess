You're pairing with me on Day 4 of a 7-day build of Dopamine Chess, a lightweight chess.com-style web app. I'm teaching this build as I go, so prefer conventional, explainable choices over clever ones, and give a one-line reason for each decision.

WHERE WE ARE
Days 1 to 3 are done and tagged ep1-end, ep2-end and ep3-end. One Go service on Railway serves the React app and the API from one origin, with Railway Postgres behind it and migrations that run at startup. server/internal/rules replays a UCI move list and returns the position, the legal moves and the result. Players sign up, get a handle and stay logged in with a server-side session; bot accounts (is_bot) can never log in.
An earlier Day 4 attempt built opponents whose moves came from an LLM: the anthropic-sdk-go module, server/internal/bots, cmd/botdemo, migration 0002 (games, moves, bots), the game API, and the Play and game pages. We're changing course: the LLM goes, and five real chess engines take its place. Read CLAUDE.md, git log and git status to see exactly how far that work got before you ask anything.

HOW WE WORK
1. Clarify first. Before you create or change any file, ask every question you need answered in one batch (8 at most). Don't guess names, versions or paths.
2. Then propose a plan for the phases below and wait for my approval.
3. One phase at a time. At the end of each phase: run that phase's checks and show me the output, summarise the change in 3 to 5 bullets, commit with a clear message, then STOP until I type "continue".
4. Dependencies: no new Go modules today; the engine client uses the standard library, and github.com/anthropics/anthropic-sdk-go comes out. The engines are dependencies too: exactly the five below, plus Leela's network and the Maia weights, each pinned to an exact version and checked against a SHA-256 in the Dockerfile. Ask before adding anything else, system packages included.
5. Secrets: configuration comes only from environment variables. Never print, log or commit secrets; .env stays git-ignored.
6. Ask before every git push. If the same thing fails twice, stop and explain the root cause instead of trying a third variation.
7. No assistant attribution anywhere: no "Generated with" footers, no Co-Authored-By trailers, and no notes crediting an AI tool in commits, code, comments or docs.
8. Tests first. For each rule, write the failing test, show me it failing once, then write the code that makes it pass. Tests and CI never need an engine binary; they use a fake engine that speaks UCI.
9. Security choices out loud. Whenever you make one (how engine processes run, limits, what reaches an engine, who may see or move in a game, what we log), name it in your phase summary with a one-line reason. Use parameterised queries only; never build SQL from strings.

THE IDEA FOR TODAY
A chess engine is a separate program that speaks UCI, plain text over stdin and stdout: we send "position startpos moves e2e4" and "go movetime 500", and it answers "bestmove e7e5". The server runs each engine as a child process on a short leash: one thread, a time limit, and a watchdog that restarts it if it hangs or dies. The Day 2 rules package stays the referee and checks every engine move. The five engines also show five ways to play weaker on purpose: Stockfish and Arasan aim at an Elo, Maia imitates humans of one rating, GNU Chess searches less deeply, and Leela looks at fewer positions.

THE ENGINES
- Stockfish 19 (GPL-3.0): the official Linux x86-64 release binary, which picks its CPU instructions at runtime. Weaker play: UCI_LimitStrength with UCI_Elo.
- Maia (GPL-3.0): the CSSLab maia-chess v1.0 weights, maia-1100 to maia-1900, run by the lc0 binary, one weights file per rating, always with "go nodes 1".
- Arasan (MIT): built from its latest release tag with its git submodules and BUILD_TYPE=avx2. Its network file sits next to the binary, or it refuses to start. Weaker play: UCI_LimitStrength with UCI_Elo.
- GNU Chess 6.2.9 (GPL-3.0 or later): Debian's gnuchess package, run as "gnuchess --uci". It has no Elo option, so weaker play means a depth or time limit.
- Leela Chess Zero, lc0 v0.32.1 (GPL-3.0 or later): built from source with meson, ninja and OpenBLAS, with the native_arch build option off, plus the small T1-256x10-distilled network from lczero.org. Weaker play: fewer nodes.
Take every option name and range from the engine's own "uci" output, never from memory, and show me those lines.

DAY 4 SCOPE

Phase 1: Take out the LLM
- First list everything the LLM work added (files, routes, tables, columns, environment variables, dependencies, tests, UI), sorted into remove, keep and change, and wait for my approval.
- Remove the SDK module, the LLM client, cmd/botdemo, the remark, token counting, ANTHROPIC_API_KEY, BOT_MODEL and BOTS_ENABLED. Keep everything that isn't about the LLM: the games and moves tables, the game API and its rules (ply checks, the idempotent bot-turn, 404 for non-players, the daily cap), and the Play and game pages.
- Keep the bot-player interface and its fake. Until Phase 3, the real implementation plays random legal moves, so a full game still works.
- Never edit a migration that has already run anywhere; today's schema changes go in a new one.
- Don't rewrite pushed history. If an ep4-end tag already exists, don't move or delete it; ask me what to call today's tag.
Checks: go build ./... and go test ./..., grep -ri anthropic finds nothing in server/, web/ or the build files, then a curl game against a bot that answers with random legal moves.

Phase 2: Engines in the image
- The Dockerfile gets a build stage for each engine that compiles from source (lc0 and Arasan) and downloads the rest at pinned versions, each checked against its SHA-256; GNU Chess comes from Debian's signed package archive. Nothing is built with -march=native, because Railway may build on one machine and run on another.
- Engines, networks and weights live in one directory, ENGINE_DIR (default /opt/engines), with each licence file beside its engine.
- The runtime image must run C++ binaries that need glibc, libstdc++ and OpenBLAS. If Day 1's minimal image can't, switch to the smallest Debian base that can, still as a non-root user, and tell me the image size before and after.
- Locally, real engines run inside the image (with local Postgres beside it); outside Docker they're simply unavailable. Ask me which OS I develop on if that changes your plan.
Checks: docker build, the image size, then inside the container each engine answers "uci" with its id name and options, and "isready" with "readyok".

Phase 3: The engine client (server/internal/engine)
- One small UCI client on os/exec: start the process, send "uci" and wait for "uciok", set options, "isready" until "readyok", then for each move "ucinewgame" when the game changes, "position startpos moves ...", a "go" command with that level's limit, and read lines until "bestmove". Read stdout continuously so the pipe never fills, and send stderr to the logs.
- A process manager: at most one process per engine setup (Maia 1500 and Maia 1900 are different setups), started on first use, one search at a time each, and stopped after 10 idle minutes. ENGINE_MAX_SEARCHES (default 2) caps simultaneous searches across all engines.
- Every engine runs with one thread and a small hash. Every search has a deadline: past it, send "stop"; if "bestmove" still doesn't come, kill the process, start a fresh one next time, and play a random legal move recorded as a fallback.
- Levels live in Go code: each is a label, the UCI options to set and the go limit (movetime, depth or nodes). Tune every level to answer in about 2 seconds or less on one thread, and show me the measured times. A label shows an Elo only where the engine aims at one (Stockfish, Arasan) or the net was trained at that rating (Maia); GNU Chess and Leela get Easy, Medium and Hard.
- At startup every engine gets a quick check: uci, isready and one shallow search. An engine that fails is marked unavailable and logged, and the server still starts.
- The real bot player now asks the engine, checks the move again with the rules package, and plays a random legal move on any error.
- ENGINES_ENABLED (default true) is the kill switch: when false, no new engine games start and running games get random legal moves.
- Tests with the fake engine: a normal bestmove, an illegal one, garbage lines, no answer before the deadline, a crash mid-search, and the search cap holding under concurrent requests.
Checks: go test ./..., then cmd/arena inside the image: one game between two engine levels named on the command line, for the video Maia 1100 against Stockfish at its lowest Elo, printing the moves in SAN, the result, and each side's average time per move.

Phase 4: Opponents in the database and the API
- A new migration: five engine bot accounts (ask me for their handles), the bots table describing each by its engine instead of an LLM style, a level on each game, and the LLM-only columns dropped. Ask me whether old games against the LLM bots stay (with those bots retired) or go.
- GET /api/bots lists every engine with its levels, and an unavailable engine as offline.
- POST /api/games {botId, level, color}: an unknown level gets 400 and an offline engine gets 503. The rest of the game API keeps its rules.
- Integration tests with the fake engine: a short game ending in checkmate, a stale ply (409), another player's game (404), two bot-turn calls for one ply writing one move, the daily cap (429), ENGINES_ENABLED=false, an offline engine, and resignation.
Checks: go test ./..., then a curl session: create a game as black against Maia 1500 so it opens, fetch it, play a move, trigger bot-turn, resign.

Phase 5: The UI
- The Play page shows a card per engine with a one-line description, its level picker and an offline badge when needed, plus the colour choice.
- The game page drops the remark and shows the engine's name and level. Everything else stays: the board locks while the engine thinks, a page that loads on the engine's turn calls bot-turn itself, resign asks once to confirm, then a result banner and "New game".
- A Credits page linked from the footer: every engine and network with its version, licence and source link, and the Cburnett pieces.
Checks: the type check and npm run build pass, then give me a short manual test script for the DONE WHEN list.

Phase 6: Security review
- Review the whole diff since ep3-end as a sceptical security reviewer: how engine processes start (no shell, fixed paths and arguments, non-root), what reaches an engine's stdin (only moves the rules package accepted), deadlines, kills and restarts, CPU and memory limits, the supply chain (pinned versions and checksums), authorization and races on game routes, what we log, and any LLM leftovers. List findings by severity with file and line; fix only what I approve.
- Then help me break it on camera: kill an engine process mid-game, open another account's game, replay a stale ply, start more simultaneous engine games than the search cap, and run into the daily cap.

Phase 7: Ship
- Push after I approve; CI is green; Railway builds the image and runs the new migration. Tell me the build time and the image size. Then we play a full game against each engine on the live URL while I watch CPU and memory in Railway's metrics.
- Add today's lesson to CLAUDE.md in one line.
- Tag ep4-end (or the name I gave you) and push the tag after I approve.

DONE WHEN
- No LLM code, dependency or variable is left, and the app still builds and plays.
- All five engines answer inside the Docker image, and on the live URL I can finish a game against each, with every engine move legal.
- The arena game between Maia 1100 and Stockfish at its lowest Elo is on screen, with its moves and result.
- Killing an engine process mid-game costs at most one fallback move, and the board never freezes.
- Two quick clicks never play two moves, and a refresh on the engine's turn never leaves a game stuck.
- Another account gets 404 for my game.
- More simultaneous engine games than ENGINE_MAX_SEARCHES never run more searches at once.
- The Credits page lists every engine and network with its version and licence.
- go test ./... passes locally and in CI without any engine binary.

OUT OF SCOPE TODAY
Games against people, ratings, chess clocks, evaluation bars, hints, opening books, endgame tablebases, pondering, GPUs, Maia-2, game history, WebSockets.
