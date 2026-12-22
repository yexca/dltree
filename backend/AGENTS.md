# Backend Agent Guide

The root [`AGENTS.md`](../AGENTS.md) invariants apply here. Open only the spec
section a change needs; the table at the end lists them.

## Dependency Direction

    cmd -> httpapi -> (works, jobs, auth, mega, workindex, importer, downloads) -> (store, httpx, tokens, config)

`internal/archtest` enforces this. A new package needs a row in its `layers`
table and a place above. `internal/downloads` and `internal/mega` never import each other;
`cmd/dltree/serve.go` wires them
([Repository Layout](../docs/design/overview.md#repository-layout)).

## One Place For Each

`internal/archtest` refuses these anywhere else, tests aside:

| What | Where |
| --- | --- |
| SQL | The domain package that owns the table, never `internal/httpapi` or `cmd/` |
| Starting a process | `Client.command` in `internal/mega`, which refuses on [native Windows](../docs/design/deployment.md#native-windows) |
| Reading the environment | `internal/config` |
| Time text (RFC 3339 UTC) | `store.Now`, `store.Timestamp`, `store.ParseTimestamp` |
| Error responses | `httpx.WriteError` |

A source file stays under 800 lines. Not checked, but the same idea:

- A validation error becomes a 400 with `httpx.BadRequestFrom(err)`.
- Nullable columns become JSON pointers with `store.StringPtr` and
  `store.Int64Ptr`.

## Writes and Data

- All writes go through `store.DB.Write` (one connection). An import holds it
  while it applies its rows, up to a minute on a slow disk: request paths never
  wait on a write they can skip, and best-effort writes (session refresh, token
  `last_used_at`) run with a short timeout off the request path. A background
  write that must not be lost begins with `store.DB.BeginWrite`, which also
  waits for an import in another process.
- A schema change is a new numbered file in `migrations/` with its pin in
  `migrations_test.go`. A file on `main` never changes.

## Go

- Standard library first: `net/http` routing, `log/slog`, `database/sql` with
  `modernc.org/sqlite`. Add a dependency only when the standard library has no
  reasonable answer, and say why in the commit message.
- MEGAcmd tests run against recorded outputs in `internal/mega/testdata/` and
  the one fake MEGAcmd, `testdata/fake-megacmd/`, through `newFake`. A new
  case is a new scenario in that fake, not a second fake. Tests never call a
  real MEGA account or an installed MEGAcmd: a test that starts the server
  sets its MEGAcmd directory or `PATH`.
- Slow performance tests check `testing.Short()` and skip.

## Code To Copy

| New | Copy |
| --- | --- |
| Endpoint that writes | `createToken`, `deleteToken` in [`handlers.go`](internal/httpapi/handlers.go) |
| Paged list | `listImports` in [`imports.go`](internal/httpapi/imports.go), `ListImports` in [`works/imports.go`](internal/works/imports.go) |
| Route test | [`routes_test.go`](internal/httpapi/routes_test.go), with rows from `workstest` |

## Which Page To Open

| Change | Page |
| --- | --- |
| Tables, columns, migrations | [Tables](../docs/design/data-model.md#tables) |
| Workbook reading, normalization | [Workbook Input](../docs/design/data-model.md#workbook-input), [Normalization](../docs/design/data-model.md#normalization) |
| Import sync, revisions, legacy import | [Sync Engine](../docs/design/data-model.md#sync-engine), [Index Revision](../docs/design/data-model.md#index-revision), [Legacy Import](../docs/design/data-model.md#legacy-import) |
| Any `/api/*` handler | [Admin API conventions](../docs/design/admin-api.md#conventions), then its resource section |
| `/work-index/v1/*` | [Work Index API](../docs/design/work-index-api.md) |
| Download queue, scheduler, folders | [Downloads](../docs/design/downloads.md) |
| MEGAcmd client, login, fake MEGAcmd | [MEGAcmd](../docs/design/deployment.md#megacmd) |
| Auth, CSRF, sessions, redaction | [Security Model](../docs/design/overview.md#security-model) |
| Environment variables | [Configuration](../docs/design/overview.md#configuration) |
| Startup, CLI subcommands | [Startup](../docs/design/deployment.md#startup), [CLI In The Container](../docs/design/deployment.md#cli-in-the-container) |
