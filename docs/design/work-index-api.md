# Work Index API v1

A small read-only HTTP contract. A server that keeps a list of work codes
implements it, and a client (Kikoto, as a `work_index` source) reads it to learn
whether the server lists a code. DLTree is the first implementation. The
contract names no project: nothing in it depends on DLTree.

This page is the contract plus how DLTree implements it. Kikoto's client
behavior (mirror, badges, sync schedule) lives in Kikoto.

## Scope

In scope: report which codes the server lists, with a title, circle, and size
for display; let a client mirror that list and keep it current incrementally;
answer a batch of codes directly.

Out of scope, on purpose: files, download links, archive parts, or any way to
obtain content; metadata beyond the display fields; writes of any kind.

## Terms

| Term | Meaning |
| --- | --- |
| Entry | One code the server lists, with its display fields. |
| Revision | A positive integer that grows every time the list changes. Never reused, never decreases. DLTree: the id of the last import that changed an entry ([Index Revision](data-model.md#index-revision)). |
| Snapshot | Every active entry at one revision. |
| Change | An entry whose `changedRevision` is above a given revision, tombstones included. |
| Tombstone | An entry the server no longer lists, reported with `"deleted": true`. |

## Transport

- HTTP or HTTPS, JSON bodies, UTF-8, `Content-Type: application/json`.
- Every path is below the configured base URL: `{base}/work-index/v1/...`.
  DLTree serves it at its root, so Kikoto's base URL is DLTree's origin, such as
  `http://dltree:7648`.
- Times are RFC 3339 in UTC, such as `2026-01-01T00:00:00Z`.
- No redirects.
- `GET` responses carry an `ETag`, and a matching `If-None-Match` gets
  `304 Not Modified` with no body.

### Authentication

When the server has at least one token (created in Settings, or
`DLTREE_INDEX_TOKEN`), every request must send `Authorization: Bearer <token>`.
A missing or wrong token is `401 unauthorized` with
`WWW-Authenticate: Bearer realm="work-index"`. With no token, anonymous
requests are accepted.

DLTree compares the SHA-256 of the presented token with `api_tokens.token_hash`
(and with the hash of the environment token) in constant time, and updates
`last_used_at` at most once a minute per token.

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
  "serverName": "DLTree"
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
      "changedRevision": 40,
      "deleted": false
    },
    {
      "code": "RJ01000002",
      "title": null,
      "circle": null,
      "sizeBytes": null,
      "changedRevision": 42,
      "deleted": true
    }
  ],
  "nextCursor": null
}
```

Rules:

- Pages are ordered by `code` (byte order), so paging is stable.
- The cursor pins the revision. If the list changed since the first page, the
  next page is `409 revision_changed` and the client starts over.
- `since` above the current revision, or any `since` the server can no longer
  answer, is `410 since_expired`; the client takes a snapshot. DLTree never
  prunes tombstones, so only `since > revision` produces it.
- `since` equal to the current revision returns no entries and
  `nextCursor: null`.
- A tombstone's `title`, `circle`, and `sizeBytes` are `null`.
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
- Stop a page early when its body would pass 4 MiB, so no response nears the
  8 MiB a client may refuse.
- `ETag`: `"wi1-<revision>-<hash of the normalized query>"` on `/entries`, and
  `"wi1-<revision>-<entryCount>"` on `/health`.

## `POST /work-index/v1/lookup`

```json
{ "codes": ["RJ01000001", "RJ01000003"] }
```

At most 200 codes. Duplicates, compared without case, are answered once,
under the spelling first sent.

```json
{
  "revision": 42,
  "found": [
    {
      "code": "RJ01000001",
      "title": "Example title",
      "circle": "Example circle",
      "sizeBytes": 123456789,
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
| 503 | `unavailable` | The database is not ready (startup, migration). `Retry-After` may be set. |

`message` is for logs. It never contains paths, tokens, or download links.

## Limits

| Limit | Value |
| --- | --- |
| `limit` per page | 1 to 5000, default 1000 |
| Codes per lookup | 200 |
| Request body (`lookup`) | 64 KiB |
| Response body | DLTree keeps pages under 4 MiB; a client may refuse above 8 MiB |
| `title`, `circle` | A client may truncate above 512 characters |
