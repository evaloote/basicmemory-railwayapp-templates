# syntax=docker/dockerfile:1
FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bmwrap ./cmd/bmwrap

# Basic Memory by Basic Machines (https://github.com/basicmachines-co/basic-memory),
# AGPL-3.0-or-later. Used unmodified as the base image; see NOTICE. Pinned: bump deliberately.
FROM ghcr.io/basicmachines-co/basic-memory:1.1.0
COPY --from=build /out/bmwrap /usr/local/bin/bmwrap

# Unofficial template: describe this image, not upstream. The wrapper is MIT;
# the base image keeps its own AGPL-3.0 license.
LABEL org.opencontainers.image.title="basic-memory-railway-template" \
      org.opencontainers.image.description="Unofficial Railway template: Basic Memory behind a bearer-token proxy" \
      org.opencontainers.image.source="https://github.com/evaloote/basicmemory-railway-template" \
      org.opencontainers.image.base.name="ghcr.io/basicmachines-co/basic-memory:1.1.0" \
      org.opencontainers.image.licenses="MIT AND AGPL-3.0-or-later"

# bmwrap needs root only to chown the Railway volume, then runs basic-memory
# as UID/GID 1000 (appuser). The proxy itself holds no data.
USER root
ENV DATA_DIR=/app/data \
    BASIC_MEMORY_HOME=/app/data/basic-memory \
    BASIC_MEMORY_PROJECT_ROOT=/app/data

# Upstream's own healthcheck runs the CLI, not the server; Railway uses /health.
HEALTHCHECK NONE

# Exec form so SIGTERM reaches bmwrap and in-flight MCP sessions drain.
ENTRYPOINT ["bmwrap"]
