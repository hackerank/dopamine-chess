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
