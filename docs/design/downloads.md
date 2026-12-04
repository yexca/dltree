# Downloads

DLTree downloads a work's MEGA links into `DLTREE_DOWNLOADS_DIR` with
`mega-get`, through a queue that lives in SQLite and survives restarts. The
tables are in [Data Model](data-model.md#downloads-and-download_items), the
routes in [Admin API](admin-api.md#downloads), the pages in
[Web UI](web-ui.md#downloads).

## Terms

- A **download** is one request for one work: the links chosen, the folder
  they go to, and the result. Requesting ten works makes ten downloads.
- An **item** is one link of a download, fetched by one `mega-get` run.
- The **queue** is every `queued` item, ordered by download id and then by
  item position. Items run in that order; up to `download.concurrency` run at
  once.

## Requesting

`POST /api/downloads` names works and, per work, either chosen links or
none (meaning "every active link not yet downloaded"). In one write
transaction, for each work:

1. Resolve the links. Chosen links must be active links of that work, or the
   whole request is `400` and nothing is queued. Chosen links may include
   downloaded ones (a re-download); the default selection leaves them out.
2. Leave out links that are already in a `queued` or `running` item.
3. With nothing left, report the work in `skipped` and queue nothing for it:
   `no_links` when it has no active links, else `already_queued` when step 2
   left any out, else `already_downloaded`.
4. Otherwise insert one `downloads` row with the rendered folder and one
   `download_items` row per link, in the work's link order, with the link's
   file name and size copied.

Before the transaction, the space check runs on the whole request: with
`free` the free bytes of the downloads file system, `pending` the bytes still
to come for every `queued` and `running` item (a running item counts its size
minus its staged bytes), and `new` the request's bytes, the request is refused
with `507 insufficient_storage` when `free - pending - new < minFree`. The
message gives the three sizes in readable units, never a path.

The folder is rendered from `download.folder_template` when the download is
created and stored on the row, so a later template change never moves a
download that is queued or running.

## Folder Template

A template is a relative path whose segments are separated by `/` (`\` counts
as `/`). Default: `{code}`.

| Variable | Value |
| --- | --- |
| `{code}` | The work code. |
| `{title}` | Title; the code when empty. |
| `{circle}` | Circle. |
| `{voice_actor}` | First voice actor. |
| `{work_type}` | Work type. |
| `{sale_date}` | `sale_date` as stored (`YYYY-MM-DD` for parsed dates). |
| `{sale_year}` | The first four characters of `sale_date` when they are digits. |

Validation (on save and on preview; `400 invalid_request` names the
problem): 1 to 200 characters; not absolute (no leading `/`, no drive letter
such as `C:`); no empty segment; no segment that is `.` or `..`; every `{...}`
is a variable above; no other `{` or `}`.

Rendering, per segment:

1. Replace each variable with its value. In a value, `/` and `\` become a
   space, so a value never adds a segment.
2. Collapse runs of white space (tabs and line breaks included) to one space;
   replace other control characters and `< > : " | ? *` with `_`; trim spaces
   and dots at both ends.
3. An empty value renders as `unknown`; a segment that ends up empty becomes
   `unknown`.
4. A segment whose name, before any extension and in any case, is `CON`,
   `PRN`, `AUX`, `NUL`, `COM1`-`COM9`, or `LPT1`-`LPT9` gets `_` after that
   name, before any extension (`con` becomes `con_`, `NUL.txt` becomes
   `NUL_.txt`), because Windows ignores the extension of a device name.
5. Cut the segment to 200 bytes at a UTF-8 boundary, then trim again.

The rules keep folders valid on Linux and on Windows file systems that a
download directory may live on.

## Running An Item

The scheduler (`internal/downloads`) starts the next queued item while the
queue is not paused and fewer than `download.concurrency` items run.

1. If the item's link is no longer active (a later import replaced the link
   set), the item fails with `link_removed`.
2. Space check for this item: `free - running_pending - size < minFree`,
   where `running_pending` covers the items already running. If it fails, the
   item stays `queued` and the queue pauses with reason `disk_space`.
3. Mark the item `running`, add one to `attempts`, set `started_at`; set the
   download `running` and its `started_at` if unset.
4. Create an empty staging directory
   `$DLTREE_DOWNLOADS_DIR/.dltree-partial/<item id>/` and run
   `mega-get <url> <staging dir>` (blocking, no `-q`). Each item has its own
   staging directory, so a running transfer is found by its destination, a
   half-written file never lands in the work's folder, and MEGAcmd's
   argument quoting never sees the template's characters.
5. While it runs, the item's `doneBytes` is the size of the files under its
   staging directory, sampled at most once a second and capped at the item's
   size. Progress is kept in memory only.
6. When `mega-get` ends, the result decides the item:

| Result | Item | Queue |
| --- | --- | --- |
| Exit 0 and the staging directory holds an entry | Move it into place (below); `completed` | |
| Exit 0 and the staging directory is empty | `failed`, `mega_failed` | |
| Transfer quota exceeded | back to `queued` | pauses, `mega_quota` |
| MEGAcmd missing or its server not answering, or the client cannot start | back to `queued` | pauses, `mega_unavailable` |
| Link gone, wrong key, or not a MEGA link | `failed`, `link_unavailable` | |
| Any other non-zero exit | `failed`, `mega_failed` | |
| No staged bytes added for 15 minutes | stop it; `failed`, `stalled` | |
| Canceled by the administrator | stop it; `canceled` | |
| Server shutting down | stop it; back to `queued` | |

"Stop it" means: end the `mega-get` client, then cancel the server-side
transfer, because MEGAcmd's server keeps a transfer running when its client
goes away. The transfer is the one whose destination is the item's staging
directory (`mega-transfers --only-downloads`, then `-c <tag>`). Every
outcome deletes the staging directory.

An item's `message` is the last 1,000 characters of MEGAcmd's text, with the
URL and its key removed (by `internal/mega`) and the downloads directory
removed (by `internal/downloads`), so it never carries a path. A completed
item keeps no message except `already present`; an item sent back to
`queued` by a quota or an unreachable MEGAcmd keeps its exit code and message
until it starts again.

### Moving Into Place

The work's folder is `$DLTREE_DOWNLOADS_DIR/<folder>`, created as needed. Each
top-level entry in the staging directory (normally one file) moves there by
rename (the staging directory is on the same file system):

- No entry of that name: rename.
- A file of that name and the same size: keep it, delete the staged copy, and
  set the item's `message` to `already present`.
- Otherwise: rename to `<stem> (<n>)<ext>` with the smallest free `n` from 1,
  as MEGAcmd itself does.

### Completion

A completed item sets `downloaded_at` on every link row of the work with the
same URL (active or not, so a later import that rewrites the link set keeps
the mark) and recomputes `works.downloaded_link_count`. Neither touches
`updated_at` or `changed_revision`: downloads are invisible to the Work Index
API.

A download's status follows its items after every change:

| Items | Download `status` |
| --- | --- |
| all `queued` | `queued` |
| any `running`, or some finished and some `queued` | `running` |
| all `completed` | `completed` |
| none active, any `failed` | `failed` (`finished_at` set) |
| none active, none `failed`, any `canceled` | `canceled` (`finished_at` set) |

## Queue Control

- Pause stops new items from starting; running items finish. The queue is
  paused with a reason: `manual`, `disk_space`, `mega_quota`,
  `mega_unavailable`, or `mega_signed_out`. Pause state is in `settings`, so it
  survives a restart.
- Resume clears the pause. It is the only way out of any pause; quotas and
  disks do not clear on a timer DLTree can see.
- Cancel (a download): its queued items become `canceled`; its running items
  stop and become `canceled`.
- Retry (a download): its `failed` and `canceled` items go back to `queued`
  with their exit code, error code, message, and `finished_at` cleared (the
  space check of [Requesting](#requesting) applies), and the download is
  `queued` or `running` again with `finished_at` cleared.
- Signing out of MEGA pauses the queue with `mega_signed_out` and stops
  running items back to `queued` before `mega-logout` runs.
- Changing `download.concurrency` applies at once: a lower value lets running
  items finish and starts no more until the count is below it.

## Restart

On start, before the scheduler runs (see [Startup](deployment.md#startup)):

1. Every `running` item goes back to `queued`, and its download's status is
   recomputed.
2. `.dltree-partial/` is emptied.
3. `mega-transfers --only-downloads -c -a` cancels every download transfer
   MEGAcmd's server holds, best effort, so a transfer MEGAcmd resumes on its
   own never races the one DLTree starts again. DLTree treats MEGAcmd's
   download transfers as its own; a download started by hand in `mega-cmd`
   inside the container is canceled too.

On `SIGTERM` the scheduler stops starting items and stops running ones back to
`queued`, within the shutdown's 20 seconds. Partial data is lost: a resumed
item downloads its file again from the start.

## Unavailable

Downloads are unavailable (`503 downloads_unavailable` on requests, retries,
and resumes, and `available: false` in the queue status) when
`DLTREE_DOWNLOADS_DIR` cannot be created or written, contains a `"` (MEGAcmd's
argument passing would change it; see [Deployment](deployment.md#megacmd)),
or `mega-get` does not resolve. The queue keeps its items; the reason goes in
the queue status `message`.

## While An Import Runs

An import holds the database writer for up to a minute. Admin requests that
write to the queue (request, cancel, retry, pause, resume) answer
`409 import_running` instead of waiting. The scheduler's own writes wait for
the writer; `mega-get` runs outside any transaction.

## MEGAcmd Facts To Confirm

The rules above rest on these; the [v2 tasks](tasks-v2.md) confirm them in the
image (by reading MEGAcmd's source where a real link is needed) and correct
this page where they differ:

- Killing a blocking `mega-get` client leaves its transfer running in the
  server; `mega-transfers --only-downloads --output-cols=TAG,DESTINYPATH
  --col-separator=<sep>` lists it with the staging directory as destination;
  `-c <tag>` cancels it.
- The file being written grows in the destination directory (under a
  temporary name) as data arrives, so staged bytes measure progress. If it is
  preallocated instead, progress and the stall check use the `PROGRESS` column
  of `mega-transfers`.
- Exit codes and messages for: success, quota exceeded, a removed link, a
  wrong key, a malformed link, and an unreachable server.
- Several blocking `mega-get` runs proceed in parallel, and `mega-whoami`
  answers while they run.
- A public link downloads without a MEGA sign-in. DLTree does not require one;
  a signed-in account brings its own transfer quota.
- Whether `mega-logout` cancels running transfers.
