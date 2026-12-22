# DLTree: Overview

DLTree is a self-hosted web application that imports DL tree workbooks into
SQLite, lets an administrator browse every work, manages a MEGAcmd login,
downloads works through a queue, and serves the read-only
[Work Index API](work-index-api.md) that Kikoto reads as a source of type
`dltree`.

It is a Go and TypeScript rewrite of DLTreeDownloader-SQLite (a Python CLI). It
does not read or write that project's database in place. It can import one
once, through the legacy import (see [Data Model](data-model.md#legacy-import)).

## Scope

### Included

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
- [Downloads](downloads.md): fetch a work's MEGA links with `mega-get` into
  `DLTREE_DOWNLOADS_DIR`, under a folder template, choosing files in the work
  drawer or many works at once from the Works list. `.par2` recovery files
  are left out unless chosen, and do not count toward a work's download state.
- A download queue kept in SQLite: concurrency setting, pause and resume,
  cancel and retry, automatic pause on low disk space or MEGA transfer quota,
  and resumption after a restart.
- A free-space check when downloads are requested and before each file
  starts.
- A per-link downloaded mark that survives link-set rewrites, a work-level
  download filter, and a Downloads page with live progress and history.

### Not Planned Yet

- Voice actor and circle pages, favorites, tag parsing.
- Bandwidth limits, file ownership other than root, and scanning the
  download directory for files DLTree did not download.
- More UI locales. Every string goes through i18next; only English ships.
- Multiple users or roles.

## Architecture

```text
browser (React SPA)        Kikoto (dltree source)
        |  /api/*                   |  /work-index/v1/*
        v                           v
+--------------------- dltree serve (one Go process) ---------------------+
| httpapi: routing, admin auth, CSRF guard, static SPA, /healthz           |
|   |-- works, imports, jobs, downloads, settings, tokens   (admin API)    |
|   |-- mega handler  -> internal/mega -> exec mega-* (MEGAcmd)            |
|   `-- workindex handler (token auth)                                     |
| jobs (in-memory) -> importer.Run -> sync engine                          |
| downloads scheduler (queue in SQLite) -> mega-get, mega-transfers        |
| store: SQLite (WAL) one writer pool + read pool, embedded migrations     |
+--------------------------------------------------------------------------+
        |                         |                        |
   /config/dltree.db     /root/.megaCmd (session)     /downloads
```

- One binary, `dltree`, with subcommands `serve` (default), `import`,
  `healthcheck` (the image's Docker health check), and `version`.
- SQLite through `modernc.org/sqlite` (no CGO). WAL mode, so readers (UI and
  Work Index API) keep a consistent snapshot while an import writes.
- The standard library `net/http` with Go 1.22+ routing patterns. No web
  framework.
- `log/slog` text logs to stdout. There are no log files.
- The web UI is a Vite build that the server serves from `DLTREE_STATIC_DIR`
  with an SPA fallback.

## Repository Layout

```text
backend/
  cmd/dltree/            main.go (dispatch), serve.go, import.go, healthcheck.go,
                         downloads.go and mega_transfers.go (MEGAcmd for the server and the queue)
  migrations/            0001_init.sql, 0002_downloads.sql, 0003_par2.sql, 0004_work_types.sql,
                         embedded by migrations.go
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
    downloads/           download queue: requests, scheduler, folder template, disk space
    workindex/           /work-index/v1 handler
    httpapi/             server composition, middleware, admin handlers
    archtest/            tests that enforce the dependency direction below and what only one place may use
frontend/                React + TypeScript + Vite + Tailwind SPA
docs/design/             these design documents
scripts/                 sensitive-data, doc link, and commit format checks, and their tests
.github/workflows/       continuous integration and releases
.githooks/               optional pre-commit and commit-msg hooks
Dockerfile, docker-compose.yml, Makefile, VERSION
```

Dependencies point inward: `cmd -> httpapi -> (works, jobs, auth, mega,
workindex, importer, downloads) -> (store, httpx, tokens, config)`. A domain
package never imports `httpapi`. `downloads` runs MEGAcmd through a small
interface of its own that `mega.Client` satisfies, and `cmd/dltree/serve.go`
wires them together, so either side is tested with a fake of the other.
`internal/archtest` fails the tests when an import breaks these rules or a
new package has no layer.

## Configuration

Every setting is an environment variable. The defaults suit the container.

| Variable | Default | Meaning |
| --- | --- | --- |
| `DLTREE_HTTP_ADDR` | `0.0.0.0:7648` | Listen address. |
| `DLTREE_CONFIG_DIR` | `/config` | Database and other durable state. |
| `DLTREE_CACHE_DIR` | `/cache` | Uploads and temporary files of a running import; safe to delete while stopped. |
| `DLTREE_DOWNLOADS_DIR` | `/downloads` | Downloaded files, and `.dltree-partial/` for files in transfer. |
| `DLTREE_DB_PATH` | `$DLTREE_CONFIG_DIR/dltree.db` | SQLite database. |
| `DLTREE_STATIC_DIR` | `/app/static` | Built web assets. Empty disables the UI. |
| `DLTREE_ADMIN_PASSWORD` | empty | When set, the web UI and `/api/*` need a sign-in. |
| `DLTREE_ALLOWED_HOSTS` | empty | Host names, separated by commas, that open the web UI while no password is set, beside `localhost` and IP addresses; see [Security Model](#security-model). Each is a bare name (`nas.example`): a scheme, port, path, or wildcard stops the start. |
| `DLTREE_INDEX_TOKEN` | empty | An extra Work Index token from the environment, beside the ones created in the UI. |
| `DLTREE_UPLOAD_MAX_MB` | `512` | Largest accepted upload. |
| `DLTREE_MEGACMD_DIR` | empty | Directory that holds the `mega-*` commands; empty searches `PATH`. |
| `DLTREE_SESSION_COOKIE_SECURE` | `false` | Mark the admin session cookie `Secure` (behind HTTPS). |
| `DLTREE_DB_READ_CONNECTIONS` | `4` | Size of the read pool. |

`$DLTREE_CONFIG_DIR/voice-actor-credits.txt`, when present, lists the voice
actor credits that hold a slash but name one performer; see
[Voice actor credits file](data-model.md#voice-actor-credits-file).

For local development, `make dev-backend` sets `DLTREE_HTTP_ADDR=127.0.0.1:7648`
and points the directories (downloads included) under `./.dev/`.

## Security Model

- The admin surface (`/api/*`, the UI) controls the MEGA account. Without
  `DLTREE_ADMIN_PASSWORD` it is open, and the compose file publishes the port
  on `127.0.0.1` only. Kikoto reaches DLTree over a shared Docker network or the
  LAN.
- While no password is set, `/api/*` answers, reads included, only when the
  request's `Host` is `localhost`, a name under `.localhost`, an IP address, or
  a name in `DLTREE_ALLOWED_HOSTS`, on any port. Any other name is
  `403 host_not_allowed`, so **opening the web UI by a DNS name, such as a LAN
  name or a reverse proxy's, needs a password or an entry in
  `DLTREE_ALLOWED_HOSTS`**. This blocks DNS rebinding: a web page whose own name
  is made to resolve to DLTree's address is same-origin with it, so it passes
  the origin check below and can read the answers, but it cannot hide its name.
  With a password the check is off, because such a page has no session cookie.
  The Work Index API, `/healthz`, and the static files answer under any name;
  Kikoto uses whatever name reaches DLTree.
- Every mutating `/api/*` request (any method but `GET`, `HEAD`, `OPTIONS`) must
  carry `X-DLTree-Request: 1`, and when an `Origin` header is present it must
  match the request host. This blocks cross-site form posts even with no
  password set. Failures are `403 forbidden`.
- Admin sessions: a random 32-byte id in the `dltree_session` cookie
  (`HttpOnly`, `SameSite=Strict`, `Path=/`), 30 days sliding expiry. The
  database holds only the HMAC-SHA-256 of the password keyed with that id, so
  changing `DLTREE_ADMIN_PASSWORD` ends every session. The password is compared
  in constant time. Sign-in attempts are throttled per client address (5 a
  minute).
- The Work Index API never returns MEGA URLs, file names, or paths. Its
  `message` fields never carry tokens or paths.
- The MEGA password is passed to `mega-login` as an argument, never logged, and
  redacted from any command output the API returns.
- MEGA URLs carry their decryption key. They appear only in the admin work
  detail; `mega-get` output is stored and returned with the URL removed, and
  command arguments are never logged.
- Download folders come from the template only, rendered segment by segment,
  so no work field can reach outside `DLTREE_DOWNLOADS_DIR`.
- Fixtures and docs use synthetic codes (`RJ01000001`) and reserved domains
  (`mega.example`). Never commit a real workbook, database, or MEGA session;
  the [sensitive-data check](deployment.md#sensitive-data-check) refuses them.

## Decisions

| Decision | Reason |
| --- | --- |
| Full-sync imports with a large-removal guard | Each workbook is a complete snapshot, and removals are what let Kikoto drop stale codes. The guard stops a truncated file from emptying the index. |
| Revision = id of the last import that changed an index entry | Import ids only grow and are never reused, as the contract requires. No extra counter to keep consistent. |
| Soft delete for works and links | Removed works come back when a later workbook lists them, and link history keeps downloaded marks across link-set rewrites. |
| Download queue in SQLite, import jobs in memory | A download queue runs for hours and must outlive a restart; an import is one short job whose history is already in `imports`. |
| One blocking `mega-get` per file, each into its own staging directory | DLTree owns order, concurrency, and cancellation; a per-item destination identifies its MEGAcmd transfer and keeps partial files out of the library. |
| Downloads never touch `changed_revision` | The Work Index API answers what the workbook says, not what is on disk. |
| In-memory jobs, durable `imports` rows | A job is only the live progress view; history and errors live in the database. The row of an import whose process ended is marked `failed`. |
| A file lock tells a live import from a dead one | The operating system drops it with the process, however that ends; a process id or a heartbeat can be wrong. See [Import Lock](data-model.md#import-lock). |
| One process serves both APIs | One container, one port. Different auth on each prefix. |
| Polling for job progress | A 1-second poll is enough for one import at a time and avoids SSE plumbing through proxies. |
