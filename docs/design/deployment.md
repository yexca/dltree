# Deployment

One image runs the Go server, serves the web UI, and carries MEGAcmd.

## Image

Multi-stage `Dockerfile` at the repository root:

1. `node:24-bookworm` builds `frontend/` (`npm ci`, `npm run build`).
2. `golang:1.27-bookworm` builds `backend/cmd/dltree` with `CGO_ENABLED=0`
   and `-ldflags "-X .../internal/buildinfo.Version=$(cat VERSION)"`.
3. `debian:bookworm-slim` runtime: `ca-certificates`, `tini`, and the official
   MEGAcmd package for Debian 12 from `https://mega.nz/linux/repo/Debian_12/`.
   Copy the binary to `/app/dltree` and the web build to `/app/static`.

- `ENTRYPOINT ["tini", "--", "/app/dltree"]`, `CMD ["serve"]`, `EXPOSE 7648`.
- `HEALTHCHECK` calls `/healthz` (a `dltree healthcheck` subcommand, so the
  image needs no curl).
- Runs as root: MEGAcmd keeps its session in `$HOME/.megaCmd` and starts its
  own server process on first use. `tini` reaps it.
- Platforms: `linux/amd64` always. Add `linux/arm64` only if MEGA publishes an
  arm64 Debian 12 package; check the repository listing and record the result
  here.

## Compose

```yaml
services:
  dltree:
    image: ${DLTREE_IMAGE:-dltree:local}
    build: .
    restart: unless-stopped
    ports:
      - "127.0.0.1:7648:7648"
    environment:
      TZ: ${TZ:-UTC}
      DLTREE_ADMIN_PASSWORD: ${DLTREE_ADMIN_PASSWORD:-}
      DLTREE_INDEX_TOKEN: ${DLTREE_INDEX_TOKEN:-}
      DLTREE_UPLOAD_MAX_MB: ${DLTREE_UPLOAD_MAX_MB:-512}
    volumes:
      - ./config:/config
      - ./config/mega:/root/.megaCmd
      - ./cache:/cache
    security_opt:
      - no-new-privileges:true
    stop_grace_period: 30s
```

- `./config` holds the database and, under `mega/`, the MEGAcmd session, which
  gives access to the MEGA account without the password. Protect it like a
  credential.
- `./cache` holds uploads while they import.
- v2 adds `./downloads:/downloads`.
- `.env.example` lists the variables above with comments.

### Reaching DLTree From Kikoto

- Same host, both in Docker: put both services on one network (an external
  network both compose files join) and set Kikoto's base URL to
  `http://dltree:7648`.
- Another host on the LAN: publish the port on the LAN address instead of
  `127.0.0.1`, set `DLTREE_ADMIN_PASSWORD`, and create a Work Index token.
- Behind a path prefix: Kikoto accepts a base URL such as
  `https://host.example/dltree` (a trailing slash is dropped) and calls
  `/dltree/work-index/v1/...`. DLTree serves only at its root, so the reverse
  proxy must strip the prefix before forwarding. The admin UI also expects the
  root; serve it from its own host name rather than a prefix.

## Startup

`dltree serve`:

1. Read the configuration; create `DLTREE_CONFIG_DIR` and
   `DLTREE_CACHE_DIR/uploads`; delete leftover uploads.
2. Open the database and apply pending migrations.
3. Mark `running` imports `failed` with `interrupted`.
4. Delete expired admin sessions.
5. Listen. On `SIGTERM`, stop accepting requests, cancel a running import (it
   rolls back and ends `failed` with `canceled`), and exit within 20 seconds.

## CLI In The Container

```bash
docker compose exec dltree dltree import /cache/example-workbook.xlsx
docker compose exec dltree dltree import --no-full-sync /cache/old-dltree.sqlite3
docker compose exec dltree mega-whoami
```

`dltree import` flags: `--no-full-sync`, `--allow-large-removal`. It prints
progress on stderr and the result summary on stdout, and exits non-zero when
the import fails.
