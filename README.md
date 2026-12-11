# Dopamine Chess

A lightweight chess.com-style web app: a Go server that serves a JSON API and a
React + TypeScript board from one origin, deployed on Railway with Postgres.

## Quick start

Requirements: Go 1.26, Node 26, Docker, make.

```sh
cp .env.example .env      # then edit values; .env is git-ignored
make db-up                # local Postgres on 127.0.0.1:5434 (dev and test databases)
make run                  # server on http://localhost:8080; applies migrations first
make test                 # Go tests, including integration tests against the test database
cd web && npm install && npm run dev   # board on http://localhost:5173
```

## API

| Method and path | Purpose |
|---|---|
| `GET /healthz` | `{"status", "db"}`: 200, or 503 when the database is unreachable |
| `GET /api/version` | `{"commit"}`: the deployed git commit, or `"dev"` |
| `POST /api/position` | Replays `{"moves": ["e2e4", "e7e5"]}` (UCI, at most 600, body up to 16 KB) |
| `POST /api/auth/signup` | `{identifier, countryCode, password}` → 201 and a session; 409 if the email or phone is taken |
| `POST /api/auth/login` | Same body → 200 and a session; every failure is the same 401 |
| `POST /api/auth/logout` | Ends the session on the server and clears the cookie → 204 |
| `GET /api/me` | `{id, handle, email, phone, createdAt}`, or 401 without a session |
| `PATCH /api/me` | `{handle}` → 200; 400 for a bad format, 409 if taken in any letter case |
| `POST /api/me/password` | `{currentPassword, newPassword}` → 204 and every other session ends; 403 if the current password is wrong |
| `GET /api/bots` | `{bots: [{id, handle, engine, name, description, version, online, levels: [{id, label}]}], enginesEnabled}` |
| `POST /api/games` | `{botId, level, color}` (`white`, `black` or `random`) → 201 and the game; 400 unknown bot or level, 503 engines off or offline, 429 after 20 games in 24 hours |
| `GET /api/games/{id}` | The game: players, `uci`, `san`, `fen`, `turn`, `status`, `result`, `ply`, `lastPlayedBy`, and `legalMoves` on your turn |
| `POST /api/games/{id}/moves` | `{ply, move}` → 200; 409 for a stale ply, the engine's turn or a finished game; 400 `{error, index, move}` if illegal |
| `POST /api/games/{id}/bot-turn` | `{ply}` → the engine moves; if that ply is already played, the game as it is; otherwise 409 |
| `POST /api/games/{id}/resign` | Ends a game in progress; the other side wins. 409 once it is over |

`POST /api/position` is stateless: send the whole game every time. It answers 200 with
`{"fen", "turn", "legalMoves", "san", "check", "status", "winner"}`, where `status` is one of
`playing`, `checkmate`, `stalemate`, `threefold`, `fifty-move`, `insufficient-material` and
`winner` is `null` unless the game ended in checkmate. A bad move gives 400
`{"error", "index", "move"}`; bad JSON or too many moves give 400 `{"error"}`, and an
oversized body gives 413.

Every POST, PATCH, PUT or DELETE under `/api/` must be JSON and carry an `Origin` listed in
`APP_ORIGIN`, or it gets 403. Browsers add `Origin` themselves; with curl, add it:

```sh
curl -s localhost:8080/api/position -H 'Origin: http://localhost:8080' \
  -H 'Content-Type: application/json' -d '{"moves": ["e2e4", "e7e5"]}'
```

Games: every game route needs a session, and every `/api/games/{id}` route answers 404 to
anyone who is not a player in that game, so a game id reveals nothing. The stored moves are
the game's source of truth: its position is always replayed through `internal/rules`. A move
is written in one transaction with the game row locked, and the `(game_id, ply)` primary key
refuses a second write of the same ply. The engine is asked with no transaction open, and
each player has at most one engine search running at a time (429 otherwise). See
[docs/security-review-day-04.md](docs/security-review-day-04.md).

Accounts: an identifier is an email (anything with `@`) or a mobile number, normalised to
E.164 with `countryCode` (default `+91`) unless typed with its own `+`. Formats are checked,
ownership is not (no verification yet). Passwords are stored as argon2id hashes; the session
cookie (`__Host-dc_session` over https, `dc_session` on local http) holds a random token whose
SHA-256 is all the database keeps. Failed log-ins are limited to 10 per identifier and 50 per IP
every 15 minutes, sign-ups to 10 per IP per hour (429 with `Retry-After`). At most 4 argon2id
jobs run at once; a request that waits more than 5 s gets 503. Every response carries a
same-origin Content-Security-Policy, `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy`, and
HSTS over https. See [docs/security-review-day-03.md](docs/security-review-day-03.md).

## Configuration

| Variable | Required | Meaning |
|---|---|---|
| `DATABASE_URL` | yes | Postgres connection string |
| `APP_ORIGIN` | yes | Comma-separated origins allowed to send state-changing requests, e.g. `https://chess.example.com` |
| `COOKIE_SECURE` | no | Defaults to `true`; set `false` only for local http |
| `PORT` | no | Defaults to `8080`; Railway sets it |
| `ENGINES_ENABLED` | no | Defaults to `true`. Kill switch: `false` starts no new engine games, and running games get random legal moves |
| `ENGINE_MAX_SEARCHES` | no | Defaults to `2` (1 to 16): the most engine searches running at once, across all engines |
| `ENGINE_DIR` | no | Defaults to `/opt/engines`, where the image keeps the engines |
| `GOMEMLIMIT` | no | Go runtime memory target, e.g. `350MiB` on a small instance: makes garbage collection run sooner |

On Railway, `RAILWAY_ENVIRONMENT_ID` (set by Railway) makes the server read the client IP
from `X-Real-IP`, which Railway's edge sets; elsewhere it uses the socket address.

## Engines

`internal/engine` runs each engine as a child process and speaks UCI to it over
stdin and stdout: one process per engine setup (each Maia net is its own),
started on first use, one search at a time each, stopped after 10 idle
minutes. Every engine runs with one thread and a small hash, and every search
has a deadline: past it the server sends `stop`, then kills the process and
plays a random legal move recorded as a fallback. At startup each engine gets a
quick check; one that fails is offline and the server starts anyway.

```sh
make docker-build
docker run --rm --entrypoint arena dopamine-chess -white maia:1100 -black stockfish:1320
```

## Database

`DATABASE_URL` is required. At startup the server applies any pending migration from
`server/internal/db/migrations/` (numbered `.sql` files compiled into the binary), each in
its own transaction under a Postgres advisory lock; if one fails, the server exits instead
of serving. Applied migrations are recorded in `schema_migrations`.

## Production build

```sh
make build && ./bin/server   # one binary with the web app embedded (no engines outside Docker)
make docker-build            # the full image, engines included (always linux/amd64)
docker run --rm -p 8080:8080 -e DATABASE_URL -e APP_ORIGIN dopamine-chess   # values from your shell
```

The image holds five chess engines under `/opt/engines` (`ENGINE_DIR`), each
pinned to an exact version and checked before use: Stockfish 19 (official
x86-64 binary, SHA-256), Maia v1.0 weights (SHA-256) and Leela's
T1-256x10-distilled network (SHA-256) run by lc0 v0.32.1 (built from source at
a pinned commit), Arasan 26.1 (built from source at a pinned commit) and GNU
Chess 6.2.9 (Debian's signed archive). Each licence file sits beside its engine.
The runtime is `debian:trixie-slim`, pinned by digest, running as the
unprivileged user `app`. Outside Docker the engines are simply unavailable.

## Deployment

Railway builds the root `Dockerfile` from `main`; the service is configured in the Railway dashboard (no config-as-code file) and needs `DATABASE_URL` and `APP_ORIGIN`, since Railway sets `PORT` and `RAILWAY_GIT_COMMIT_SHA` itself.

See [CLAUDE.md](CLAUDE.md) for layout, commands and conventions.

## Licence

Code: MIT, see [LICENSE](LICENSE). Chess piece images: see `web/public/pieces/LICENSE.md`.
