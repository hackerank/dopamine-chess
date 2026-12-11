# Dopamine Chess: one image holding the Go server (with the React app embedded)
# and five chess engines it runs as child processes.
#
# Every engine is pinned to an exact version and checked before use: downloads
# against a SHA-256, git sources against a commit hash, GNU Chess against
# Debian's signed archive. Nothing is built with -march=native, because Railway
# may build on one machine and run on another. Build for linux/amd64 (Stockfish's
# official binary and Arasan's avx2 build are x86-64): `make docker-build`.

# Debian 13 "trixie", pinned by digest: GNU Chess 6.2.9 is packaged only here,
# and the build stages share the runtime's glibc and libstdc++.
ARG DEBIAN_IMAGE=debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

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
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
# go:embed reads internal/webui/dist, so the web build goes there.
COPY --from=web /src/web/dist ./internal/webui/dist
# CGO off gives a static binary that needs no C library; -trimpath and -s -w drop
# local paths and debug symbols.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

# ---- Stage 3: download the pinned engine files and check their SHA-256 ----
FROM ${DEBIAN_IMAGE} AS fetch
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /fetch

# Stockfish 19, the official x86-64 "universal" build: it picks its CPU
# instructions at runtime. The SHA-256 is the one GitHub publishes for the asset.
ARG STOCKFISH_URL=https://github.com/official-stockfish/Stockfish/releases/download/sf_19/stockfish-linux-x86-64-universal.tar.gz
ARG STOCKFISH_SHA256=9defc0d4e55d49c65a6d042f3e571a39fcea499ade6dbe741b53b8c65e03611f
RUN curl -fsSL -o stockfish.tar.gz "$STOCKFISH_URL" \
 && echo "$STOCKFISH_SHA256  stockfish.tar.gz" | sha256sum -c - \
 && mkdir -p sf /out/stockfish \
 && tar -xzf stockfish.tar.gz -C sf \
 && find sf -type f -name 'stockfish-linux-x86-64*' ! -name '*.tar*' -exec cp {} /out/stockfish/stockfish \; \
 && find sf -type f -name 'Copying.txt' -exec cp {} /out/stockfish/LICENSE \; \
 && chmod 0755 /out/stockfish/stockfish \
 && test -s /out/stockfish/LICENSE \
 && rm -rf sf stockfish.tar.gz

# Maia (CSSLab maia-chess v1.0): one lc0 weights file per rating. Upstream
# publishes no checksums; these are the SHA-256s measured on first download.
ARG MAIA_URL=https://github.com/CSSLab/maia-chess/releases/download/v1.0
ARG MAIA_LICENSE_URL=https://raw.githubusercontent.com/CSSLab/maia-chess/v1.0/LICENSE
RUN mkdir -p /out/maia && cd /out/maia \
 && for r in 1100 1300 1500 1700 1900; do curl -fsSL -o "maia-$r.pb.gz" "$MAIA_URL/maia-$r.pb.gz"; done \
 && curl -fsSL -o LICENSE "$MAIA_LICENSE_URL" \
 && printf '%s\n' \
    "e1cf1cd0c96b8a4fa6a275f4b9fd54ed1ffebf9fe44641b9fceded310e9619c4  maia-1100.pb.gz" \
    "36195f87bf4761834baa0bf87472b18509a7261a9d7d6f1a8443261369a733f2  maia-1300.pb.gz" \
    "35ab6f20421d59e1df3b17c5a5016947af4c6761368ef84044a9a9c7619a9a00  maia-1500.pb.gz" \
    "d277eacd792d340a30abb464dc65127254e65cac57abca17facc469889b96478  maia-1700.pb.gz" \
    "e2f565f42d7cd9f122557e6dc4eb84e5bbaedceda1d404dc485d3611c7c97a12  maia-1900.pb.gz" \
    "3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986  LICENSE" \
    | sha256sum -c -

# Leela's small network, T1-256x10-distilled, from lczero.org. Upstream
# publishes no checksum; this is the SHA-256 measured on first download.
ARG LEELA_NET=t1-256x10-distilled-swa-2432500.pb.gz
ARG LEELA_NET_URL=https://storage.lczero.org/files/networks-contrib/t1-256x10-distilled-swa-2432500.pb.gz
ARG LEELA_NET_SHA256=bc27a6cae8ad36f2b9a80a6ad9dabb0d6fda25b1e7f481a79bc359e14f563406
RUN mkdir -p /out/lc0 \
 && curl -fsSL -o "/out/lc0/$LEELA_NET" "$LEELA_NET_URL" \
 && echo "$LEELA_NET_SHA256  /out/lc0/$LEELA_NET" | sha256sum -c -

# ---- Stage 4: a C++ toolchain shared by the two engines built from source ----
# binutils-gold: Arasan's Makefile links with -fuse-ld=gold, which Debian 13
# ships as a separate package.
FROM ${DEBIAN_IMAGE} AS toolchain
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      build-essential git ca-certificates meson ninja-build pkg-config \
      libopenblas-dev zlib1g-dev bc gawk \
      binutils-gold \
 && rm -rf /var/lib/apt/lists/*

# ---- Stage 5: Leela Chess Zero (lc0) v0.32.1 from source, BLAS (CPU) backend ----
FROM toolchain AS lc0
ARG LC0_TAG=v0.32.1
ARG LC0_COMMIT=fd71a2d921b689c5f479d3227c3806c8e272d9c5
RUN git clone --depth 1 --branch "$LC0_TAG" --recurse-submodules --shallow-submodules \
      https://github.com/LeelaChessZero/lc0.git /src/lc0 \
 && test "$(git -C /src/lc0 rev-parse HEAD)" = "$LC0_COMMIT"
WORKDIR /src/lc0
# native_arch=false: portable x86-64 code, not tuned to the build machine.
# Only the BLAS backend (OpenBLAS); every GPU and optional backend is off.
# Meson also downloads abseil-cpp 20240722.0 and eigen 3.4.0 (plus a wrapdb
# patch). Each is checked against the SHA-256 in lc0's subprojects/*.wrap
# files, which come with the pinned commit above.
RUN meson setup build --buildtype=release \
      -Dnative_arch=false -Dblas=true -Dopenblas=true \
      -Dopenblas_include=/usr/include/x86_64-linux-gnu/openblas-pthread/ \
      -Dopenblas_libdirs=/usr/lib/x86_64-linux-gnu/openblas-pthread/ \
      -Dispc=false -Dplain_cuda=false -Dcudnn=false -Dopencl=false -Ddx=false \
      -Donnx=false -Dgtest=false -Daccelerate=false -Ddefault_backend=blas \
 && ninja -C build lc0 \
 && mkdir -p /out/lc0 && cp build/lc0 /out/lc0/lc0 && cp COPYING /out/lc0/LICENSE

# ---- Stage 6: Arasan v26.1 from source, with its submodules, BUILD_TYPE=avx2 ----
FROM toolchain AS arasan
ARG ARASAN_TAG=v26.1
ARG ARASAN_COMMIT=0c0bebd04b5e5b99560cfd0998fd1cc48a97f8a9
ARG ARASAN_NETWORK=arasanv8-20261005.nnue
RUN git clone --depth 1 --branch "$ARASAN_TAG" --recurse-submodules --shallow-submodules \
      https://github.com/jdart1/arasan-chess.git /src/arasan \
 && test "$(git -C /src/arasan rev-parse HEAD)" = "$ARASAN_COMMIT"
WORKDIR /src/arasan/src
RUN make -j"$(nproc)" BUILD_TYPE=avx2 \
 && mkdir -p /out/arasan \
 && cp ../bin/arasanx-64-avx2 /out/arasan/arasanx \
 && cp "../network/$ARASAN_NETWORK" arasan.rc /out/arasan/ \
 && cp ../LICENSE /out/arasan/LICENSE

# ---- Stage 7: runtime. Debian slim, because the engines need glibc, libstdc++
# and OpenBLAS (Day 1's distroless/static image has none of them). ----
FROM ${DEBIAN_IMAGE}
# GNU Chess comes from Debian's signed archive at an exact version.
RUN apt-get update \
 && apt-get install -y --no-install-recommends gnuchess=6.2.9-0.1 libopenblas0 \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin app

ENV ENGINE_DIR=/opt/engines \
    OPENBLAS_NUM_THREADS=1
COPY --from=fetch /out/ /opt/engines/
COPY --from=lc0 /out/lc0/ /opt/engines/lc0/
COPY --from=arasan /out/arasan/ /opt/engines/arasan/
# GNU Chess lives where Debian installs it; ENGINE_DIR gets a link and its licence.
RUN mkdir -p /opt/engines/gnuchess \
 && ln -s /usr/games/gnuchess /opt/engines/gnuchess/gnuchess \
 && cp /usr/share/doc/gnuchess/copyright /opt/engines/gnuchess/LICENSE \
 && chmod -R a+rX,go-w /opt/engines

# Every command the Go stage built: server (the entry point) and arena.
COPY --from=server /out/ /usr/local/bin/
# Engines and the server run as this unprivileged user; it owns no files.
USER app:app
# Documentation only: the server listens on $PORT (Railway sets it), default 8080.
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/server"]
