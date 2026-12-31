# GO_VERSION has no default on purpose: the only source of truth is the
# `toolchain` directive in go.mod, and every supported build path (CI,
# release.yml, `make docker-build`) passes it in via scripts/go-version.sh.
# A bare `docker build` without the arg fails loudly instead of silently
# floating to whatever golang tag happens to be current.
# It must stay ABOVE the first FROM: BuildKit only expands global args
# (declared before any FROM) in image references.
ARG GO_VERSION

# Stage 1: Build Frontend SPA
# Build on BUILDPLATFORM (native host architecture) to avoid emulating Bun under QEMU.
# Output in web/dist is static HTML/JS/CSS, architecture-agnostic, and shared across targets.
FROM --platform=$BUILDPLATFORM oven/bun:1-alpine AS web-builder
WORKDIR /app/web
COPY web/package.json web/bun.lock ./
RUN --mount=type=cache,target=/root/.bun/install/cache bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

# Stage 2: Build Go Binary with Embedded Assets
# Build on BUILDPLATFORM using Go's native cross-compiler (CGO_ENABLED=0 GOOS/GOARCH)
# instead of running the Go toolchain inside slow QEMU software emulation.
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web-builder /app/web/dist ./web/dist

# Automatic Buildx multi-platform arguments
ARG TARGETOS
ARG TARGETARCH
# Central version — single source is VERSION file (and version.json for runtime)
ARG VERSION
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    VERSION=${VERSION:-$(cat VERSION 2>/dev/null || cat version.json | sed -n 's/.*"latestVersion": *"\([^"]*\)".*/\1/p')} && \
    echo "Building version $VERSION for ${TARGETOS:-linux}/${TARGETARCH:-amd64} on $BUILDPLATFORM" && \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -ldflags="-s -w -X 'dbusvn/router/internal/updater.CurrentVersion=${VERSION}'" -o dbusvn-router ./cmd/dbusvn-router/

# Stage 3: Minimal runtime image for target platform
FROM alpine:3.21
ARG VERSION
LABEL org.opencontainers.image.title="Dbusvn Router" \
      org.opencontainers.image.source="https://github.com/quangapit/Dbusvn-Router" \
      org.opencontainers.image.description="Dbusvn Router AI gateway" \
      org.opencontainers.image.version="${VERSION}"
RUN apk add --no-cache ca-certificates tzdata wget \
    && mkdir -p /data
ENV DATA_DIR=/data PORT=20130
VOLUME ["/data"]
COPY --from=builder /app/dbusvn-router /usr/local/bin/dbusvn-router
EXPOSE 20130
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD wget -qO- "http://127.0.0.1:${PORT:-20130}/health" >/dev/null 2>&1 || exit 1
ENTRYPOINT ["dbusvn-router"]
