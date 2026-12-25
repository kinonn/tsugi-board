# syntax=docker/dockerfile:1
#
# TsugiBoard image: multi-stage build producing one pure-Go binary and a
# distroless non-root runtime.
#
# Builder Go minor version tracks the `go 1.26.0` directive in go.mod
# (golang:1.26-alpine). Cross-building works with buildx TARGETOS/TARGETARCH
# (linux/arm64 for Raspberry Pi, linux/amd64 for workstations/CI).
#
# NOTE: this file was statically reviewed against cmd/tsugi on a host without
# a Docker/Podman daemon. The first real `docker build` happens in CI (v* tag)
# or on the Pi at deploy time.

FROM golang:1.26-alpine AS build

WORKDIR /src

ARG VERSION=dev
ARG TARGETOS=linux
ARG TARGETARCH

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# modernc.org/sqlite is pure Go, so CGO can stay disabled for static binaries.
# main.version is the ldflag variable read by `tsugi --version`.
RUN mkdir -p /out/data \
 && CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH:-$(go env GOARCH)}" \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/tsugi ./cmd/tsugi \
 && chown 65534:65534 /out/data

FROM gcr.io/distroless/static-debian12:nonroot

LABEL org.opencontainers.image.title="TsugiBoard" \
      org.opencontainers.image.description="Server-first kanban board for humans and agents (no auth; LAN/Tailscale only)" \
      org.opencontainers.image.licenses="MIT"

# 0.0.0.0 inside the container so the published port reaches the server.
# No --port flag is needed: TSUGI_PORT defaults to 4242.
ENV TSUGI_LISTEN=0.0.0.0 \
    TSUGI_PORT=4242 \
    TSUGI_DATA_DIR=/data

# /data is pre-created owned by the nonroot user (uid/gid 65534) so a fresh
# named volume seeded from the image is writable; bind mounts need an explicit
# chown 65534:65534 on the host.
COPY --from=build --chown=65534:65534 /out/tsugi /tsugi
COPY --from=build --chown=65534:65534 /out/data /data

USER nonroot:nonroot
EXPOSE 4242
VOLUME ["/data"]

# Distroless has no shell, curl, or wget: the hidden Go subcommand probes
# http://127.0.0.1:<port>/healthz and exits 0 on HTTP 200, 1 otherwise.
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD ["/tsugi", "healthcheck"]

# With no args `tsugi` starts the server; `serve` is the explicit equivalent.
ENTRYPOINT ["/tsugi"]
CMD ["serve"]
