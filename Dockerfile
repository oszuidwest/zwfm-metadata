# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.24 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download && go mod verify

COPY . .

# Use Docker's automatic platform variables
ARG TARGETOS
ARG TARGETARCH

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 \
    GOOS=${TARGETOS} \
    GOARCH=${TARGETARCH} \
    go build \
    -trimpath \
    -ldflags="-s -w -buildid= -X zwfm-metadata/utils.Version=${VERSION} -X zwfm-metadata/utils.Commit=${COMMIT} -X 'zwfm-metadata/utils.BuildTime=${BUILD_TIME}'" \
    -o /runtime/app/zwfm-metadata .

# Chainguard static publishes only :latest (rolling) plus immutable digests; pin via digest in CI for reproducibility.
# hadolint ignore=DL3007
FROM cgr.dev/chainguard/static:latest

LABEL org.opencontainers.image.source="https://github.com/oszuidwest/zwfm-metadata"

# Runtime files run as UID/GID 1000 to match volume permissions from prior alpine-based releases.
COPY --from=builder --chown=1000:1000 /runtime/app /app

WORKDIR /app
USER 1000:1000

EXPOSE 9000

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/app/zwfm-metadata", "-healthcheck", "http://127.0.0.1:9000/"]

CMD ["/app/zwfm-metadata", "-config", "/app/config.json"]
