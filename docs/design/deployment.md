# Deployment

One image runs the Go server, serves the web UI, and carries MEGAcmd.

## Image

Multi-stage `Dockerfile` at the repository root. The two build stages run on
the build host's platform (`--platform=$BUILDPLATFORM`) and cross-compile, so
only the runtime stage differs per target platform.

1. `node:24-bookworm` builds `frontend/` (`npm ci`, `npm run build`).
2. `golang:1.27-bookworm` builds `backend/cmd/dltree` with `CGO_ENABLED=0`,
   `-trimpath`, and `-ldflags "-s -w -X .../internal/buildinfo.Version=$(cat VERSION)"`.
3. `debian:bookworm-slim` runtime: `ca-certificates`, `tini`, and `megacmd`
   installed with apt from MEGA's signed repository
   `https://mega.nz/linux/repo/Debian_12/` (key `Release.key`). The package's
   own post-install script leaves a `megaio.sources` entry for the same
   repository. The binary goes to `/app/dltree`, the web build to
   `/app/static`, and `/app` is on `PATH`.

- `ENTRYPOINT ["tini", "--", "/app/dltree"]`, `CMD ["serve"]`, `EXPOSE 7648`.
- The image sets the container defaults `DLTREE_HTTP_ADDR=0.0.0.0:7648`,
  `DLTREE_CONFIG_DIR=/config`, `DLTREE_CACHE_DIR=/cache`,
  `DLTREE_DOWNLOADS_DIR=/downloads`, and `DLTREE_STATIC_DIR=/app/static`, and
  creates `/config`, `/cache`, `/downloads`, and `/root/.megaCmd`.
- `HEALTHCHECK --interval=30s --timeout=5s --start-period=30s
  --start-interval=2s --retries=3 CMD ["/app/dltree", "healthcheck"]`.
  `dltree healthcheck` sends `GET /healthz` to the port of `DLTREE_HTTP_ADDR`
  with a 3-second timeout and exits 0 on `200`, so the image needs no curl. A
  wildcard or empty host (`0.0.0.0`, `::`, `:7648`) is reached at
  `127.0.0.1`; a specific host is used as it is.
- Runs as root: MEGAcmd keeps its session in `$HOME/.megaCmd` and starts its
  own server process (`mega-cmd-server`) on the first `mega-*` command; the
  server logs to `/root/.megaCmd/megacmdserver.log`. `tini` reaps it.
- Platforms: `linux/amd64` and `linux/arm64`. MEGA publishes both for
  Debian 12 (`amd64/` and `arm64/` in the repository listing, `megacmd`
  2.7.1-1.1, checked 2026-12-04). Both images build from this Dockerfile and
  answer `mega-version` (`MEGAcmd version: 2.7.1.1: code 2070101`). Sizes:
  about 180 MB (arm64) and 160 MB (amd64).

### Make Targets

| Target | Does |
| --- | --- |
| `make docker-build` | `docker build -t $(DOCKER_IMAGE) .` for the host platform; `DOCKER_PLATFORM=linux/amd64` builds another, and `DOCKER_BUILD_FLAGS` adds options. |
| `make docker-build-multiarch` | `docker buildx build` for `linux/amd64,linux/arm64` into the build cache (nothing loaded or pushed). |
| `make smoke` | Builds the image, runs it on a free `127.0.0.1` port with tmpfs `/config`, `/cache`, `/downloads`, and `/root/.megaCmd` and `DLTREE_INDEX_TOKEN` set, waits up to 60 seconds for Docker's health check, checks `GET /healthz` (`200`), `GET /api/session` (`200`), `GET /work-index/v1/health` without a token (`401`) and with it (`200`), `GET /api/downloads/queue` (`200` with `available: true`), then removes the container. It prints the container log when a check fails. |

## Continuous Integration

`.github/workflows/ci.yml` runs on every pull request, on every push to
`main`, and as part of a [release](#releases). Its five jobs run in parallel on
`ubuntu-24.04`:

| Job | Runs | Cached |
| --- | --- | --- |
| Sensitive data | `make sensitive-check`, `make sensitive-check-history` | nothing |
| Docs and commits | `make docs-check`: links in Markdown and `docs/` paths in code comments lead to a file and heading that exist; `make commits-check`: the [commit format](#commit-format) | nothing |
| Backend | `make backend-check` | Go modules and build cache, by `backend/go.sum` |
| Frontend | `make frontend-install`, `make frontend-check`, `make frontend-build` | npm downloads, by `frontend/package-lock.json` |
| Image | `make smoke`, which builds the image | layers of the final image, by `Dockerfile` and week |

- Go comes from `backend/go.mod` and Node from `.nvmrc`.
- The workflow can only read the repository. It uses no secrets, publishes no
  image, and deploys nothing. Actions are pinned to a commit, with the release
  in a comment.
- The image cache is a directory written by a `docker-container` builder. It
  mostly saves the MEGAcmd install; the week in its key brings in new Debian
  and MEGAcmd packages.
- The performance tests stay out of CI. They compare elapsed time on 100,000
  rows with fixed limits (150 ms for a query, 60 seconds for an import), and
  the speed of a shared runner varies too much for a failure to mean something.
  Run `make backend-test-full` by hand when a change touches the importer or
  the work queries.

## Commits And Merges

### Commit Format

```text
<action>(<scope>): <description>
```

| Action | For |
| --- | --- |
| `feat`, `fix`, `perf` | A change in behavior: new, corrected, or faster |
| `refactor` | Code that behaves as before |
| `docs`, `test`, `ci` | Only documentation, tests, or workflows |
| `chore` | Dependencies, release preparation, and other upkeep |
| `revert` | Undoing an earlier commit |
| `merge` | A merge commit, and only that |

The scope is required: the area in lower case, such as a backend package or a
page (`importer`, `downloads`, `works`, `settings`), or `deps`, `agents`,
`release`. The description says what the commit does; the body says why.

```text
feat(downloads): retry failed items together
fix(importer): keep temporary files in the cache directory
chore(release): prepare v0.2.0
merge(mega): integrate the native Windows guard
```

`make commits-check` refuses any other subject, on every commit whose tree
holds the check, so older commits stay as they are. The optional `commit-msg`
hook refuses one before it is committed; the
[hook setting](#sensitive-data-check) turns it on.

### Merging Into Main

A branch reaches `main` as one squash commit, or through a merge commit when
its history is worth keeping. Judge the branch as a whole:

- **Keep the history** when every commit is a self-contained step that passes
  validation alone, and the steps are worth reading, reverting, or bisecting
  apart: a migration and then the behavior that needs it, or independent fixes
  delivered together. Use `git merge --no-ff`, with the subject
  `merge(<scope>): integrate <summary>`.
- **Squash** everything else: a single commit, one logical change, or commits
  that record how the work went, such as work in progress, review fixes, and
  reverts of the branch's own attempts. Use `git merge --squash`; the one
  commit describes the whole change and sums up its parts in the body.

Merges from `main` into the branch are no reason to keep a history. When only
some commits are steps of their own and the rest cannot be folded into them,
squash.

Before either merge, bring the branch up to date with `main` and validate it.
A squashed branch is not an ancestor of `main`: check that
`git diff main <branch>` is empty before deleting it. On GitHub, the title of a
squash or merge commit follows the same format.

## Releases

`.github/workflows/release.yml` runs when a tag such as `v0.1.0` is pushed. To
release:

1. Set `VERSION` to the version without the `v`, and write the release notes in
   `docs/history/<tag>.md`, for example `docs/history/v0.1.0.md`.
2. Get that commit onto `main`.
3. Tag it with `v` and the version, and push the tag.

The jobs run in this order, and a failed one stops the rest:

| Job | Does |
| --- | --- |
| Verify the tag | Refuses a tag that differs from `VERSION` or is not on `main`, missing release notes, and a missing `DOCKERHUB_TOKEN`. |
| CI | Every job of [Continuous Integration](#continuous-integration), on the tagged commit. |
| Image | For `linux/amd64` and `linux/arm64`, each on a runner of its own architecture: `make smoke`, then pushes the image by digest, without a tag. |
| Tag the image | Joins both platforms under the version tags. |
| Publish the GitHub release | Creates the release with the notes, or updates the one that exists. |

- The image goes to Docker Hub (`yexca/dltree`) and to the GitHub Container
  Registry (`ghcr.io/yexca/dltree`), tagged `X.Y.Z`, `X.Y`, and `latest`, with
  provenance and an SBOM.
- The pushed image is the one that passed the smoke test. A second build could
  hold another MEGAcmd, because the Dockerfile installs the current one.
- The repository secret `DOCKERHUB_TOKEN` is a Docker Hub access token of the
  repository owner that may read and write. The container registry and the
  release use the workflow's own token.
- Only `vX.Y.Z` tags release; a tag such as `v0.2.0-rc.1` does nothing.
- After a failure that a new attempt can fix, rerun the failed jobs. No tag of
  the image moves before both platforms have passed.

## Sensitive-Data Check

`scripts/check-sensitive.mjs` refuses real data in Git. It needs only Node and
Git. CI and the hook run the same script:

| Command | Checks |
| --- | --- |
| `make sensitive-check` | The script's own tests, then every file in the index: what the next commit holds, also when `.gitignore` was bypassed. |
| `make sensitive-check-history` | Every file version and commit message reachable from `HEAD`, so a file that a later commit deletes is found too. `REVS=--branches` checks all local branches. |

| Rule | Refuses |
| --- | --- |
| `workbook` | Excel and OpenDocument spreadsheets by name; any ZIP or OLE file by its first bytes |
| `database` | `.db`, `.sqlite`, and `.sqlite3` files with their `-wal`, `-shm`, and `-journal` files by name; the same formats by their first bytes |
| `env-secret` | `.env` files other than `.env.example`; `DLTREE_ADMIN_PASSWORD` or `DLTREE_INDEX_TOKEN` with a value, unless the value is a variable or starts with `example` |
| `mega-session` | `.megaCmd/`, `config/mega/`, and MEGAcmd's `session`, configuration, log, and cache files by name; a session string in any file |
| `mega-link` | A MEGA file or folder link, or a handle and key without the host. Accepted are links on `mega.example` and handles and keys that repeat one character (`AAAAAAAA`) or are one of the placeholders listed in the script, such as `HANDLE01` |

A finding names the file, the line, the rule, and in the history the commit.
It never shows the matched text, because CI logs may be public. The check does
not recognize real titles, circles, work codes, or email addresses, nor data
inside other archives, so review still has to.

The hooks in `.githooks/` are optional: `pre-commit` runs this check, and
`commit-msg` the one of the [commit format](#commit-format). Enable both once
per clone, for all its worktrees:

```bash
git config core.hooksPath .githooks
```

`git config --unset core.hooksPath` turns them off.

When the history check finds something real, treat it as leaked: revoke the
MEGA link, session, or password first. Deleting the file in a new commit
leaves it in the history, so remove the commit before it is pushed.

## MEGAcmd

`internal/mega` runs `mega-whoami`, `mega-df`, `mega-version`, `mega-login`,
`mega-logout`, `mega-get`, and `mega-transfers`. Each is a small script that calls
`mega-exec`, which talks to `mega-cmd-server` over a socket under
`/root/.megaCmd` and exits with the absolute value of MEGAcmd's error code.
What DLTree relies on (MEGAcmd 2.7.1; `observed` came from the image,
`source` from `src/megacmdexecuter.cpp`):

| Command | Output | Exit | Seen |
| --- | --- | --- | --- |
| first command | stderr `[Initiating MEGAcmd server in background. Log: /root/.megaCmd/megacmdserver.log]` | | observed |
| `mega-version` | `MEGAcmd version: 2.7.1.1: code 2070101` | 0 | observed |
| `mega-whoami`, `mega-df`, signed out | stderr `[<time> cmd ERR  Not logged in.]` | 57 | observed |
| `mega-whoami`, signed in | `Account e-mail: <email>` | 0 | source |
| `mega-df`, signed in | `USED STORAGE:` line with used bytes (12-character field; longer numbers are elided with `...`, so DLTree then uses the percentage) and `<pct>% of <total bytes>` | 0 | source |
| `mega-login`, wrong password or unknown address | `Login failed: invalid email or password` | 9 | observed |
| `mega-login`, unconfirmed account (`user@example.com` answers this) | `Login failed: unconfirmed account. Please confirm your account` | 13 | observed |
| `mega-login`, 2FA account without `--auth-code` | prompt `Enter the code generated by your authentication app:` on stdout; with empty stdin the login then fails | | source |
| `mega-login`, wrong 2FA code | `Login failed: incorrect authentication` | 7 | source |
| `mega-login`, signed in already | `Already logged in. Please log out first.` | 54 | source |
| `mega-logout`, signed in or out | `Logging out...` | 0 | observed |
| server unreachable | `Unable to connect to service: ...`, `Please ensure mega-cmd-server is running`, `MEGAcmd Server is not responding` | | source |
| `mega-get --help` | `get [-m] [-q] [--ignore-quota-warn] [--use-pcre] [--password=PASSWORD] exportedlink\|remotepath [localpath]`; a file whose destination exists with the same contents is not downloaded again, one with other contents gets a ` (NUM)` name | 0 | observed |
| `mega-transfers --help` | `transfers [-c TAG\|-a] \| [-r TAG\|-a] \| [-p TAG\|-a] [--only-downloads \| --only-uploads] [SHOWOPTIONS]`, with `--output-cols=`, `--col-separator=`, `--show-completed`, `--limit=N` | 0 | observed |
| `mega-get -- <link to nothing> <dir>` | stderr `[<time> cmd ERR  Failed to get public node: Not found]` | 9 | observed |
| `mega-get -- <link with a short key> <dir>` | `Failed to get public node: Invalid argument`, `The link provided might be incorrect: <url>` | 2 | observed |
| `mega-get`, a word that is not a link, signed out | `Not logged in.` (MEGAcmd reads it as a cloud path) | 57 | observed |
| `mega-get`, transfer quota used up | `Transfer not started. Transfer quota exceeded. ...` on stdout; a transfer already running waits instead and the client prints the notice on stderr | 17 | source |
| `mega-get`, success | `Download finished: <path>` | 0 | source |
| `mega-transfers`, nothing queued | one empty line | 0 | observed |
| `mega-transfers --only-downloads -c -a` | `Download transfers cancelled successfully.` | 0 | observed |
| `mega-transfers -c <unknown tag>` | `Could not find transfer with tag: <tag>` | 53 | observed |

DLTree calls `mega-login [--auth-code=NNNNNN] -- <email> <password>`: `--`
ends MEGAcmd's options, so a password that starts with `-` stays a password.
`mega-exec` joins its arguments into one line, wrapping those that contain a
space in double quotes without escaping, and the server splits the line
again. A password that starts with `"` or `'`, or contains both a space and a
`"`, would arrive changed, so DLTree refuses it; such an account signs in
through the interactive shell instead (`docker compose exec -it dltree
mega-cmd`, then `login <email>`, which prompts for the password).
Commands run with an empty stdin, a 60-second timeout, and at most 16 KiB of
each output stream kept, each in a process group of its own: the `mega-*`
script runs `mega-exec` as a child, so a timeout or cancel kills the group.
The test fixtures in `backend/internal/mega/testdata/` hold these outputs.

Downloads call `mega-get -- <url> <staging dir>` with no timeout (the
scheduler's stall check ends a stuck one) and keep the last 16 KiB of its
output, with the URL and the staging path removed before anything is stored
or logged. A URL MEGAcmd would not take as a public link never reaches it.
They call `mega-transfers --only-downloads --limit=100000
--output-cols=TAG,DESTINYPATH --col-separator=|` to find a transfer by
destination, and `-c <tag>` or `-c -a` to cancel. A staging directory is
`$DLTREE_DOWNLOADS_DIR/.dltree-partial/<item id>`, so the only character
MEGAcmd's quoting cannot carry is a `"` in `DLTREE_DOWNLOADS_DIR`; downloads
are unavailable then. [Downloads](downloads.md#megacmd-facts-to-confirm)
lists the facts these rest on and the ones a real link must still settle.

### Native Windows

MEGA works only in the Docker image or on Linux. When `dltree` itself runs on
Windows (local development; Docker Desktop is not this case), it runs no
`mega-*` command at all, whether or not MEGAcmd is installed. There the
commands are `.bat` files, so `cmd.exe` runs them and interprets characters
such as `&` and `>` in their arguments, and a link from a workbook or a MEGA
password could run any command. `internal/mega` refuses where it looks a
command up, which every command goes through.

The server starts, and imports, browsing, settings, and the Work Index API
work. MegaStatus has `installed: false`, every command `null`, and the reason
in `message`; sign-in and sign-out answer `503 mega_unavailable` with it; and
downloads are [unavailable](downloads.md#unavailable).

### Fake MEGAcmd

`backend/internal/mega/testdata/fake-megacmd/` holds bash `mega-*` scripts
that stand in for MEGAcmd without a network: a link names the file size and
what goes wrong (`size-50000000-slow`, `gone`, `quota`, ...), transfers
outlive their `mega-get` clients, and `mega-transfers` lists and cancels them.
Login and status answer with MEGAcmd's texts, and a password names the
failure (`wrongpassword`, `unconfirmed...`, `mfa-...`). Every `internal/mega`
test that runs a command uses it, and is skipped on Windows; there, tests put
`mega-*.bat` files in `PATH` and check that none runs. Its README describes it.
To run the image against it:

```bash
docker run --rm -p 127.0.0.1:7648:7648 \
  -v "$PWD/backend/internal/mega/testdata/fake-megacmd:/fake-megacmd:ro" \
  -e DLTREE_MEGACMD_DIR=/fake-megacmd dltree:local
```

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
      DLTREE_ALLOWED_HOSTS: ${DLTREE_ALLOWED_HOSTS:-}
      DLTREE_INDEX_TOKEN: ${DLTREE_INDEX_TOKEN:-}
      DLTREE_SESSION_COOKIE_SECURE: ${DLTREE_SESSION_COOKIE_SECURE:-false}
      DLTREE_UPLOAD_MAX_MB: ${DLTREE_UPLOAD_MAX_MB:-512}
    volumes:
      - ./config:/config
      - ./config/mega:/root/.megaCmd
      - ./cache:/cache
      - ${DLTREE_DOWNLOADS_HOST_DIR:-./downloads}:/downloads
    security_opt:
      - no-new-privileges:true
    stop_grace_period: 30s
```

- `./config` holds the database and, under `mega/`, the MEGAcmd session, which
  gives access to the MEGA account without the password. Protect it like a
  credential.
- `./cache` holds uploads and the temporary files of a running import: the
  unzipped workbook, up to 2 GiB, and its rows. One DLTree uses it at a time.
- On Docker Desktop for Windows, a bind mount from a Windows folder is far
  slower than a named volume: a 100,000-row import takes about 15 seconds on a
  named volume and over two minutes on the bind mount. There, use named volumes
  for `/config`, `/root/.megaCmd`, and `/cache` (copy files in and out with
  `docker cp`), or keep the project inside the WSL 2 file system.
- `/downloads` receives the downloaded files, under the folder template, plus
  the `.dltree-partial/` staging directory, which must stay on the same file
  system so a finished file moves by rename. `DLTREE_DOWNLOADS_HOST_DIR`
  points it at the library folder on the host. It stays a bind mount even on
  Docker Desktop for Windows, because the files are meant for the host. Files
  are written as root.
- `.env.example` lists the variables above with comments.
- `DLTREE_IMAGE=yexca/dltree:latest` or `ghcr.io/yexca/dltree:latest` runs a
  [released](#releases) image instead of a local build; `docker compose pull`
  fetches it.

### Opening The Web UI By Name

`http://localhost:7648` and any IP address work as they are. Under a DNS name
(a LAN name such as `nas.example`, or a reverse proxy's name) the page loads,
but every request it makes is refused with `403 host_not_allowed` until one of
these is set:

- `DLTREE_ADMIN_PASSWORD`, which allows every name. Prefer it whenever anyone
  else can reach the port.
- `DLTREE_ALLOWED_HOSTS=nas.example`, for a setup that stays without a password,
  for example behind a reverse proxy that signs users in itself. Separate
  several names with commas.

A reverse proxy must forward the browser's `Host` header unchanged, because
writes also compare it with `Origin`. `X-Forwarded-Host` is not read. The
[Security Model](overview.md#security-model) gives the reason for the check.

### Reaching DLTree From Kikoto

The Work Index API answers under any host name, so neither variable above is
needed for the name in Kikoto's base URL.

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
   `DLTREE_CACHE_DIR/uploads`; delete leftover uploads. Create
   `DLTREE_DOWNLOADS_DIR`; a failure only makes downloads
   [unavailable](downloads.md#unavailable).
2. Open the database and apply pending migrations.
3. Mark imports whose process ended `failed` with `interrupted` and delete the
   temporary files they left, unless an import is running
   ([Import Lock](data-model.md#import-lock)); read the
   [voice actor credits file](data-model.md#voice-actor-credits-file), then
   bring stored [voice actors](data-model.md#voice-actors) in line with the
   split rule.
4. Delete expired admin sessions.
5. Prepare downloads as in [Restart](downloads.md#restart): running items back
   to `queued`, empty `.dltree-partial/`, cancel MEGAcmd's download transfers
   (best effort, in the background, so a slow MEGAcmd never delays listening).
   The scheduler starts once that is done.
6. Listen. On `SIGTERM`, stop accepting requests, cancel a running import (it
   rolls back and ends `failed` with `canceled`), stop running download items
   back to `queued`, and exit within 20 seconds.

## CLI In The Container

```bash
docker compose exec dltree dltree import /cache/example-workbook.xlsx
docker compose exec dltree dltree import --no-full-sync /cache/old-dltree.sqlite3
docker compose exec dltree mega-whoami
```

`dltree import` flags: `--no-full-sync`, `--allow-large-removal`. It prints
progress on stderr and the result summary on stdout, and exits non-zero when
the import fails. A killed import changes nothing and does not block the next
one.
