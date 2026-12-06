# Dopamine Chess: one image containing one Go binary with the React app embedded.

# ---- Stage 1: build the React app with Node LTS ----
FROM node:26-alpine AS web
WORKDIR /src/web
# Copy only the manifests first, so the npm ci layer is cached until dependencies change.
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# ---- Stage 2: build the Go server with the web build embedded ----
FROM golang:1.26-alpine AS server
WORKDIR /src/server
# Same trick: download modules in their own cached layer.
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
# go:embed reads internal/webui/dist, so the web build goes there.
COPY --from=web /src/web/dist ./internal/webui/dist
# CGO off gives a static binary that needs no C library; -trimpath and -s -w drop
# local paths and debug symbols.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# ---- Stage 3: minimal runtime, no shell, non-root ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/server /server
# The :nonroot image already defaults to this user; stating it keeps it visible.
USER nonroot:nonroot
# Documentation only: the server listens on $PORT (Railway sets it), default 8080.
EXPOSE 8080
ENTRYPOINT ["/server"]
