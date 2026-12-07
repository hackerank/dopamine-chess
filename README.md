# Dopamine Chess

A lightweight chess.com-style web app: a Go server that serves a JSON API and a
React + TypeScript board from one origin, deployed on Railway with Postgres.

## Quick start

Requirements: Go 1.26, Node 26, Docker, make.

```sh
cp .env.example .env      # then edit values; .env is git-ignored
make db-up                # local Postgres on 127.0.0.1:5434
make run                  # server on http://localhost:8080
cd web && npm install && npm run dev   # board on http://localhost:5173
```

## API

| Method and path | Purpose |
|---|---|
| `GET /healthz` | `{"status", "db"}`: 200, or 503 when the database is configured but unreachable |
| `GET /api/version` | `{"commit"}`: the deployed git commit, or `"dev"` |
| `POST /api/position` | Replays `{"moves": ["e2e4", "e7e5"]}` (UCI, at most 600, body up to 16 KB) |

`POST /api/position` is stateless: send the whole game every time. It answers 200 with
`{"fen", "turn", "legalMoves", "san", "check", "status", "winner"}`, where `status` is one of
`playing`, `checkmate`, `stalemate`, `threefold`, `fifty-move`, `insufficient-material` and
`winner` is `null` unless the game ended in checkmate. A bad move gives 400
`{"error", "index", "move"}`; bad JSON or too many moves give 400 `{"error"}`, and an
oversized body gives 413.

```sh
curl -s localhost:8080/api/position -H 'Content-Type: application/json' -d '{"moves": ["e2e4", "e7e5"]}'
```

## Production build

```sh
make build && ./bin/server              # one binary with the web app embedded
docker build -t dopamine-chess .        # or one image: node → go → distroless
docker run --rm -p 8080:8080 dopamine-chess
```

## Deployment

Railway builds the root `Dockerfile` from `main`; the service is configured in the Railway dashboard (no config-as-code file) and needs only `DATABASE_URL`, since Railway sets `PORT` and `RAILWAY_GIT_COMMIT_SHA` itself.

See [CLAUDE.md](CLAUDE.md) for layout, commands and conventions.

## Licence

Code: MIT, see [LICENSE](LICENSE). Chess piece images: see `web/public/pieces/LICENSE.md`.
