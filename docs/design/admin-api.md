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
- Every mutating request (any method but `GET`, `HEAD`, `OPTIONS`) must send
  `X-DLTree-Request: 1`. A present `Origin` header must match the request host.
  Otherwise `403 forbidden`.
- With `DLTREE_ADMIN_PASSWORD` set, every `/api/*` route except
  `GET /api/session` and `POST /api/session` needs a valid session cookie;
  otherwise `401 unauthorized`. The CSRF check runs first, so a mutating
  request without the header is `403` even when signed out.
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
`forbidden` (403), `not_found` (404), `import_running` (409),
`payload_too_large` (413), `unsupported_file` (415), `rate_limited` (429, with
`Retry-After`), `internal` (500). MEGA routes add their own, listed there.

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
  "links": { "active": 34567, "activeBytes": 98765432109876 },
  "index": { "revision": 42, "entryCount": 12345, "updatedAt": "2026-01-01T00:00:00Z" },
  "lastImport": null,
  "workIndex": { "tokenRequired": true, "tokenCount": 1, "envToken": false }
}
```

`lastImport` is the newest [ImportSummary](#importsummary) of any status
(a running one included), or `null`. `links` counts active links of active
works. `workIndex.tokenRequired` is true when a token exists or `envToken` is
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
| `sort` | `code`, `title`, `circle`, `saleDate`, `size`, `updated` | `code` |
| `order` | `asc`, `desc` | `asc` (`desc` for `updated`) |
| `page`, `pageSize` | see conventions | |

Ties break by `code` ascending, in both orders. `NULL` sorts last in both
orders. `q` matching is case-insensitive for ASCII letters only (SQLite
`LIKE`); `%` and `_` in `q` match themselves. A page past the end returns no
items with the real `total`. Unknown `status`, `sort`, or `order` values, and
out-of-range `page`/`pageSize`, are `400 invalid_request`.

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
      "deleted": false,
      "updatedAt": "2026-01-01T00:00:00Z"
    }
  ],
  "total": 1,
  "page": 1,
  "pageSize": 50
}
```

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
  "deleted": false,
  "deletedAt": null,
  "firstImportId": 1,
  "lastImportId": 3,
  "changedRevision": 3,
  "createdAt": "2026-01-01T00:00:00Z",
  "updatedAt": "2026-01-01T00:00:00Z",
  "links": [
    { "id": 10, "group": "C", "order": 0, "fileName": "RJ01000001.zip", "sizeBytes": 120000000, "url": "https://mega.example/file/abc" }
  ]
}
```

`links` are the active links in `group`, `order` order.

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
`error_type`, `message`, `raw_value`.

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
    "get": "/usr/bin/mega-get"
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
a short readable problem, such as MEGAcmd not being installed or its server
not answering, and is `null` otherwise.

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
| 503 | `mega_unavailable` | MEGAcmd is not installed or its server does not start. |
| 504 | `mega_timeout` | The command did not finish within 60 seconds. |

### `POST /api/mega/logout`

Returns MegaStatus. `503 mega_unavailable`, `504 mega_timeout` as above. When
MEGAcmd answers but refuses, the response is still `200` with MEGAcmd's text in
`message`. Signing out while signed out succeeds.

## Settings

### `GET /api/settings`

```json
{ "import": { "largeRemovalThresholdPercent": 10 } }
```

### `PUT /api/settings`

Same body; returns the stored settings. `largeRemovalThresholdPercent` must be
an integer from 1 to 100; anything else, a missing `import`, or an unknown
field is `400 invalid_request`.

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
