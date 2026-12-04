# v1 Task Breakdown

Five tasks run in parallel, each in its own worktree and branch, then merge
into `main` for integration. Each task owns a disjoint set of paths. Touch a
path outside your list only when the task cannot be done otherwise, keep that
change minimal, and name it in your final report.

The shared skeleton on `main` is the contract between tasks:

- Schema: `backend/migrations/0001_init.sql`. Adding a column or table is a
  new migration file in your own task (`0002_<task>_<name>.sql`) and needs a
  line in your report; never edit `0001`.
- `internal/store`, `internal/config`, `internal/httpx`, `internal/tokens`:
  use as they are. A bug fix there is fine; report it.
- Stub packages (`importer`, `workindex`, `mega`) and `cmd/dltree/*.go`: the
  exported names and signatures in `importer.go`, `workindex.go`, `mega.go` and
  `main.go` stay; the owning task replaces the `stub.go` file and its
  `cmd/dltree` file.
- Specs: [Data Model](data-model.md), [Admin API](admin-api.md),
  [Work Index API](work-index-api.md), [Web UI](web-ui.md),
  [Deployment](deployment.md). If a spec is wrong or silent, choose the
  simplest reading, update that spec page in the same branch, and report it.

Every task: synthetic fixtures only (codes like `RJ01000001`, URLs on
`mega.example`, names like "Example circle"); `make backend-check` (Go tasks)
or `make frontend-check` (frontend) passes; commit on your branch with signed
commits; never push.

## T1 Importer

Owns: `backend/internal/importer/**`, `backend/cmd/dltree/import.go`,
dependency additions in `backend/go.mod`/`go.sum` (for example
`github.com/xuri/excelize/v2`).

Build the whole [Data Model](data-model.md) import path:

- `DetectKind`, `Run`, `RecoverInterrupted` per the contract in `importer.go`.
- Workbook reader (streaming rows, raw cell values, header map, date serials),
  legacy database reader (read-only), normalizers, size parser, ordered MEGA
  link JSON parser, link set hash, and the sync engine with buckets, link
  history, full sync, the large-removal guard, `changed_revision` rules, row
  error cap, progress every 500 rows, cancellation.
- `dltree import [--no-full-sync] [--allow-large-removal] FILE`: loads config
  from the environment, opens the store, runs with `TriggerCLI`, prints
  progress to stderr and a summary to stdout, exits 0 when completed, 1 when
  failed, 2 on usage errors.

Done when tests cover: every normalization rule; group order kept; each row
error type; duplicate codes; missing columns; empty source; insert, update,
unchanged, restore buckets; link set change keeps history and updates
`link_count`/`link_bytes`/`size_bytes`; full sync removes and a later import
restores; the guard rolls back and records `large_removal`, and
`AllowLargeRemoval` passes it; `changed_revision` moves on title, circle, size,
and deletion changes but not on tags or note; revision unchanged by an import
with no index change; cancel records `canceled`; a second concurrent `Run`
gets `ErrImportRunning`; legacy import. Build workbooks in tests with excelize
and legacy databases from the legacy schema in `testdata/`. A generated
100,000-row workbook (2 to 4 links a row) must import in under 60 seconds;
keep that as a test skipped under `-short`, and report the time.

## T2 Work Index API

Owns: `backend/internal/workindex/**`.

Implement [Work Index API](work-index-api.md) exactly: `/health`, `/entries`
(snapshot and `since`, cursor, `409`, `410`, 4 MiB page cap), `/lookup`
(1 to 200 codes, an empty list is `400`, case-insensitive, dedupe, removed works
missing), Bearer auth against `api_tokens` and `Options.EnvToken`, `404` for
unknown paths and methods, the shared error shape. ETag and `304` are an
optional extra: Kikoto does not send `If-None-Match`. Read the revision and the
page in one read transaction on `db.Read`.

The client is Kikoto's real code; read it, never edit it, and mirror its fake
server's paging, `409`, and `410` cases in your tests: see
[Kikoto Client](work-index-api.md#kikoto-client). The contract's source of truth
is the Work Index API reference in the Kikoto repository; if DLTree needs a
contract change, stop and report it instead of changing the wire format.

`last_used_at` writes go through `db.Write`, which an import holds for up to a
minute: do them off the request path (a goroutine with a 2-second timeout, at
most once a minute per token), and never fail a request because of them.

Done when tests seed works and imports directly and cover every rule above,
including a revision change between two pages, tombstones in `since`, a page
that stops early on size, an empty lookup, and auth with no token, a UI token,
and the environment token. Add a test that pages a 10,000-entry snapshot with
`limit=1000` and gets every code exactly once.

## T3 Server and Admin API

Owns: `backend/internal/httpapi/**`, `backend/internal/works/**`,
`backend/internal/jobs/**`, `backend/internal/auth/**`,
`backend/cmd/dltree/serve.go`.

- `serve`: the [Startup](deployment.md#startup) sequence and graceful
  shutdown.
- Composition: mount `workindex.NewHandler` at `/work-index/v1/` (and at
  `/work-index/v1` itself, so the bare prefix is never redirected),
  `mega.NewHandler` at `/api/mega/` behind the admin middleware, the
  rest of [Admin API](admin-api.md), `/healthz`, and the static SPA
  (`index.html` for any other `GET` that is not a file, except a missing
  `/assets/*` file, which is `404`; `Cache-Control: no-cache` on
  `index.html`, `public, max-age=31536000, immutable` on `/assets/*`).
- Middleware: request log (method, path, status, duration; never query
  strings of `/api/session` or bodies), panic recovery, the CSRF guard,
  admin sessions and the sign-in throttle, security headers
  (`X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`,
  `X-Frame-Options: DENY`, and for HTML
  `Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`).
- `works`: list, types, detail, and overview queries. The list must answer in
  under 150 ms on 100,000 works for every sort; add a test skipped under
  `-short` that checks it against a generated database.
- `jobs`: in-memory jobs; one import at a time; uploads streamed to disk with
  the size cap, sniffed with `importer.DetectKind` before the job starts,
  deleted when the job ends; `importId` set from the first progress report.
  Depend on a small interface for running an import so tests can fake it; wire
  `importer.Run` in `serve.go`.
- Session `last_seen_at` refresh at most once an hour, best effort, with a
  2-second timeout, because an import can hold the writer for a minute.

Done when `httptest` tests cover every route's success and main errors, auth
on and off, the CSRF guard, the SPA fallback, upload limit and sniffing, the
job lifecycle with a fake importer, and token create/list/revoke (the Work
Index handler accepting a created token is T2's test, not yours).

## T4 MEGA and Deployment

Owns: `backend/internal/mega/**`, `backend/cmd/dltree/healthcheck.go`,
`Dockerfile`, `.dockerignore`, `docker-compose.yml`, `.env.example`, the
`docker-*` and `smoke` targets in `Makefile`, and
[Deployment](deployment.md).

- `mega`: resolve each command in `CommandDir` or `PATH`; run with a timeout,
  argument lists (never a shell), output decoded as UTF-8 with replacement and
  capped at 16 KiB; serialize login and logout; cache status 15 seconds.
  Parse `mega-version`, `mega-whoami`, and `mega-df` output; detect "2FA
  required", "already logged in", and wrong credentials from `mega-login`.
  The password never reaches a log and is cut from any returned text.
  Implement every `/api/mega/*` route in [Admin API](admin-api.md#mega).
- Learn the real output formats from MEGAcmd inside the built image
  (`mega-version`, `mega-whoami` and `mega-df` while signed out, `mega-login`
  with a made-up `user@example.com` to see the wrong-credentials text). Never
  sign in with a real account. Keep the observed outputs as test fixtures,
  and drive tests through fake `mega-*` scripts in `testdata/`.
- `healthcheck`: `GET http://127.0.0.1:<port of DLTREE_HTTP_ADDR>/healthz`,
  3-second timeout, exit 0 on `200`.
- `Dockerfile`, compose, `.env.example`, `.dockerignore` per
  [Deployment](deployment.md). Check whether MEGA publishes an arm64 Debian 12
  package and record the answer there.
- `make smoke`: build the image, start it with temporary `config`/`cache`
  directories on a free port, wait for health, check `/healthz`,
  `GET /api/session`, `GET /work-index/v1/health`, then tear down. It can only
  pass after T3 merges; until then, show the image builds and that
  `docker run --rm --entrypoint mega-version <image>` works.

## T5 Frontend

Owns: `frontend/**`, the `frontend-*` and `dev-frontend` targets in `Makefile`.

- Build [Web UI](web-ui.md) against [Admin API](admin-api.md): shell, every
  page, the Kikoto Anthropic tokens and primitives, light/dark/system, i18n
  with `en` only, URL state for Works, upload with progress and job polling.
- npm scripts the Makefile calls: `dev`, `build`, `lint` (oxlint),
  `format:check` (prettier), `typecheck`, `test` (vitest run).
- `VITE_MOCK=1 npm run dev` serves a dev-only mock of every Admin API route
  with synthetic data (a few hundred works, imports with errors, a running job
  that advances, MEGA signed out with a 2FA flow, tokens).
- Check every page in the browser with the mock, light and dark, at a desktop
  width and at 390px.

Done when `make frontend-check` and `make frontend-build` pass and the report
lists any API shape the UI needed that the spec lacks.

## Integration (after merges)

Done by the PM session on `main`: merge the five branches, `make check`,
`make docker-build`, `make smoke`, import a generated 100,000-row workbook in the
running container, page the Work Index API with `curl` the way Kikoto will, and
walk every page in the browser. Then the user tries a real workbook and a real
MEGA sign-in.
