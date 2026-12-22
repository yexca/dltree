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
none (meaning "every active link not yet downloaded that is not a `.par2`
file"). In one write transaction, for each work:

1. Resolve the links. Chosen links must be active links of that work, or the
   whole request is `400` and nothing is queued. Chosen links may include
   downloaded ones (a re-download) and `.par2` files; the default selection
   leaves both out (`.par2` files are the links with
   [`is_par2`](data-model.md#download_links) set).
2. Leave out links that are already in a `queued` or `running` item.
3. With nothing left, report the work in `skipped` and queue nothing for it:
   `no_links` when it has no active links (for the default selection, none
   that is not a `.par2` file), else `already_queued` when step 2 left any
   out, else `already_downloaded`.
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
   `mega-get -- <url> <staging dir>` (blocking, no `-q`). Each item has its own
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
directory (`mega-transfers --only-downloads --limit=100000
--output-cols=TAG,DESTINYPATH --col-separator=|`, then `-c <tag>`; without
`--limit` MEGAcmd lists only ten transfers). Every outcome deletes the staging
directory.

A transfer that runs into the transfer quota does not end `mega-get`: the SDK
keeps it waiting until the quota comes back, which takes hours, and MEGAcmd
prints its `Transfer quota exceeded.` notice. `mega.Client.Get` watches the
output for that notice, ends the client, cancels the transfer, and reports
the quota, so the item goes back to `queued` instead of running into the stall
check. A `mega-get` started during the wait exits 17 at once.

An item's `message` is the last 1,000 characters of MEGAcmd's text, with the
URL and its key and progress bars removed (by `internal/mega`, where a file in
the staging directory keeps only its name) and the downloads directory removed
(by `internal/downloads`), so it never carries a path. A completed item keeps
no message except `already present`; an item sent back to `queued` by a quota
or an unreachable MEGAcmd keeps its exit code and message until it starts
again.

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

A download's status follows its items after every change, and its
`finished_at` is the latest one of its items:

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
  `queued` or `running` again with `finished_at` cleared. A download that had
  finished also has `started_at` cleared: its next start begins a new run, so
  its duration never includes the time before the retry.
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
the server runs on [native Windows](deployment.md#native-windows), or
`mega-get` does not resolve. The queue keeps its items; the reason goes in the
queue status `message`.

## While An Import Runs

An import holds the database writer while it applies its rows: seconds for a
large workbook, a minute or more on a slow disk. Admin requests that
write to the queue (request, cancel, retry, pause, resume) answer
`409 import_running` for as long as an import runs, instead of waiting. The
scheduler's own writes wait for the writer as long as it takes, whether the
import runs in the server or in another process (`dltree import`); `mega-get`
runs outside any transaction. Until the writer is free:

- An item that is about to start stays `queued`.
- An item whose `mega-get` has ended stays `running` and still counts towards
  `download.concurrency`. Its outcome is kept in memory, and once recorded its
  `finished_at` and the links' `downloaded_at` say when the run ended.
- A pause the scheduler decides on (`disk_space`, `mega_quota`,
  `mega_unavailable`) holds at once and is stored later. A resume or another
  pause that comes in between is what gets stored.

An outcome or such a pause that cannot be written for another reason, such as
a full disk, is tried again every 5 seconds until it can. A shutdown gives
these writes 5 more seconds. An item that is still not recorded then goes back
to `queued` as in [Restart](#restart): its file is downloaded again and found
`already present`, and a pause that was not stored comes back when the item
meets the same problem.

## MEGAcmd Facts To Confirm

The rules above rest on these facts about MEGAcmd 2.7.1. `observed` ones were
seen in the image with made-up links (never signed in, never downloading a
real file); `source` ones come from MEGAcmd's source at tag `2.7.1_Linux`
(`src/megacmdexecuter.cpp`, `src/listeners.cpp`,
`src/client/megacmdclient.cpp`, `src/megacmdcommonutils.cpp`) and the SDK it
pins (`src/megaapi_impl.cpp`, `src/transferslot.cpp`, `src/megaclient.cpp`).
The outputs are fixtures in `backend/internal/mega/testdata/`.

- `observed`: `mega-get -- <url> <dir>` takes `--` as the end of options and
  then the link and the directory; without it a link that starts with `-` is
  read as a flag (exit 51).
- `observed`: a well-formed link to nothing (`https://mega.nz/file/<8>#<43>`,
  an old-style `#!` link, a link without a key, a malformed handle) answers
  `Failed to get public node: Not found`, exit 9; a folder link to nothing
  answers `Failed to access folder link <url>: Not found`, exit 9, with the
  URL in the text. A key of the wrong length answers `Failed to get public
  node: Invalid argument` and `The link provided might be incorrect: <url>`,
  exit 2.
- `observed`: a word MEGAcmd does not take for a link (it must start with
  `http` and hold `#`, `/file/`, or `/folder/`) is a path in the account's
  cloud drive: signed out it answers `Not logged in.`, exit 57; signed in it
  would download from the account. `Get` refuses such a URL as
  `link_unavailable` without running anything.
- `observed`: a destination whose parent does not exist answers
  `<parent>/ is not a valid Download Folder`, exit 55.
- `observed`: with nothing queued, `mega-transfers` (with or without
  `--only-downloads`, `--output-cols`, `--col-separator`, `--limit`) prints
  one empty line, exit 0. `-c -a --only-downloads` prints
  `Download transfers cancelled successfully.`, exit 0; `-c <unknown tag>`
  prints `Could not find transfer with tag: <tag>`, exit 53.
- `source`: listing with `--col-separator` prints a header line of the chosen
  columns, then one row per transfer; `DESTINYPATH` is the destination
  directory plus the file name. At most `--limit` transfers are listed
  (default 10, then ` ...  Showing first N transfers ...`), and a
  `DOWNLOADS ARE PAUSED` line may come first. `-c <tag>` prints
  `Transfer <tag> cancelled successfully.`.
- `source`: killing a blocking `mega-get` client leaves its transfer running:
  the server's command thread waits for the transfer, and only `mega-cat`
  cancels on a client that went away. Each `mega-*` command is a bash script
  that runs `mega-exec` as a child, so DLTree kills the script's whole process
  group; `mega-exec` starts the server with `setsid`, so the server is never
  in that group.
- `source`: a client killed while MEGAcmd still resolves the link (before the
  transfer starts) leaves the server to start the transfer afterwards, when
  `CancelDownloadTo` may already have found nothing. The staging directory is
  gone by then. Open: whether the SDK then fails the transfer or recreates the
  directory; integration should cancel a transfer in its first second.
- `source`: the SDK downloads to `<destination>/.getxfer.<pid>.<n>.mega` and
  renames it at the end. It is not preallocated: chunks are written at their
  offsets as they arrive, so the file grows (its size can run ahead of the
  bytes received by the chunks in flight). Staged bytes measure progress.
- `source`: exit codes are the absolute value of the SDK or MEGAcmd error
  code: success 0 (`Download finished: <path>` on stdout, progress bars on
  stderr); quota 17; removed link 9; taken-down link 16 (or 6 with
  `Failed to get public node`); missing key 13 with `The key is missing or
  wrong`; wrong key `Key not valid <url>`, then the whole file downloads and
  fails with 14 (`Invalid key/Decryption error`); a transfer canceled under a
  waiting client 13 with `Download failed. error code: Incomplete`; a
  temporary API error such as 3 (`Request failed, retrying`) is not about the
  link. An unreachable server prints `Unable to connect to service` or
  `Please ensure mega-cmd-server is running`.
- `source`: transfer quota. A `mega-get` started while the SDK waits for quota
  prints `Transfer not started. Transfer quota exceeded. ...` on stdout and
  exits 17. A running transfer that hits the quota does not end its
  `mega-get`: the SDK retries it after the wait, the server broadcasts the
  `Transfer quota exceeded.` notice, and the client prints it on stderr in a
  box and keeps waiting (see [Running An Item](#running-an-item)).
- `source`: the server runs each command in a thread of its own, so several
  blocking `mega-get` runs proceed in parallel and `mega-whoami` answers while
  they run.
- `source`: a file link downloads with the server's own API object whether or
  not it is signed in; a signed-in account brings its own transfer quota.
- `source`: `mega-logout` tears down the SDK's transfer queues
  (`locallogout`, `freeq`), which ends every transfer. What a blocking
  `mega-get` reports then is not clear from the source; DLTree stops its items
  before `mega-logout` (`Config.BeforeLogout`), so it does not depend on it.
- `source`: the SDK keeps a transfer cache (`transfers_*` in `~/.megaCmd`)
  and resumes cached transfers when the server starts again. DLTree cancels
  every download transfer on start (see [Restart](#restart)) whether or not
  any resumed.

Open, to settle with a real public link during integration: a full download
(exit 0, the file in the staging directory, the `.getxfer` file growing);
canceling mid-transfer (the client killed, the transfer listed under the
staging directory, `-c <tag>` removing it and its partial file); a container
restart mid-transfer (whether MEGAcmd resumes it before DLTree's cancel);
the quota notice, which needs an exhausted quota.
