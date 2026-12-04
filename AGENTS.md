# Agent Guide

DLTree is a self-hosted web app: it imports DL tree workbooks into SQLite,
lists every work, manages a MEGAcmd login, downloads works through a queue,
and serves the read-only Work Index API that Kikoto reads. Go backend (`backend/`), React + TypeScript frontend
(`frontend/`), one Docker image.

## Read First

| Need | Page |
| --- | --- |
| Scope, architecture, configuration, security model | [docs/design/overview.md](docs/design/overview.md) |
| Schema, normalization, import sync, revisions | [docs/design/data-model.md](docs/design/data-model.md) |
| `/api/*` shapes | [docs/design/admin-api.md](docs/design/admin-api.md) |
| `/work-index/v1/*` contract | [docs/design/work-index-api.md](docs/design/work-index-api.md) |
| Pages, layout, styling | [docs/design/web-ui.md](docs/design/web-ui.md) |
| Download queue, folder template, MEGAcmd transfers | [docs/design/downloads.md](docs/design/downloads.md) |
| Image, compose, startup | [docs/design/deployment.md](docs/design/deployment.md) |
| Who owns which paths in v1 | [docs/design/tasks.md](docs/design/tasks.md) |
| Who owns which paths in v2 | [docs/design/tasks-v2.md](docs/design/tasks-v2.md) |

The specs are the contract between the backend and the frontend. Change the
spec page in the same commit as the code that changes a shape.

## Invariants

- The Work Index API never returns MEGA URLs, file names, or paths, and
  answers only what the contract allows.
- A work is identified by its stored `code`. Works and links are soft-deleted,
  never hard-deleted, so tombstones and link history survive.
- `changed_revision` moves only on an index-visible change (`title`, `circle`,
  `size_bytes`, deletion flag) or an insert. The index revision never
  decreases. Downloads never move it, nor `updated_at`.
- All writes go through `store.DB.Write` (one connection). An import holds it
  for up to a minute: request paths never wait on a write they can skip, and
  best-effort writes (session refresh, token `last_used_at`) run with a short
  timeout off the request path.
- Error messages sent to clients never contain paths, tokens, passwords, or
  MEGA URLs (admin work detail is the one place URLs appear). MEGAcmd output
  is stored and returned only with the URL removed.
- Download files go only under `DLTREE_DOWNLOADS_DIR`, in folders rendered
  from the template; partial files stay in `.dltree-partial/`.
- Domain packages never import `internal/httpapi`. `internal/downloads` runs
  MEGAcmd through its own interface and never imports `internal/mega`;
  `serve.go` wires them.

## Conventions

- Go: standard library first (`net/http` routing, `log/slog`, `database/sql`
  with `modernc.org/sqlite`). Add a dependency only when the standard library
  has no reasonable answer, and say why in the commit message.
- SQL lives in the domain package that owns the table, not in handlers.
- Times are RFC 3339 UTC text (`store.Now`, `store.Timestamp`).
- Tests protect behavior and contracts at the lowest layer that shows them.
  Fixtures are synthetic: codes such as `RJ01000001`, URLs on `mega.example`,
  names such as "Example circle". Never commit a real workbook, database,
  MEGA session, account, or work record.
- Frontend: every string through i18next (`frontend/src/i18n/en.json`);
  semantic color tokens only; pages call the typed client in `lib/api.ts`,
  never `fetch` directly.
- Docs: present tense, describe the current system.

## Validation

| Change | Command |
| --- | --- |
| Backend | `make backend-check` (gofmt, vet, `go test -short`) |
| Backend performance tests | `make backend-test-full` |
| Frontend | `make frontend-check` then `make frontend-build` |
| Image | `make docker-build`, then `make smoke` |

## Git

- Commits are signed through the user's 1Password SSH agent. If signing needs
  approval or fails, stop and ask; never disable or bypass signing.
- Work on your task branch; `main` changes only through the PM's merges.
