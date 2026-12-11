# Dopamine Chess developer commands. Works with the GNU Make 3.81 that ships with macOS.

# Load local settings from .env (git-ignored) if it exists, and export them to commands.
-include .env
export

PG_IMAGE     := postgres:17
PG_CONTAINER := dopamine-chess-db
PG_VOLUME    := dopamine-chess-db-data
PG_PORT      := 5434

# go:embed can only read inside its own package, so the web build is copied here.
WEBUI_DIST   := server/internal/webui/dist

.PHONY: db-up db-down psql run test build docker-build

## db-up: start local Postgres in Docker on 127.0.0.1:$(PG_PORT) and wait until it accepts connections
db-up:
	@test -n "$(POSTGRES_USER)" -a -n "$(POSTGRES_DB)" -a -n "$$POSTGRES_PASSWORD" || \
		{ echo "POSTGRES_USER, POSTGRES_PASSWORD and POSTGRES_DB must be set: cp .env.example .env"; exit 1; }
	@# Reuse the container if it exists; otherwise create it. The password is passed
	@# by name (-e POSTGRES_PASSWORD), so it never appears on the command line.
	@docker start $(PG_CONTAINER) >/dev/null 2>&1 || \
		docker run -d --name $(PG_CONTAINER) \
			-p 127.0.0.1:$(PG_PORT):5432 \
			-e POSTGRES_USER -e POSTGRES_PASSWORD -e POSTGRES_DB \
			-v $(PG_VOLUME):/var/lib/postgresql/data \
			$(PG_IMAGE) >/dev/null
	@echo "waiting for $(PG_CONTAINER)..."
	@until docker exec $(PG_CONTAINER) pg_isready -q -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)"; do sleep 1; done
	@# Integration tests get their own database, created once.
	@docker exec $(PG_CONTAINER) psql -q -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" -tAc \
		"SELECT 1 FROM pg_database WHERE datname = '$(POSTGRES_DB)_test'" | grep -q 1 || \
		docker exec $(PG_CONTAINER) createdb -U "$(POSTGRES_USER)" "$(POSTGRES_DB)_test"
	@echo "$(PG_CONTAINER) is ready on 127.0.0.1:$(PG_PORT) (databases $(POSTGRES_DB), $(POSTGRES_DB)_test)"

## db-down: remove the Postgres container (the data volume is kept)
db-down:
	@docker rm -f $(PG_CONTAINER) >/dev/null 2>&1 || true
	@echo "$(PG_CONTAINER) removed (volume $(PG_VOLUME) kept)"

## psql: open psql on the dev database
psql:
	docker exec -it $(PG_CONTAINER) psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)"

## run: run the server with settings from .env
run:
	cd server && go run ./cmd/server

## test: vet and test the Go server; integration tests use TEST_DATABASE_URL from .env
test:
	cd server && go vet ./... && go test ./...

## build: build the web app, embed it in the server, and build bin/server
build:
	cd web && npm ci && npm run build
	@# Replace the previous web build but keep the committed .gitkeep.
	find $(WEBUI_DIST) -mindepth 1 ! -name .gitkeep -delete
	cp -R web/dist/. $(WEBUI_DIST)/
	cd server && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../bin/server ./cmd/server
	@echo "built bin/server"

## docker-build: build the image with the engines (always linux/amd64: the engines are x86-64)
docker-build:
	docker build --platform linux/amd64 -t dopamine-chess .
