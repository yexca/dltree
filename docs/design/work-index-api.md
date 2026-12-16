# Work Index API v1

A small read-only HTTP contract. A server that keeps a list of work codes
implements it, and a client (Kikoto, as a source of type `dltree`) reads it to
learn whether the server lists a code. DLTree is the first implementation. The
wire format names no project.

The source of truth for the contract is the Work Index API reference in the
Kikoto repository. A contract change goes there first and is reported to the
user; this page then follows it. This page restates the contract and adds how
DLTree implements it and what Kikoto's client is known to do
([Kikoto Client](#kikoto-client)).

## Scope

In scope: report which codes the server lists, with a title, circle, and size
for display and a few optional fields for discovery (voice actors, sale date,
work type, the revision a code was first listed at); let a client mirror that
list and keep it current incrementally; answer a batch of codes directly.

Out of scope, on purpose: files, download links, archive parts, or any way to
obtain content; tags and other metadata beyond the fields above; writes of any
kind.

## Terms

| Term | Meaning |
| --- | --- |
| Entry | One code the server lists, with its display and optional fields. |
| Optional field | An entry field a server may or may not send. `/health` names the ones it sends in `fields`. |
| Revision | A positive integer that grows every time the list changes. Never reused, never decreases. DLTree: the id of the last import that changed an entry ([Index Revision](data-model.md#index-revision)). |
| Snapshot | Every active entry at one revision. |
| Change | An entry whose `changedRevision` is above a given revision, tombstones included. |
| Tombstone | An entry the server no longer lists, reported with `"deleted": true`. |

## Transport

- HTTP or HTTPS, JSON bodies, UTF-8, `Content-Type: application/json`.
- Every path is below the configured base URL: `{base}/work-index/v1/...`.
  DLTree serves it at its root, so Kikoto's base URL is DLTree's origin, such as
  `http://dltree:7648`. A base URL with a path prefix works only behind a
  reverse proxy that strips the prefix ([Deployment](deployment.md#reaching-dltree-from-kikoto)).
- Times are RFC 3339 in UTC, such as `2026-01-01T00:00:00Z`.
- No redirects.
- Optional extra: `GET` responses may carry an `ETag` and answer a matching
  `If-None-Match` with `304 Not Modified`. DLTree v1 sends neither (responses
  carry `Cache-Control: no-store`), and Kikoto's client does not send
  `If-None-Match`, so nothing depends on it.
- `GET` endpoints also answer `HEAD`.

### Authentication

When the server has at least one token (created in Settings, or
`DLTREE_INDEX_TOKEN`), every request must send `Authorization: Bearer <token>`.
A missing or wrong token is `401 unauthorized` with
`WWW-Authenticate: Bearer realm="work-index"`. With no token, anonymous
requests are accepted.

DLTree compares the SHA-256 of the presented token with `api_tokens.token_hash`
(and with the hash of the environment token) in constant time, and updates
`last_used_at` at most once a minute per token, off the request path with a
2-second timeout; a failed update never fails the request. The scheme name
`Bearer` is matched without case. With no token configured, a request that
sends one anyway is accepted. Authentication runs before routing, so an
unknown path without a valid token is `401`, not `404`.

## Codes

- `code` is returned as stored (trimmed). The server does not normalize it.
  Clients decide which codes they can use; Kikoto keeps `RJ`, `BJ`, `VJ`, `CC`
  plus 5 to 8 digits and counts others, such as `d_` codes, as skipped.
- Lookup matching is case-insensitive.

## `GET /work-index/v1/health`

```json
{
  "api": "work-index",
  "version": 1,
  "revision": 42,
  "entryCount": 12345,
  "updatedAt": "2026-01-01T00:00:00Z",
  "serverName": "DLTree",
  "fields": ["voiceActors", "saleDate", "workType", "listedRevision"]
}
```

| Field | Type | Notes |
| --- | --- | --- |
| `api` | string | Always `work-index`. |
| `version` | integer | Contract major version, `1`. |
| `revision` | integer | Current revision; `0` when the list was never filled. |
| `entryCount` | integer | Active entries at `revision`. |
| `updatedAt` | string or null | When `revision` was reached. |
| `serverName` | string or null | Display name suggestion. DLTree sends `DLTree`. |
| `fields` | array of strings | The optional entry fields this server sends: any of `voiceActors`, `saleDate`, `workType`, `listedRevision`. DLTree sends all four. |

A client reads `fields` to learn which optional fields to expect. Names a
client does not know are ignored; a field the server does not list is treated
as absent on every entry. A server that sends none, or an older one that omits
`fields`, is still valid v1.

## `GET /work-index/v1/entries`

| Parameter | Default | Notes |
| --- | --- | --- |
| `since` | none | Omitted: the snapshot (active entries only). Given: changes with `changedRevision > since`, tombstones included. |
| `cursor` | none | Opaque value from the previous page's `nextCursor`. |
| `limit` | 1000 | 1 to 5000. |

```json
{
  "revision": 42,
  "entries": [
    {
      "code": "RJ01000001",
      "title": "Example title",
      "circle": "Example circle",
      "sizeBytes": 123456789,
      "voiceActors": ["Example voice A", "Example voice B"],
      "saleDate": "2024-01-02",
      "workType": "音声·ASMR",
      "listedRevision": 12,
      "changedRevision": 40,
      "deleted": false
    },
    {
      "code": "RJ01000002",
      "title": null,
      "circle": null,
      "sizeBytes": null,
      "voiceActors": [],
      "saleDate": null,
      "workType": null,
      "listedRevision": 30,
      "changedRevision": 42,
      "deleted": true
    }
  ],
  "nextCursor": null
}
```

Entry fields:

| Field | Type | Notes |
| --- | --- | --- |
| `code` | string | As stored. |
| `title`, `circle` | string or null | |
| `sizeBytes` | integer or null | |
| `voiceActors` | array of strings | One person per entry, in source order, without blanks or repeats. `[]` when the work has none. Names the source joins with a slash are separate entries; a credit that may not be two people stays whole ([Voice Actors](data-model.md#voice-actors)). Optional field. |
| `saleDate` | string or null | `YYYY-MM-DD`. `null` when the server has no date, or only text that is not a calendar date. Optional field. |
| `workType` | string or null | The work's category, one value per category ([Work Types](#work-types)). Optional field. |
| `listedRevision` | integer | The revision at which the code was first listed. Never changes, and never above `changedRevision`. Optional field. |
| `changedRevision` | integer | The revision of the last change, tombstone included. |
| `deleted` | boolean | |

The optional fields are sent on every entry, in `/entries` and `/lookup`, when
`/health` lists them in `fields`. A change to `voiceActors`, `saleDate`, or
`workType` raises `changedRevision`, like a change to `title`, `circle`, or
`sizeBytes`, so an incremental sync receives it.

Rules:

- Pages are ordered by `code` (byte order), so paging is stable.
- The cursor pins the revision. If the list changed since the first page, the
  next page is `409 revision_changed` and the client starts over.
- `since` above the current revision, or any `since` the server can no longer
  answer, is `410 since_expired`; the client takes a snapshot. DLTree never
  prunes tombstones, so only `since > revision` produces it.
- `since` equal to the current revision returns no entries and
  `nextCursor: null`.
- A tombstone's `title`, `circle`, `sizeBytes`, `saleDate`, and `workType` are
  `null`, and its `voiceActors` is `[]`. Its `listedRevision` is still the
  revision the code was first listed at.
- A page may hold fewer than `limit` entries without being the last; only
  `nextCursor: null` ends a listing.

DLTree implementation:

- Read the revision and the page in one read transaction, so they describe the
  same snapshot even while an import commits.
- Cursor: base64url (no padding) of `{"r":<revision>,"s":<since or -1>,"a":"<last code>"}`.
  A cursor that does not decode, or whose `s` differs from the request's
  `since`, is `400 invalid_request`. A cursor whose `r` differs from the current
  revision is `409 revision_changed`.
- Snapshot: `WHERE is_deleted = 0 AND code > :after ORDER BY code LIMIT :limit + 1`.
  Changes: `WHERE changed_revision > :since AND code > :after ORDER BY code LIMIT :limit + 1`.
  The extra row decides whether `nextCursor` is set.
- `voiceActors` is `work_voice_actors` joined to `voice_actors`, ordered by
  `position`, aggregated for the rows of the page only. `saleDate` is
  `works.sale_date` when it is a real `YYYY-MM-DD` date; any other stored text
  (`2024/01/02`, `2024-02-30`) is sent as `null`. `workType` is
  `works.work_type`, and `listedRevision` is `works.first_import_id`.
- Stop a page early when its body would pass 4 MiB, so no response nears the
  8 MiB a client may refuse. The size of an entry is its encoded JSON, optional
  fields included. A page always holds at least one entry, so a single entry
  above 4 MiB is sent alone.
- `limit` and `since` are base-10 integers; `since` below `0`, or a value that
  does not parse, is `400 invalid_request`. An empty parameter counts as
  absent.

### Work Types

DLTree sends one value for each category, however the source spelled it:

`音声·ASMR`, `视频`, `角色扮演`, `模拟`, `冒险`, `动作`, `射击`, `益智`,
`打字`, `桌游`, `电子小说`, `其他游戏`, `CG·插画`, `漫画`, `有声漫画`,
`小说`, `音乐`, `声音素材`, `图片素材`, `工具／装饰`, `其他`.

The set is open: a spelling DLTree cannot place is sent as the source wrote it,
so a client treats `workType` as a string and shows values it does not know.
The meaning of each value and the spellings behind it are in
[Work Types](data-model.md#work-types).

## `POST /work-index/v1/lookup`

```json
{ "codes": ["RJ01000001", "RJ01000003"] }
```

1 to 200 codes; an empty or missing `codes` list, or more than 200, is
`400 invalid_request`. So is a body above 64 KiB, a body with fields other
than `codes`, or trailing data. Codes are matched as sent (not trimmed), with
`code = ? COLLATE NOCASE`, which folds ASCII letters only. Duplicates, compared
without case, are answered once, under the spelling first sent.

```json
{
  "revision": 42,
  "found": [
    {
      "code": "RJ01000001",
      "title": "Example title",
      "circle": "Example circle",
      "sizeBytes": 123456789,
      "voiceActors": ["Example voice A", "Example voice B"],
      "saleDate": "2024-01-02",
      "workType": "音声·ASMR",
      "listedRevision": 12,
      "changedRevision": 40,
      "deleted": false
    }
  ],
  "missing": ["RJ01000003"]
}
```

Every distinct requested code appears once, in `found` (with the server's
stored spelling) or in `missing` (with the requested spelling). A removed work
is in `missing`. When several stored codes match one request without case, the
active one with the highest `changedRevision` wins.

## Errors

Every non-2xx response, except `304`, has this body:

```json
{ "error": { "code": "invalid_request", "message": "limit must be between 1 and 5000" } }
```

| Status | `code` | Meaning |
| --- | --- | --- |
| 400 | `invalid_request` | Bad parameter, bad cursor, too many codes, unreadable body. |
| 401 | `unauthorized` | Token missing or wrong. |
| 404 | `not_found` | Unknown path or method below `/work-index/v1/`. |
| 409 | `revision_changed` | The list changed during paging; start again. |
| 410 | `since_expired` | `since` cannot be answered; take a snapshot. |
| 429 | `rate_limited` | Slow down; `Retry-After` gives seconds. DLTree v1 never sends it. |
| 503 | `unavailable` | The database cannot be read (startup, migration, any query failure; DLTree never answers `500`). `Retry-After` may be set. |

`message` is for logs. It never contains paths, tokens, or download links.

## Limits

| Limit | Value |
| --- | --- |
| `limit` per page | 1 to 5000, default 1000 |
| Codes per lookup | 1 to 200 |
| Request body (`lookup`) | 64 KiB |
| Response body | DLTree keeps pages under 4 MiB; a client may refuse above 8 MiB |
| `title`, `circle` | A client may truncate above 512 characters |
| `voiceActors` | No limit in the contract; the page size bound above applies |

## Kikoto Client

What Kikoto's client does with these responses. DLTree must stay correct for
this client; read its code before changing behavior, and never edit it from
here.

- Requests: `Accept: application/json`, an optional `Authorization: Bearer`,
  no redirects followed, `limit=1000` on every `/entries` call, no
  `If-None-Match`.
- `/health`: refuses `api` other than `work-index`, `version` other than `1`,
  a negative `revision`, and an `updatedAt` that is not RFC 3339.
- Paging: reads at most 5,000 pages per listing; ends a listing on a `null` or
  empty `nextCursor`; refuses a body above 8 MiB; restarts a listing on
  `409 revision_changed` at most 3 times per sync; takes a snapshot on
  `410 since_expired`.
- Errors: `401` or `403` mark the source unauthorized; `429`, `503`, and any
  status or code it does not recognize mark it unavailable. It reads only
  `error.code`, never `message`.
- Entries: codes kept as stored, then normalized on Kikoto's side; `title` and
  `circle` clipped to 512 characters; a negative `sizeBytes` ignored.
- Optional fields: the client reads `fields` from `/health` and uses an
  optional field only when it is listed. When `fields` names a field the
  client did not see at its last sync, it takes a snapshot instead of an
  incremental read, so entries that did not change still gain the field and
  DLTree does not raise any revision for it. A missing or `null` `voiceActors`
  counts as no names, and a `saleDate` that is not `YYYY-MM-DD` as no date.
- Lookup: sends 1 to 200 codes.

Kikoto's client tests run it against a fake server that covers paging, `409`,
`410`, `401`, and `503`.
