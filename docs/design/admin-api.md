# Admin API

The JSON API behind the web UI, under `/api/`. The frontend and the server are
built against this page; change it first when a shape must change.

## Conventions

- JSON bodies in UTF-8, field names in camelCase, times RFC 3339 UTC.
  Absent values are `null`, never omitted.
- Errors: `{ "error": { "code": "...", "message": "..." } }`. `message` is
  readable English for the UI and never contains paths, tokens, or passwords.
- Paged lists take `page` (1-based, default 1) and `pageSize` (default 50, 1 to
  200) and return `{ "items": [...], "total": n, "page": p, "pageSize": s }`.
- While `DLTREE_ADMIN_PASSWORD` is empty, every request, reads included, must
  name `localhost`, a name under `.localhost`, an IP address, or a name in
  `DLTREE_ALLOWED_HOSTS` in its `Host` header, with or without a port.
  Otherwise `403 host_not_allowed`; its `message` names the two variables and
  does not repeat the header. See the
  [Security Model](overview.md#security-model).
- Every mutating request (any method but `GET`, `HEAD`, `OPTIONS`) must send
  `X-DLTree-Request: 1`. A present `Origin` header must match the request host.
  Otherwise `403 forbidden`.
- With `DLTREE_ADMIN_PASSWORD` set, every `/api/*` route except
  `GET /api/session` and `POST /api/session` needs a valid session cookie;
  otherwise `401 unauthorized`. The CSRF check runs before the session check,
  so a mutating request without the header is `403` even when signed out.
- An unknown `/api/*` path, or a known path with another method, is
  `404 not_found`.
- `GET /healthz` (outside `/api`, never authenticated) returns `200 ok` once the
  database is open; Docker uses it.
- Every response carries `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: same-origin`, `X-Frame-Options: DENY`, and the
  `Content-Security-Policy` of the web UI.
- The web UI: `GET` of a file in `DLTREE_STATIC_DIR` serves it
  (`/assets/*` with `Cache-Control: public, max-age=31536000, immutable`,
  others `no-cache`); any other `GET` outside `/api/`, `/work-index/v1/`, and
  `/healthz` serves `index.html` (`no-cache`), except a missing `/assets/*`
  file, which is `404` so a stale hashed asset never turns into HTML.

Common error codes: `invalid_request` (400), `unauthorized` (401),
`forbidden` (403), `host_not_allowed` (403), `not_found` (404),
`import_running` (409), `payload_too_large` (413), `unsupported_file` (415),
`rate_limited` (429, with `Retry-After`), `internal` (500),
`downloads_unavailable` (503), `insufficient_storage` (507). MEGA routes add
their own, listed there.

## Session

### `GET /api/session`

```json
{ "authRequired": true, "authenticated": false, "version": "0.1.0" }
```

With no password configured, `authenticated` is always `true`.

### `POST /api/session`

Body `{ "password": "..." }`. `204` with `Set-Cookie: dltree_session=...`;
`401 unauthorized` on a wrong password; `429 rate_limited` after 5 failures a
minute from one address (the connection's address; forwarded headers are not
trusted), even for the right password. A successful sign-in clears the
address's failures. When no password is configured: `204`, no cookie.

The cookie lasts 30 days. A request more than an hour after the session was
last seen extends it, and the response sends the cookie again with the new
`Max-Age`.

### `DELETE /api/session`

`204`; deletes the session row and clears the cookie.

## Overview

### `GET /api/overview`

```json
{
  "works": { "active": 12345, "removed": 12 },
  "links": { "active": 34567, "activeBytes": 98765432109876, "par2": 210, "downloaded": 1234 },
  "index": { "revision": 42, "entryCount": 12345, "updatedAt": "2026-01-01T00:00:00Z" },
  "lastImport": null,
  "workIndex": { "tokenRequired": true, "tokenCount": 1, "envToken": false },
  "downloads": { "running": 1, "queued": 4, "paused": false, "pauseReason": null }
}
```

`lastImport` is the newest [ImportSummary](#importsummary) of any status
(a running one included), or `null`. `links` counts active links of active
works; `par2` those that are `.par2` files; `downloaded` the others with
`downloadedAt` set. `downloads` counts items,
as in [QueueStatus](#queuestatus). `workIndex.tokenRequired` is true when a token exists or `envToken` is
true.

## Works

### `GET /api/works`

| Parameter | Values | Default |
| --- | --- | --- |
| `q` | Free text; matches `code`, `title`, `circle`, `voice_actors_raw` as a case-insensitive substring. | none |
| `status` | `active`, `removed`, `all` | `active` |
| `type` | Exact `work_type`. | none |
| `circle` | Exact `circle`. | none |
| `voiceActor` | Exact voice actor name (through `work_voice_actors`). | none |
| `download` | `none` (has links, none downloaded), `partial` (some), `complete` (has links, all downloaded), `active` (has a `queued` or `running` download). The first three count only links that are not `.par2` files. | none |
| `sort` | `code`, `title`, `circle`, `saleDate`, `size`, `updated` | `code` |
| `order` | `asc`, `desc` | `asc` (`desc` for `updated`) |
| `page`, `pageSize` | see conventions | |

Ties break by `code` ascending, in both orders. `NULL` sorts last in both
orders. `q` matching is case-insensitive for ASCII letters only (SQLite
`LIKE`); `%` and `_` in `q` match themselves. A page past the end returns no
items with the real `total`. Unknown `status`, `download`, `sort`, or `order`
values, and out-of-range `page`/`pageSize`, are `400 invalid_request`.

```json
{
  "items": [
    {
      "code": "RJ01000001",
      "title": "Example title",
      "circle": "Example circle",
      "voiceActors": ["Example VA 1", "Example VA 2"],
      "workType": "Voice",
      "saleDate": "2026-01-01",
      "sizeBytes": 123456789,
      "linkCount": 2,
      "linkBytes": 130000000,
      "par2LinkCount": 0,
      "downloadedLinkCount": 1,
      "downloadActive": false,
      "deleted": false,
      "updatedAt": "2026-01-01T00:00:00Z"
    }
  ],
  "total": 1,
  "page": 1,
  "pageSize": 50
}
```

`linkCount` and `linkBytes` cover every active link; `par2LinkCount` counts
those that are `.par2` files, and `downloadedLinkCount` the others that are
downloaded, so a work's download state is `downloadedLinkCount` out of
`linkCount - par2LinkCount`. `downloadActive` is true while the work has a
`queued` or `running` download.

### `GET /api/works/types`

`status` as above. `{ "items": [ { "value": "Voice", "count": 6789 } ] }`,
ordered by count descending, then by value; works without a type are left out.

### `GET /api/works/{code}`

`{code}` is URL-encoded. An exact match wins; otherwise a case-insensitive one;
otherwise `404 not_found`.

```json
{
  "code": "RJ01000001",
  "title": "Example title",
  "circle": "Example circle",
  "voiceActors": ["Example VA 1"],
  "voiceActorsRaw": "Example VA 1",
  "tags": "tag1 tag2",
  "workType": "Voice",
  "saleDate": "2026-01-01",
  "note": null,
  "archiveSize": { "raw": "117.8 MB", "bytes": 123522252 },
  "mp3Size": { "raw": null, "bytes": null },
  "sizeBytes": 123522252,
  "linkCount": 2,
  "linkBytes": 130000000,
  "par2LinkCount": 0,
  "downloadedLinkCount": 1,
  "deleted": false,
  "deletedAt": null,
  "firstImportId": 1,
  "lastImportId": 3,
  "changedRevision": 3,
  "createdAt": "2026-01-01T00:00:00Z",
  "updatedAt": "2026-01-01T00:00:00Z",
  "links": [
    {
      "id": 10,
      "group": "C",
      "order": 0,
      "fileName": "RJ01000001.zip",
      "sizeBytes": 120000000,
      "url": "https://mega.example/file/abc",
      "par2": false,
      "downloadedAt": "2026-01-02T00:00:00Z",
      "activeDownload": null
    }
  ]
}
```

The counts are as in the list. `links` are the active links in `group`,
`order` order. `par2` is true for a `.par2` file, which a download request
leaves out unless it names the link. `activeDownload` is
`{ "downloadId": 7, "itemId": 21, "status": "running", "doneBytes": 50000000 }`
while a `queued` or `running` item fetches the link, else `null`.

## Imports

### `POST /api/imports`

`multipart/form-data`, streamed to `$DLTREE_CACHE_DIR/uploads/` (never held in
memory):

| Field | Meaning |
| --- | --- |
| `file` | Required. `.xlsx` workbook or legacy `.sqlite3`/`.db`; the content decides, not the name. |
| `fullSync` | `true` (default) or `false`. |
| `allowLargeRemoval` | `false` (default) or `true`. |

`fullSync` and `allowLargeRemoval` take `true`/`false` (also `1`/`0`); other
fields are ignored.

`202` with `{ "job": Job }`. Errors: `409 import_running` (a job is active or
an `imports` row is `running`, for example a CLI import; checked before the
body is read), `413 payload_too_large` (above `DLTREE_UPLOAD_MAX_MB`; a
`Content-Length` above the limit is refused before reading),
`415 unsupported_file`, `400 invalid_request` (not multipart, no `file`, a bad
option value), `503 unavailable` while the server shuts down. A refused upload
is deleted at once; an accepted one when its job ends. Only the base name of
the uploaded file is kept, as `sourceName` (either `/` or `\` separates;
an empty name becomes `upload`).

### `GET /api/imports`

Paged, newest first. Items are ImportSummary.

### `GET /api/imports/{id}`

One ImportSummary, or `404`.

### ImportSummary

```json
{
  "id": 3,
  "sourceKind": "xlsx",
  "sourceName": "Example workbook 1.xlsx",
  "sourceSize": 41234567,
  "trigger": "web",
  "fullSync": true,
  "allowLargeRemoval": false,
  "status": "completed",
  "errorCode": null,
  "message": null,
  "startedAt": "2026-01-01T00:00:00Z",
  "finishedAt": "2026-01-01T00:00:31Z",
  "stats": {
    "totalRows": 12345,
    "inserted": 120,
    "updated": 40,
    "unchanged": 12185,
    "restored": 0,
    "removed": 3,
    "linkSetsChanged": 25,
    "errors": 2,
    "indexChanged": 150
  }
}
```

`sourceKind` is `xlsx` or `legacy_sqlite`; `status` is `running`, `completed`,
or `failed`; `errorCode` as in [Sync Engine](data-model.md#sync-engine).

### `GET /api/imports/{id}/errors`

Paged, in row order (errors without a row number last). Optional `type`
filters by `errorType`; `types` always counts every error of the import.
`404` when the import does not exist.

```json
{
  "items": [
    { "id": 1, "rowNumber": 12, "workCode": "RJ01000001", "errorType": "invalid_size", "message": "Archive size could not be parsed.", "rawValue": "about 1GB" }
  ],
  "total": 2,
  "page": 1,
  "pageSize": 50,
  "types": [ { "value": "invalid_size", "count": 2 } ]
}
```

### `GET /api/imports/{id}/errors.csv`

`text/csv; charset=utf-8` with a BOM, `Content-Disposition: attachment;
filename="import-<id>-errors.csv"`. Columns: `row_number`, `work_code`,
`error_type`, `message`, `raw_value`. A `work_code` or `raw_value` that starts
with `=`, `+`, `-`, `@`, a tab, or a carriage return has an apostrophe (`'`)
before it, so a spreadsheet app shows it as text instead of running it as a
formula.

## Jobs

Jobs live in memory; the server keeps active jobs and the 20 most recently
finished.

### Job

```json
{
  "id": "6f1c0e2a9b7d4c3e",
  "kind": "import",
  "status": "running",
  "sourceName": "Example workbook 1.xlsx",
  "importId": 3,
  "progress": { "phase": "applying", "done": 6000, "total": 12345 },
  "error": null,
  "createdAt": "2026-01-01T00:00:00Z",
  "startedAt": "2026-01-01T00:00:01Z",
  "finishedAt": null
}
```

`status`: `queued`, `running`, `completed`, `failed`. `progress.phase`:
`reading`, `applying`, `removing`, `finishing`; `total` may be `null`.
`reading` and `applying` each count the rows from the start.
`importId` is `null` until the import row exists (it comes from the first
progress report). `progress` is `null` until the first report. `error` is
`{ "code", "message" }` or `null`; a failed import job carries the import's
`errorCode` and `message`. A job whose import never started (nothing
recorded) fails with `import_running` (a CLI import took the slot) or
`internal`.

### `GET /api/jobs`

`?active=true` (or `1`) keeps queued and running jobs; another value that is
not a boolean is `400`. `{ "items": [Job] }`, newest
first.

### `GET /api/jobs/{id}`

One Job, or `404` (also once it has been dropped).

## Downloads

[Downloads](downloads.md) gives the queue rules behind these routes. Download
records live in the database; nothing here is a Job. A non-numeric or unknown
`{id}` is `404 not_found`. Every mutating route answers `409 import_running`
while an import runs, and `503 downloads_unavailable` when downloads are
[unavailable](downloads.md#unavailable) (cancel and pause excepted: they
still work).

### QueueStatus

```json
{
  "available": true,
  "message": null,
  "paused": false,
  "pauseReason": null,
  "concurrency": 2,
  "running": 1,
  "queued": 4,
  "pendingBytes": 480000000,
  "disk": { "freeBytes": 500000000000, "totalBytes": 1000000000000, "minFreeBytes": 10737418240 }
}
```

`running` and `queued` count items. `pendingBytes` is what queued and running
items still have to fetch. `pauseReason` is `manual`, `disk_space`,
`mega_quota`, `mega_unavailable`, `mega_signed_out`, or `null`. `disk` is
`null` when the downloads directory cannot be read. `message` says why
downloads are unavailable, without a path, and is `null` otherwise.

### `GET /api/downloads/queue`

QueueStatus.

### `PUT /api/downloads/queue`

Body `{ "paused": true }` pauses with reason `manual`; `{ "paused": false }`
resumes. Returns QueueStatus.

### DownloadSummary

```json
{
  "id": 7,
  "workCode": "RJ01000001",
  "workTitle": "Example title",
  "folder": "RJ01000001",
  "status": "running",
  "counts": { "total": 3, "queued": 1, "running": 1, "completed": 1, "failed": 0, "canceled": 0 },
  "errorCodes": [],
  "totalBytes": 360000000,
  "doneBytes": 170000000,
  "createdAt": "2026-01-01T00:00:00Z",
  "startedAt": "2026-01-01T00:00:02Z",
  "finishedAt": null
}
```

`folder` is relative to the downloads directory. `doneBytes` is the size of the
completed items plus what running items have staged. `errorCodes` are the
`errorCode`s of the failed items, each once, in item order.

### Download

A DownloadSummary with `items`, in `position` order:

```json
{
  "id": 21,
  "linkId": 10,
  "position": 1,
  "fileName": "RJ01000001.part2.rar",
  "sizeBytes": 120000000,
  "status": "running",
  "doneBytes": 50000000,
  "attempts": 1,
  "exitCode": null,
  "errorCode": null,
  "message": null,
  "startedAt": "2026-01-01T00:01:00Z",
  "finishedAt": null
}
```

`position` is 0-based within the download. `errorCode` is `link_removed`,
`link_unavailable`, `mega_failed`, `stalled`, or `null`.

### `GET /api/downloads`

| Parameter | Values | Default |
| --- | --- | --- |
| `view` | `active` (queued and running, in queue order), `history` (the others, newest `finishedAt` first, then id descending), or `unresolved` (the failures a retry can still help, ordered as `history`) | `active` |
| `status` | `completed`, `failed`, or `canceled`; only with `view=history`, else `400 invalid_request` | every one |
| `work` | A work code (exact, then case-insensitive); only its downloads. An unknown code gives an empty list. | none |
| `page`, `pageSize` | see conventions | |

Paged DownloadSummary items.

An `unresolved` download is `failed` and has a failed item whose link its work
still lists, is not downloaded, and has no newer item and no queued or running
one. A failure leaves this view when the file is downloaded, requested again, or
gone from the workbook; it stays in `history`.

### `POST /api/downloads`

```json
{ "works": [ { "code": "RJ01000001", "linkIds": null }, { "code": "RJ01000002", "linkIds": [11, 12] } ] }
```

1 to 500 works, each code once (matched as in `GET /api/works/{code}`;
removed works are allowed). `linkIds` `null` takes every active link not yet
downloaded that is not a `.par2` file; a list (not empty) takes exactly those,
`.par2` files included, which must be active links of that work. `202`:

```json
{
  "downloads": [ DownloadSummary ],
  "skipped": [ { "code": "RJ01000002", "reason": "already_downloaded" } ]
}
```

Downloads are created in request order. `reason` is `already_downloaded`,
`already_queued`, or `no_links` (see [Requesting](downloads.md#requesting)).
Errors: `400 invalid_request` (bad body, an
unknown code, which the message names, a code twice, a link that is not an
active link of its work; nothing is queued), `409 import_running`,
`503 downloads_unavailable`, `507 insufficient_storage` (the message gives the
free, pending, requested, and minimum sizes).

### `GET /api/downloads/{id}`

One Download.

### `POST /api/downloads/{id}/cancel`

Cancels its queued and running items; returns the Download. A finished
download is returned unchanged.

### `POST /api/downloads/{id}/retry`

Queues its `failed` and `canceled` items again; returns the Download. With
nothing to retry it is returned unchanged. `507 insufficient_storage` as for a
new request.

### `GET /api/downloads/folder-preview`

`?template=<template>&code=<code>`. Renders the template (the stored one when
`template` is absent) for the work (an example work when `code` is absent or
unknown: `RJ01000001`, "Example title", "Example circle", "Example VA",
`Voice`, `2026-01-01`). `{ "folder": "Example circle/RJ01000001" }`, or
`400 invalid_request` naming what is wrong with the template.

## MEGA

Implemented by `internal/mega`, mounted at `/api/mega/` behind the admin
middleware. Any other path or method under `/api/mega/` is `404 not_found`.
[Deployment](deployment.md#megacmd) lists the MEGAcmd outputs behind these
answers.

### MegaStatus

```json
{
  "installed": true,
  "version": "2.1.1",
  "commands": {
    "whoami": "/usr/bin/mega-whoami",
    "login": "/usr/bin/mega-login",
    "logout": "/usr/bin/mega-logout",
    "df": "/usr/bin/mega-df",
    "version": "/usr/bin/mega-version",
    "get": "/usr/bin/mega-get",
    "transfers": "/usr/bin/mega-transfers"
  },
  "loggedIn": true,
  "email": "user@example.com",
  "storage": { "usedBytes": 1073741824, "totalBytes": 21474836480 },
  "checkedAt": "2026-01-01T00:00:00Z",
  "message": null
}
```

A missing command is `null`; `installed` is true when `whoami`, `login`, and
`logout` all resolve. `version` is MEGAcmd's `major.minor.micro`. `version`,
`email`, and `storage` are `null` when unknown or signed out. `message` carries
a short readable problem, such as MEGAcmd not being installed, its server not
answering, or DLTree running on
[native Windows](deployment.md#native-windows), and is `null` otherwise.

### `GET /api/mega/status`

Cached for 15 seconds; `?refresh=1` (or `true`) bypasses the cache. Always
`200`: MEGAcmd problems go in `message`. A login or logout drops the cache.

### `POST /api/mega/login`

Body `{ "email": "...", "password": "...", "authCode": "123456" | null }`.
`authCode` is `null`, empty, or 6 digits. Logins and logouts run one at a time.
Returns MegaStatus on success. Errors:

| Status | `code` | When |
| --- | --- | --- |
| 400 | `invalid_request` | Missing email or password, an email without `@`, control characters in either, an `authCode` that is not 6 digits, or a password MEGAcmd's argument passing would change (one that starts with a quote, or has both a space and a `"`; see [Deployment](deployment.md#megacmd)). |
| 400 | `mega_2fa_required` | The account needs a 2FA code and none was sent. The UI then shows the code field. |
| 400 | `mega_login_failed` | Wrong credentials, wrong code, or another MEGAcmd refusal; `message` is MEGAcmd's text with the password removed. |
| 409 | `mega_already_logged_in` | A session exists; sign out first. |
| 503 | `mega_unavailable` | MEGAcmd is not installed, its server does not start, or DLTree runs on [native Windows](deployment.md#native-windows). |
| 504 | `mega_timeout` | The command did not finish within 60 seconds. |

### `POST /api/mega/logout`

Returns MegaStatus. `503 mega_unavailable`, `504 mega_timeout` as above. When
MEGAcmd answers but refuses, the response is still `200` with MEGAcmd's text in
`message`. Signing out while signed out succeeds.

Before `mega-logout` runs, the download queue pauses with `mega_signed_out` and
its running items go back to `queued` (see
[Queue Control](downloads.md#queue-control)).

## Settings

### `GET /api/settings`

```json
{
  "import": { "largeRemovalThresholdPercent": 10 },
  "download": { "concurrency": 2, "folderTemplate": "{code}", "minFreeMB": 10240 }
}
```

### `PUT /api/settings`

Same body, where either section may be left out (it keeps its stored values);
returns all stored settings. `largeRemovalThresholdPercent` is an integer from
1 to 100, `concurrency` from 1 to 8, `minFreeMB` from 0 to 1048576, and
`folderTemplate` follows [Folder Template](downloads.md#folder-template). A
section must carry all of its fields. Anything else, an empty body, or an
unknown field is `400 invalid_request`, and nothing is stored.

## Work Index Tokens

### `GET /api/tokens`

```json
{
  "items": [ { "id": 1, "name": "Kikoto", "hint": "x7Qa", "createdAt": "2026-01-01T00:00:00Z", "lastUsedAt": null } ],
  "envToken": false
}
```

### `POST /api/tokens`

Body `{ "name": "Kikoto" }` (1 to 64 characters after trimming spaces).
`201` with `{ "token": "dlt_...", "item": { ... } }`. The token is shown only
in this response. `items` in the list are oldest first.

### `DELETE /api/tokens/{id}`

`204`, or `404`. Revoking deletes the row; the token stops working at once.
