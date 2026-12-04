# v2 Task Breakdown

v2 adds [Downloads](downloads.md). Three tasks run in parallel, each in its
own worktree and branch from `main`, then merge for integration. The rules of
[v1](tasks.md) hold: own your paths, touch others only when unavoidable and
say so in the report, synthetic fixtures only, signed commits, never push. If
a spec is wrong or silent, choose the simplest reading, fix the spec page in
the same branch, and report it.

The contract between the tasks is the spec pages plus the two Go interfaces
below. D2 builds against a fake MEGAcmd, D3 against the dev mock, so no task
waits for another.

## Interfaces

`internal/mega` (D1) adds:

```go
// GetProblem classifies a mega-get run that did not succeed.
type GetProblem string

const (
	GetOK              GetProblem = ""
	GetQuota           GetProblem = "quota"            // transfer quota exceeded
	GetUnavailable     GetProblem = "unavailable"      // MEGAcmd missing or its server not answering
	GetLinkUnavailable GetProblem = "link_unavailable" // removed link, wrong key, malformed link
	GetFailed          GetProblem = "failed"           // any other non-zero exit
)

type GetResult struct {
	ExitCode int
	Problem  GetProblem
	Message  string // MEGAcmd's output, URL and key removed, at most 16 KiB
}

// Get runs `mega-get <url> <dir>` and blocks until it exits. Canceling ctx
// ends the client process and returns ctx.Err(); it does not cancel the
// server-side transfer (CancelDownloadTo does).
func (c *Client) Get(ctx context.Context, url, dir string) (GetResult, error)

// CancelDownloadTo cancels the download transfer whose destination is dir
// (or is inside it). No such transfer is not an error.
func (c *Client) CancelDownloadTo(ctx context.Context, dir string) error

// CancelAllDownloads runs `mega-transfers --only-downloads -c -a`.
func (c *Client) CancelAllDownloads(ctx context.Context) error
```

and `Config.BeforeLogout func(context.Context) error`: the logout route calls
it before `mega-logout`; an error is logged and the logout goes on.
`Status.Commands` gains `get` and `transfers`.

`internal/downloads` (D2) defines its own interface with the same three
methods over its own result type, and `cmd/dltree/serve.go` adapts
`*mega.Client` to it; `downloads` never imports `mega`.

## D1 MEGA Transfers and Deployment

Owns: `backend/internal/mega/**`, `Dockerfile`, `.dockerignore`,
`docker-compose.yml`, `.env.example`, the `docker-*` and `smoke` targets in
`Makefile`, [Deployment](deployment.md), and the
[MEGAcmd Facts To Confirm](downloads.md#megacmd-facts-to-confirm) section.

- Implement the interface above: argument lists, no shell, no timeout for
  `Get` (only ctx), the last 16 KiB of output kept, the URL and its key
  removed from every string before it is returned or logged (match the whole
  URL, the part after `#`, and the part after the last `/`).
- Classify `Get` results from MEGAcmd's texts and exit codes. Learn them from
  the image with made-up links only (a malformed link; a well-formed
  `https://mega.nz/file/...#...` link to nothing), from `mega-transfers` with
  nothing queued (its header and columns with `--output-cols` and
  `--col-separator`), and from MEGAcmd's source for what needs a real file
  (quota, progress, killed clients, restarts). Never sign in, never download a
  real file. Keep observed outputs as fixtures and update the facts list with
  `observed` or `source` beside each item.
- Fake MEGAcmd for everyone: `backend/internal/mega/testdata/fake-megacmd/`
  with `mega-*` scripts that work with `DLTREE_MEGACMD_DIR`. Its `mega-get`
  writes a file of the size named in the URL (for example
  `https://mega.example/file/size-50000000-slow#k`) to the destination in
  steps, through a temporary name, and fails on URLs containing `quota`,
  `gone`, or `fail` with the texts the real one prints. Its `mega-transfers`
  lists and cancels what its `mega-get` runs. D2's tests and the integration
  run use it.
- Image: `/downloads`, `DLTREE_DOWNLOADS_DIR`; compose and `.env.example`
  with `DLTREE_DOWNLOADS_HOST_DIR`; `make smoke` with tmpfs `/downloads` and
  the queue check (it passes once D2 merges; until then show the rest
  passes).

Done when tests cover each `GetProblem` from fixtures, redaction (no URL or
key in any returned or logged string), ctx cancel ending the client, finding
and canceling a transfer by destination, `CancelAllDownloads`, and
`BeforeLogout` order and error handling, all through fake scripts.

## D2 Downloads Backend

Owns: `backend/internal/downloads/**`, `backend/migrations/0002_downloads.sql`,
and the download parts of `backend/internal/importer/**`,
`backend/internal/works/**`, `backend/internal/httpapi/**`,
`backend/internal/jobs/settings.go`, `backend/internal/config/**`,
`backend/cmd/dltree/serve.go`, and the `dev-backend` target in `Makefile`
(add `DLTREE_DOWNLOADS_DIR`).

- Migration `0002_downloads.sql` per [Data Model](data-model.md); never edit
  `0001`.
- `internal/downloads`: requests, the folder template (validation, rendering,
  preview), disk space (`statfs` on Linux and macOS, `GetDiskFreeSpaceExW`
  through `syscall` on Windows, behind a function tests replace), the
  scheduler, queue control, restart, shutdown, all per [Downloads](downloads.md).
  Inject the clock and the sampling interval so stall and progress tests run
  in milliseconds.
- Importer: carry `downloaded_at` over on a link-set change, recompute
  `downloaded_link_count`, and the legacy `downloads` mapping.
- Works: `download` filter, `downloadedLinkCount`, `downloadActive`, link
  `downloadedAt` and `activeDownload`, overview `links.downloaded` and
  `downloads`.
- Admin API: every route under [Downloads](admin-api.md#downloads), the
  settings sections, `409 import_running` on queue writes during an import.
  Wire `mega.Config.BeforeLogout` to the queue in `serve.go`.

Done when tests cover: each template rule and a traversal attempt per
variable; default and chosen link selection, skipped reasons, atomic `400`,
the `507` arithmetic; scheduler order, concurrency (and a live change), pause
and resume, each auto-pause with the item back in `queued`, `link_removed`,
`stalled`, cancel of a queued and a running item (the transfer is canceled by
destination), retry, the three move-into-place cases, staging removed after
every outcome, completion marking every row with the URL without moving
`updated_at` or `changed_revision`, restart recovery, shutdown returning
running items to `queued`; importer carry-over and legacy marks; the works
filter on 100,000 works under 150 ms (skipped under `-short`); every route's
success and main errors. One test drives the scheduler end to end with D1's
fake `mega-*` scripts, once they exist on `main`; until then, a Go fake.

## D3 Frontend

Owns: `frontend/**`.

- Build the v2 parts of [Web UI](web-ui.md) against [Admin API](admin-api.md):
  the Downloads destination and its sidebar count, Overview card, Works
  download filter, selection and request dialog, drawer files with
  checkboxes, state, and download, the Downloads and Download detail pages,
  Settings Downloads card, and the MEGA sign-out dialog note.
- Extend the `VITE_MOCK=1` mock: a queue that advances items (some fail,
  one pauses for quota), `507` and `503` cases, works in every download
  state, and folder previews that apply the template rules closely enough to
  show validation messages.
- Check every new page with the mock, light and dark, at desktop width and at
  390px.

Done when `make frontend-check` and `make frontend-build` pass, the tests in
[Code Organization](web-ui.md#code-organization) exist, and the report lists
any shape the UI needed that the spec lacks.

## Integration (after merges)

On `main`, by the PM session: merge D1, D2, D3; `make check`,
`make docker-build`, `make smoke`. Run the image with `DLTREE_MEGACMD_DIR`
pointing at the fake MEGAcmd and walk every page in the browser: queue a
batch of 200 works, change concurrency while it runs, pause, resume, cancel,
retry, fill the disk check by raising the minimum free space, restart the
container mid-download, and import a workbook that rewrites a downloaded
work's link set. Then the user downloads a real public link, cancels one
mid-transfer, and restarts mid-transfer, which settles the remaining
[facts](downloads.md#megacmd-facts-to-confirm).
