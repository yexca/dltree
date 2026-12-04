# Agent Guide

DLTree is a self-hosted web app: it imports DL tree workbooks into SQLite,
lists every work, manages a MEGAcmd login, downloads works through a queue,
and serves the read-only Work Index API that Kikoto reads. Go backend
(`backend/`), React + TypeScript frontend (`frontend/`), one Docker image.

## Where To Read Next

Before changing files under a path, read its guide, then open only the spec
sections it names.

| Path | Guide |
| --- | --- |
| `backend/` | [`backend/AGENTS.md`](backend/AGENTS.md) |
| `frontend/` | [`frontend/AGENTS.md`](frontend/AGENTS.md) |
| `docs/`, `README.md`, any Markdown | [`docs/AGENTS.md`](docs/AGENTS.md) |
| `Dockerfile`, compose, `Makefile` | [Deployment](docs/design/deployment.md) |
| Anything else | [Design index](docs/design/README.md); scope and security in [Overview](docs/design/overview.md) |

The specs in `docs/design/` are the contract between the backend and the
frontend. Change the spec page in the same commit as the code that changes a
shape.

## Invariants

- The Work Index API never returns MEGA URLs, file names, or paths, and
  answers only what the contract allows.
- A work is identified by its stored `code`. Works and links are soft-deleted,
  never hard-deleted, so tombstones and link history survive.
- `changed_revision` moves only on an index-visible change (`title`, `circle`,
  `size_bytes`, deletion flag) or an insert. The index revision never
  decreases. Downloads never move it, nor `updated_at`.
- Error messages sent to clients never contain paths, tokens, passwords, or
  MEGA URLs (admin work detail is the one place URLs appear). MEGAcmd output
  is stored and returned only with the URL removed.
- Download files go only under `DLTREE_DOWNLOADS_DIR`, in folders rendered
  from the template; partial files stay in `.dltree-partial/`.

## Validation

| Change | Command |
| --- | --- |
| Backend | `make backend-check` (gofmt, vet, `go test -short`) |
| Backend performance tests | `make backend-test-full` |
| Frontend | `make frontend-check` then `make frontend-build` |
| Image | `make docker-build`, then `make smoke` |

- Tests protect behavior and contracts at the lowest layer that shows them.
- Fixtures are synthetic: codes such as `RJ01000001`, URLs on `mega.example`,
  names such as "Example circle". Never commit a real workbook, database,
  MEGA session, account, or work record.

## Git

- Commits are signed through the user's 1Password SSH agent. If signing needs
  approval or fails, stop and ask; never disable or bypass signing.
- Work on your task branch; `main` changes only through the PM's merges.
  Never push.
- If you hold a v1 or v2 task, its paths and rules are in
  [Tasks](docs/design/tasks.md) or [Tasks v2](docs/design/tasks-v2.md).

## Documentation

Docs are in present tense and describe the current system; the rules are in
[`docs/AGENTS.md`](docs/AGENTS.md).
