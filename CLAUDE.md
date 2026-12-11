# Dopamine Chess

A lightweight chess.com-style web app, built day by day. One Go service on Railway serves
the JSON API, (later) the WebSocket, and the built React app from a single origin, with
Railway Postgres behind it.

## Stack and why
- Go (stdlib `net/http`, `log/slog`) + `github.com/jackc/pgx/v5` + `github.com/corentings/chess/v2` (rules only, never an engine): small, explainable, one static binary.
- React + TypeScript via the official Vite template, plus `react-router` for pages: typed UI, fast dev server.
- Postgres 17 (Docker locally, Railway in production): one database we trust as the source of truth.
- Multi-stage Dockerfile → `debian:trixie-slim`, non-root, with five pinned, checksummed UCI engines (Stockfish, Maia and Leela on lc0, Arasan, GNU Chess): real opponents as child processes.

## Layout
- `server/` Go module `github.com/hackerank/dopamine-chess/server`
  - `cmd/server/` entry point; `cmd/arena` engine-vs-engine game; `internal/config` env vars; `internal/httpapi` routes + handlers;
    `internal/auth` identifiers, handles, argon2id passwords, session tokens (pure functions);
    `internal/store` all account SQL (parameterised only); `internal/ratelimit`, `internal/workgate` limits;
    `internal/bots` the computer's moves (legal only, else random); `internal/engine` UCI child processes, levels, search cap;
    `internal/db` migrations (`migrations/NNNN_name.sql`, applied at startup); `internal/testdb` per-test schemas;
    `internal/rules` the only place chess rules live (wraps `corentings/chess/v2`; no library types exported);
    `internal/webui` embedded web build (`dist/` is copied in by `make build`, only `.gitkeep` is committed)
- `web/` Vite + React + TypeScript (`/` Play, `/game/:id`, `/practice`, `/settings`, `/credits`, `/login`, `/signup`); pieces in `web/public/pieces/`
- `prompts/` each day's brief; `docs/` design notes and security reviews; `Dockerfile`, `Makefile`, `.github/workflows/ci.yml`

## Commands
- `make db-up` / `make db-down`: local Postgres in Docker on 127.0.0.1:5434 (dev + `_test` databases); `make psql`
- `make run`: run the server (reads `.env`; `DATABASE_URL` is required); `make test`: Go tests, integration included
- `make build`: build web, copy into the server, build `bin/server`; `make docker-build`: the image with engines
- `cd web && npm run dev`: Vite dev server, proxies `/api` and `/healthz` to :8080
- `cd web && npm run typecheck && npm run lint && npm run build`

## Conventions
Go
- Wrap errors with `fmt.Errorf("doing x: %w", err)`; handle or return, never both.
- Log with `log/slog` (JSON); one line per request.
- Handlers use `r.Context()` and pass it down; any I/O gets a timeout.
- Table-driven tests with `t.Run`; fakes via small interfaces, not mock libraries.

TypeScript
- `strict` mode; function components and hooks only.
- Theme values live in CSS variables; no CSS frameworks or state libraries.

## Rules
- No new dependency (Go module or npm package) without asking first.
- Config comes only from environment variables. Never print, log or commit secrets; `.env` stays git-ignored.
- Never put connection strings or raw driver errors in HTTP responses; log them instead.
- The server is the source of truth; the client only renders what it is told.
- Ask before every `git push`. If the same thing fails twice, stop and explain the root cause.
- No AI-tool attribution in commits, code, comments or docs.

## Lessons
- Day 2: the server owns the rules; the browser sends the whole UCI move list and draws the answer. Wrap libraries in our own types and pin their surprises with tests (draws it only lets you claim, a UCI decoder that checks only the first square).
- Day 3: store secrets one-way (argon2id passwords, SHA-256 tokens), authorize by design (only `/api/me` changes an account), then attack your own code: a limit that checks before it counts lets a burst through.
- Day 4: an engine is another program's untrusted output on a short leash: no shell, fixed paths, one thread, a deadline, then `stop`, then a kill; the rules package re-checks every move, and any failure is a random legal move, never a frozen board.

## Definition of done
- `go vet ./...` and `go test ./...` pass; `npm run typecheck` and `npm run build` pass.
- New behaviour has a test (Go) or a by-eye checklist (UI) that was actually run.
- No secrets in the diff; CLAUDE.md and README.md still match reality.
- One focused commit with a clear message; CI is green after push.
