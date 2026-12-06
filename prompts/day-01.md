You're pairing with me on Day 1 of a 7-day build of Dopamine Chess, a lightweight chess.com-style web app. I'm teaching this build as I go, so prefer conventional, explainable choices over clever ones, and give a one-line reason for each decision.

HOW WE WORK
1. Clarify first. Before you create or change any file, ask every question you need answered in one batch (8 at most). Don't guess names, versions or paths.
2. Then propose a plan for the phases below and wait for my approval.
3. One phase at a time. At the end of each phase: run that phase's checks and show me the output, summarise the change in 3 to 5 bullets, commit with a clear message, then STOP until I type "continue".
4. Dependencies: standard library first. The only Go module allowed today is github.com/jackc/pgx/v5. Frontend: only what the official Vite React + TypeScript template installs. Ask before adding anything else.
5. Secrets: configuration comes only from environment variables. Never print, log or commit secrets; .env stays git-ignored.
6. Ask before every git push. If the same thing fails twice, stop and explain the root cause instead of trying a third variation.
7. No assistant attribution anywhere: no "Generated with" footers, no Co-Authored-By trailers, and no notes crediting an AI tool in commits, code, comments or docs.

THE SERIES, FOR CONTEXT ONLY (do not build any of this today)
Later days add accounts (email or phone plus password, server-side sessions), legal-move rules in Go, bot accounts whose moves come from an LLM, friends and online status over WebSockets, and on the last day a human opponent with a WebRTC video call. It all runs as one Go service on Railway that serves the API, the WebSocket and the built React app from one origin, with Railway Postgres behind it.

DAY 1 SCOPE

Repo (private on GitHub for now)
- server/  Go module github.com/<my-user>/<repo>/server
- web/     Vite + React + TypeScript
- prompts/, docs/
- CLAUDE.md, README.md, Makefile, .gitignore, .dockerignore, .github/workflows/ci.yml
- Dockerfile at the repo root, named exactly "Dockerfile"
- assets/pieces/ already holds 12 piece SVGs (wK.svg ... bP.svg, the Cburnett set, used under BSD). After scaffolding web/, git mv them to web/public/pieces/ and add a short licence note crediting Colin M. L. Burnett.

Phase 1: CLAUDE.md and skeleton
CLAUDE.md, 60 lines at most: what the app is, the stack and why, repo layout, commands, conventions (Go: wrap errors with %w, log with log/slog, context-aware handlers, table-driven tests; TypeScript: strict mode, function components, CSS variables for the theme), rules (no new dependency without asking, never print secrets, the server is the source of truth), and our definition of done.
Checks: show me the tree and CLAUDE.md.

Phase 2: Go server
- cmd/server/main.go plus small internal packages (config, HTTP handlers, webui).
- Listen on 0.0.0.0:$PORT, default 8080. DATABASE_URL is optional locally: if it's missing, start anyway and report the database as "unconfigured".
- net/http ServeMux with method patterns. Routes: GET /healthz and GET /api/version.
- /healthz returns JSON {"status": ..., "db": "ok" | "unconfigured" | "error"}. Ping through a pgx pool with a 2-second timeout. Return 503 when the database is configured but unreachable. Never put the connection string or raw driver errors in a response; log them.
- /api/version returns {"commit": ...} from RAILWAY_GIT_COMMIT_SHA, or "dev" when it's unset.
- Serve the built web app from an embedded filesystem in internal/webui (//go:embed all:dist). GET paths outside /api fall back to index.html; files under /assets/ get long-lived immutable caching; index.html gets no-cache. go:embed can't reach outside its package, so the build copies web/dist into server/internal/webui/dist. Keep a committed dist/.gitkeep so go build and go test work before the web app exists, return a clear 503 when index.html is missing, and test the handler with an in-memory filesystem.
- http.Server with read-header, read, write and idle timeouts, and graceful shutdown on SIGINT and SIGTERM.
- JSON logs via slog, one line per request: method, path, status, duration.
- Tests: /healthz with no database (200, "unconfigured") and with an unreachable one (503); the SPA fallback; /api/version.
- Makefile targets: db-up and db-down (local Postgres in Docker, official postgres image), run, test.
Checks: go vet ./..., go test ./..., then run against local Postgres and show curl output for /healthz with the database up and then stopped.

Phase 3: The board
- Scaffold web/ with the official Vite React + TypeScript template and remove the demo content.
- The Vite dev server proxies /api and /healthz to http://localhost:8080.
- A Board component rendered from the FEN piece-placement field (the start position today), with an orientation prop of "white" or "black":
  - an 8x8 CSS grid of square cells; board size min(92vw, 80vh, 640px)
  - square colours: a1 dark, h1 light, a8 light, h8 dark ("light on the right"); flipping must not change any square's colour
  - rank numbers on the left edge and file letters on the bottom edge, following the orientation
  - pieces as <img src="/pieces/wK.svg"> and so on, not draggable, with alt text like "white king on e1"
  - wood theme in CSS variables: --sq-light #EFD7AE (maple), --sq-dark #A8744A (walnut), a darker walnut frame, a subtle grain from CSS gradients only (no image files)
  - an aria-label on each square, such as "e4" or "e2, white pawn"
- A "Flip board" button, and a footer showing the commit from /api/version.
Checks: the type check and npm run build pass. Then give me a short checklist of squares and pieces to verify by eye.

Phase 4: One binary, one image
- make build: build web/, copy web/dist into server/internal/webui/dist, build the Go binary.
- Multi-stage Dockerfile: (1) Node LTS builds web/, (2) Go builds the server with web/dist copied in, CGO disabled, trimmed, (3) a minimal runtime image running as a non-root user.
- .dockerignore keeps node_modules, .git and local build output out of the build context.
Checks: run the single binary, then the Docker image; both serve the board and /healthz on localhost.

Phase 5: CI
- GitHub Actions on push and pull request: a web job (npm ci, type check, build) and a server job (go vet, go test ./...), pinned to the Go and Node versions I give you.
Checks: after I approve the push, show me the run's result (use gh if it's installed; otherwise tell me where to look).

Phase 6: Deploy
- Do not create railway.json or railway.toml. Railway has deprecated Config as Code and new services can't use it; I'll configure the service in the dashboard.
- When I tell you Railway is connected, verify the public URL: the board loads, /healthz returns db "ok", /api/version shows the deployed commit. Then make a trivial commit (a README line), push after I approve, and confirm the footer shows the new commit.
- Tag ep1-end and push the tag after I approve.

OUT OF SCOPE TODAY
Accounts, sessions, game logic, move validation, WebSockets, bots, database tables or migrations, routing libraries, CSS frameworks, state libraries.

Start with your questions.
