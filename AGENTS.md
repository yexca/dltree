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
| `Dockerfile`, `docker-compose.yml` | [Image](docs/design/deployment.md#image), [Compose](docs/design/deployment.md#compose) |
| `.github/`, `.githooks/`, `scripts/`, `Makefile` | [Continuous Integration](docs/design/deployment.md#continuous-integration), [Sensitive-Data Check](docs/design/deployment.md#sensitive-data-check) |
| `VERSION`, a release | [Releases](docs/design/deployment.md#releases) |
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
  `size_bytes`, voice actors, `sale_date`, `work_type`, deletion flag) or an
  insert. The index revision never
  decreases. Downloads never move it, nor `updated_at`.
- Error messages sent to clients never contain paths, tokens, passwords, or
  MEGA URLs (admin work detail is the one place URLs appear). MEGAcmd output
  is stored and returned only with the URL removed.
- Download files go only under `DLTREE_DOWNLOADS_DIR`, in folders rendered
  from the template; partial files stay in `.dltree-partial/`.

## One Way Per Concern

The next change copies the code it finds, so each concern has one way.

- Search for an existing helper before writing one. The area guides name the
  code to copy for a common change.
- A change that replaces a way of doing something moves every caller and
  deletes the old way. Only data a release wrote and the Work Index API that
  Kikoto reads stay compatible.
- A failed check says what to do instead: fix the code. Never relax a rule,
  suppress it, or change a recorded value to get a change through, unless the
  message offers that. If the rule itself is wrong, stop and ask.
- A correction that can recur becomes a check (lint, `internal/archtest`, a
  script) whose message names the right way. It becomes a line in a guide only
  when no check can see it.

## Validation

| Change | Command |
| --- | --- |
| Anything, before a commit | `make sensitive-check` |
| Markdown, or a `docs/` path in a comment | `make docs-check` |
| After committing | `make commits-check` |
| Backend | `make backend-check` (gofmt, vet, `go test -short`) |
| Backend performance tests | `make backend-test-full` |
| Frontend | `make frontend-check` then `make frontend-build` |
| Image | `make docker-build`, then `make smoke` |

CI runs all of these except the performance tests.

- Tests protect behavior and contracts at the lowest layer that shows them.
- Fixtures and examples are synthetic: codes such as `RJ01000001`, URLs on
  `mega.example`, names such as "Example circle". Never commit a real workbook,
  database, MEGA session, account, or work record; the sensitive-data check
  refuses only what it can recognize.

## Git

- Commits are signed through the user's 1Password SSH agent. If signing needs
  approval or fails, stop and ask; never disable or bypass signing.
- A commit subject is `<action>(<scope>): <description>`, such as
  `fix(downloads): keep the queue order`
  ([Commit Format](docs/design/deployment.md#commit-format)).
- Work on a task branch. Merge into `main` only when the user asks: squash,
  unless every commit is a step worth keeping on its own. Say which and why
  before merging
  ([Merging Into Main](docs/design/deployment.md#merging-into-main)).
- Do not push, tag, open or update a pull request, or post on GitHub without
  the user's explicit approval. A pushed `vX.Y.Z` tag publishes a release.
- Never invent identifiers. The version comes from `VERSION`, the next
  migration number from `backend/migrations/`, and issue and pull request
  numbers from the user or the repository.
