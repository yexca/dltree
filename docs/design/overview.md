# DLTree: Overview

DLTree is a self-hosted web application that imports DL tree workbooks into
SQLite, lets an administrator browse every work, manages a MEGAcmd login, and
serves the read-only [Work Index API](work-index-api.md) that Kikoto reads as a
source of type `dltree`.

It is a Go and TypeScript rewrite of DLTreeDownloader-SQLite (a Python CLI). It
does not read or write that project's database in place. It can import one
once, through the legacy import (see [Data Model](data-model.md#legacy-import)).

## Scope

### v1

- Import a DL tree workbook (`.xlsx`) from the web UI or the CLI, as a
  background job with progress, full-sync semantics, and a guard against large
  removals.
- Import a DLTreeDownloader-SQLite database (`.sqlite3`, `.db`) once, through
  the same sync engine.
- List every work with search, filters, sorting, paging, and a detail drawer
  that shows its files.
- Import history and per-import row errors, with a CSV export.
- MEGAcmd account: status, sign in (with 2FA), sign out, storage use.
- Work Index API v1 (`/work-index/v1/health`, `/entries`, `/lookup`) with
  optional Bearer tokens that the administrator creates in the UI.
- An optional admin password for the web UI.
- One Docker image (Go server, web assets, MEGAcmd) and a `docker-compose.yml`.

### Not in v1

- Downloads through `mega-get`, download queue, disk-space checks. The schema
  keeps every link (with history) so v2 can add them without a migration of
  existing rows.
- Voice actor and circle pages, favorites, tag parsing.
- More UI locales. Every string goes through i18next; only English ships.
- Multiple users or roles.

## Architecture

```text
browser (React SPA)        Kikoto (dltree source)
        |  /api/*                   |  /work-index/v1/*
        v                           v
+--------------------- dltree serve (one Go process) ---------------------+
| httpapi: routing, admin auth, CSRF guard, static SPA, /healthz           |
|   |-- works, imports, jobs, settings, tokens   (admin API)               |
|   |-- mega handler  -> internal/mega -> exec mega-* (MEGAcmd)            |
|   `-- workindex handler (token auth)                                     |
| jobs (in-memory) -> importer.Run -> sync engine                          |
| store: SQLite (WAL) one writer pool + read pool, embedded migrations     |
+--------------------------------------------------------------------------+
        |                                   |
   /config/dltree.db                /root/.megaCmd (session)
```

- One binary, `dltree`, with subcommands `serve` (default), `import`,
  `healthcheck` (the image's Docker health check), and `version`.
- SQLite through `modernc.org/sqlite` (no CGO). WAL mode, so readers (UI and
  Work Index API) keep a consistent snapshot while an import writes.
- The standard library `net/http` with Go 1.22+ routing patterns. No web
  framework.
- `log/slog` text logs to stdout. No log files in v1.
- The web UI is a Vite build that the server serves from `DLTREE_STATIC_DIR`
  with an SPA fallback.

## Repository Layout

```text
backend/
  cmd/dltree/            main.go (dispatch), serve.go, import.go
  migrations/            0001_init.sql, embedded by migrations.go
  internal/
    buildinfo/           version string set by -ldflags
    config/              environment configuration
    store/               open SQLite pools, run migrations
    httpx/               JSON responses, error shape, request decoding
    tokens/              Work Index token format and hashing
    importer/            xlsx and legacy readers, normalizers, sync engine
    works/               work list, detail, and stats queries
    jobs/                in-memory background jobs (imports)
    auth/                admin password sessions, login throttle
    mega/                MEGAcmd client and its /api/mega handler
    workindex/           /work-index/v1 handler
    httpapi/             server composition, middleware, admin handlers
frontend/                React + TypeScript + Vite + Tailwind SPA
docs/design/             these design documents
Dockerfile, docker-compose.yml, Makefile, VERSION
```

Dependencies point inward: `cmd -> httpapi -> (works, jobs, auth, mega,
workindex, importer) -> (store, httpx, tokens, config)`. A domain package never
imports `httpapi`.

## Configuration

Every setting is an environment variable. The defaults suit the container.

| Variable | Default | Meaning |
| --- | --- | --- |
| `DLTREE_HTTP_ADDR` | `0.0.0.0:7648` | Listen address. |
| `DLTREE_CONFIG_DIR` | `/config` | Database and other durable state. |
| `DLTREE_CACHE_DIR` | `/cache` | Uploads in progress; safe to delete while stopped. |
| `DLTREE_DB_PATH` | `$DLTREE_CONFIG_DIR/dltree.db` | SQLite database. |
| `DLTREE_STATIC_DIR` | `/app/static` | Built web assets. Empty disables the UI. |
| `DLTREE_ADMIN_PASSWORD` | empty | When set, the web UI and `/api/*` need a sign-in. |
| `DLTREE_INDEX_TOKEN` | empty | An extra Work Index token from the environment, beside the ones created in the UI. |
| `DLTREE_UPLOAD_MAX_MB` | `512` | Largest accepted upload. |
| `DLTREE_MEGACMD_DIR` | empty | Directory that holds the `mega-*` commands; empty searches `PATH`. |
| `DLTREE_SESSION_COOKIE_SECURE` | `false` | Mark the admin session cookie `Secure` (behind HTTPS). |
| `DLTREE_DB_READ_CONNECTIONS` | `4` | Size of the read pool. |

For local development, `make dev-backend` sets `DLTREE_HTTP_ADDR=127.0.0.1:7648`
and points the directories under `./.dev/`.

## Security Model

- The admin surface (`/api/*`, the UI) controls the MEGA account. Without
  `DLTREE_ADMIN_PASSWORD` it is open, and the compose file publishes the port
  on `127.0.0.1` only. Kikoto reaches DLTree over a shared Docker network or the
  LAN.
- Every mutating `/api/*` request (any method but `GET`, `HEAD`, `OPTIONS`) must
  carry `X-DLTree-Request: 1`, and when an `Origin` header is present it must
  match the request host. This blocks cross-site form posts even with no
  password set. Failures are `403 forbidden`.
- Admin sessions: a random 32-byte id in the `dltree_session` cookie
  (`HttpOnly`, `SameSite=Strict`, `Path=/`), stored only as a SHA-256 hash, 30
  days sliding expiry. The password is compared in constant time. Sign-in
  attempts are throttled per client address (5 a minute).
- The Work Index API never returns MEGA URLs, file names, or paths. Its
  `message` fields never carry tokens or paths.
- The MEGA password is passed to `mega-login` as an argument, never logged, and
  redacted from any command output the API returns.
- Fixtures and docs use synthetic codes (`RJ01000001`) and reserved domains
  (`mega.example`). Never commit a real workbook, database, or MEGA session.

## Decisions

| Decision | Reason |
| --- | --- |
| Full-sync imports with a large-removal guard | Each workbook is a complete snapshot, and removals are what let Kikoto drop stale codes. The guard stops a truncated file from emptying the index. |
| Revision = id of the last import that changed an index entry | Import ids only grow and are never reused, as the contract requires. No extra counter to keep consistent. |
| Soft delete for works and links | Removed works come back when a later workbook lists them, and link history stays for v2 downloads. |
| In-memory jobs, durable `imports` rows | A job is only the live progress view; history and errors live in the database. A server restart marks a `running` import row `failed`. |
| One process serves both APIs | One container, one port. Different auth on each prefix. |
| Polling for job progress | A 1-second poll is enough for one import at a time and avoids SSE plumbing through proxies. |
