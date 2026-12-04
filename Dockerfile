# syntax=docker/dockerfile:1
#
# docs/design/deployment.md describes this image. The build stages run on the
# build host's platform and cross-compile; only the runtime stage is per
# target platform (linux/amd64 and linux/arm64).

# 1. Web UI. The stage tolerates a tree without frontend/package.json (it
# leaves an empty dist/), so the image builds before the frontend exists.
FROM --platform=$BUILDPLATFORM node:24-bookworm AS frontend
WORKDIR /src/frontend
# .nvmrc anchors each COPY so the frontend* wildcards may match nothing.
COPY .nvmrc frontend*/package*.json ./
RUN if [ -f package.json ]; then npm ci; fi
COPY .nvmrc frontend* ./
RUN if [ -f package.json ]; then npm run build; else mkdir -p dist; fi

# 2. Server binary.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS backend
ARG TARGETOS TARGETARCH
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY VERSION /src/VERSION
COPY backend/ ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X github.com/yexca/dltree/backend/internal/buildinfo.Version=$(cat /src/VERSION)" \
      -o /out/dltree ./cmd/dltree

# 3. Runtime: Debian 12 with MEGAcmd from MEGA's signed apt repository, which
# publishes both amd64 and arm64 packages. The megacmd postinst writes its own
# source entry (megaio.sources, with its own keyring) for the same repository,
# so the temporary entry used for the install is removed afterwards.
FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tini wget \
    && wget -qO /usr/share/keyrings/meganz.asc https://mega.nz/linux/repo/Debian_12/Release.key \
    && echo "deb [signed-by=/usr/share/keyrings/meganz.asc] https://mega.nz/linux/repo/Debian_12/ ./" \
       > /etc/apt/sources.list.d/megacmd.list \
    && apt-get update \
    && apt-get install -y --no-install-recommends megacmd \
    && rm -f /etc/apt/sources.list.d/meg*.list /usr/share/keyrings/meganz.asc \
    && apt-get purge -y wget \
    && apt-get autoremove -y \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /config /cache /downloads /root/.megaCmd

COPY --from=backend /out/dltree /app/dltree
COPY --from=frontend /src/frontend/dist /app/static

ENV DLTREE_HTTP_ADDR=0.0.0.0:7648 \
    DLTREE_CONFIG_DIR=/config \
    DLTREE_CACHE_DIR=/cache \
    DLTREE_DOWNLOADS_DIR=/downloads \
    DLTREE_STATIC_DIR=/app/static \
    PATH="/app:${PATH}"

EXPOSE 7648

HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --start-interval=2s --retries=3 \
    CMD ["/app/dltree", "healthcheck"]

ENTRYPOINT ["tini", "--", "/app/dltree"]
CMD ["serve"]
