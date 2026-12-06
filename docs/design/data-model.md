# DLTree: Data Model and Import

The schema is [`backend/migrations/0001_init.sql`](../../backend/migrations/0001_init.sql)
plus `0002_downloads.sql` (the download columns and tables below) and
`0003_par2.sql` (`download_links.is_par2` and `works.par2_link_count`).
This page gives the rules the columns follow. Times are RFC 3339 UTC text.
Booleans are `0`/`1` integers.

## Tables

| Table | Holds |
| --- | --- |
| `imports` | One row per import attempt, its options, status, and counts. Its `id` is also the index revision an import creates. |
| `import_errors` | Row-level problems an import found. Deleted with their import. |
| `works` | One row per work code ever imported. Soft-deleted when a full-sync import no longer lists it. |
| `voice_actors`, `work_voice_actors` | Voice actor names split from `works.voice_actors_raw`, in source order. |
| `download_links` | MEGA links per work. A changed link set soft-deletes the old rows and inserts new ones, so history stays. |
| `downloads` | One row per download request for one work: its folder and status. Never deleted. |
| `download_items` | One row per link of a download: what `mega-get` did with it. |
| `api_tokens` | Work Index tokens created in the UI, stored as hashes. |
| `admin_sessions` | Admin UI sessions, stored as hashes. |
| `settings` | Administrator settings as key/value text. |
| `schema_migrations` | Created by the migration runner; applied migration versions. |

### `works`

| Column | Rule |
| --- | --- |
| `code` | The `DLsite_RJcode` cell, trimmed, case kept. Unique as stored. Lookups that must ignore case use `code = ? COLLATE NOCASE` (index `works_code_nocase`). No pattern check: `RJ`, `VJ`, `BJ`, `d_` and others are all valid. |
| `title`, `circle`, `voice_actors_raw`, `tags_raw`, `work_type`, `note` | Normalized text (below). `circle` is the whole `DLsite_Club` cell; it is never split. |
| `sale_date` | `YYYY-MM-DD` when the cell is a date or a date-time; otherwise the trimmed text, with an `invalid_sale_date_format` row error. |
| `archive_size_raw/_bytes`, `mp3_size_raw/_bytes` | Raw text and parsed bytes (below). Bytes are `NULL` when the text does not parse. |
| `link_count`, `link_bytes` | Count and byte sum of the work's active links. Kept in step by the sync engine. |
| `size_bytes` | Display size: the first value above zero of `archive_size_bytes`, `mp3_size_bytes`, `link_bytes`; else `NULL`. The Work Index API serves it as `sizeBytes`. |
| `source_row` | Row number in the last source that listed the work. Not a change. |
| `is_deleted`, `deleted_at` | Set when a full-sync import does not list the work. Cleared when a later import lists it again. |
| `first_import_id`, `last_import_id` | First import that listed the work, and the last one. |
| `changed_revision` | Id of the import that last changed an index-visible field (`code` on insert, `title`, `circle`, `size_bytes`) or flipped `is_deleted`. |
| `created_at`, `updated_at` | Insert time, and the last time any stored field or the link set changed. |
| `par2_link_count` | Active links that are `.par2` files (`download_links.is_par2`). Kept in step by the sync engine with the link set. |
| `downloaded_link_count` | Active links that are not `.par2` files, with `downloaded_at` set. Kept in step by the sync engine and by completed downloads; never moves `updated_at` or `changed_revision`. |

### `download_links`

All active links of one work share one `set_hash`. `link_group` is the JSON root
key (`Document` in current workbooks, `C` in a legacy database) and
`link_order` is the item's index in that group's array, counting skipped invalid
items. Only active rows
(`is_deleted = 0`) count toward `works.link_count` and are shown in the UI.

`set_hash` is the lowercase hex SHA-256 of the link set in document order,
each link written as `group \x1f order \x1f file_name \x1f url \x1f size_bytes \x1e`
(decimal numbers, no spaces). An empty set hashes the empty string.

`downloaded_at` is the time a download of that URL for that work last
completed, or `NULL`. A completed item sets it on every row of the work with
the item's URL. A changed link set copies it to each new row from the newest
row of the same work with the same `url` (active or not), so a rewritten link
set keeps what was already downloaded.

`is_par2` is a generated column: 1 when `file_name` ends in `.par2`, in any
case of its ASCII letters (`lower(substr(file_name, -5)) = '.par2'`), else 0.
It is the only place that rule is written. A `.par2` file is a recovery file:
a download request leaves it out unless it names the link (see
[Requesting](downloads.md#requesting)), and it never counts toward a work's
download state (`downloaded_link_count` and the Works `download` filter). It
still counts toward `link_count` and `link_bytes`.

### `downloads` and `download_items`

[Downloads](downloads.md) gives the queue rules; these are the columns.

`downloads`:

| Column | Rule |
| --- | --- |
| `work_id` | The work (works are never hard-deleted). |
| `folder` | Rendered folder, relative to `DLTREE_DOWNLOADS_DIR`, `/`-separated. Fixed when the row is created. |
| `status` | `queued`, `running`, `completed`, `failed`, `canceled`; follows the items. |
| `total_bytes` | Sum of the items' `size_bytes`. |
| `created_at`, `started_at`, `finished_at` | Created; first item started; no item active any more (cleared by a retry). |

`download_items`:

| Column | Rule |
| --- | --- |
| `download_id` | Its download (`ON DELETE CASCADE`). |
| `link_id` | The `download_links` row it fetches. |
| `position` | 0-based order within the download, from the work's link order. |
| `file_name`, `size_bytes` | Copied from the link when queued. |
| `status` | `queued`, `running`, `completed`, `failed`, `canceled`. |
| `attempts` | Times it has started. |
| `exit_code`, `error_code`, `message` | Last run: `mega-get`'s exit code; `link_removed`, `link_unavailable`, `mega_failed`, `stalled`, or `NULL`; MEGAcmd's text without the URL (or `already present`). |
| `started_at`, `finished_at` | Last start; last finish (`NULL` while queued or running). |

Indexes serve the queue (`status, download_id, position`), "is this link
already queued" (`link_id, status`), a download's items
(`download_id, position`), the active and history lists of downloads
(`status, id`), and a work's downloads (`work_id, status`).

### `api_tokens`

A token is `dlt_` followed by 43 base64url characters (32 random bytes).
`token_hash` is the lowercase hex SHA-256 of the whole token, and `token_hint`
is its last four characters. `internal/tokens` owns this format.

### `settings`

| Key | Type | Default |
| --- | --- | --- |
| `import.large_removal_threshold_percent` | integer 1 to 100 | `10` |
| `download.concurrency` | integer 1 to 8 | `2` |
| `download.folder_template` | template, see [Folder Template](downloads.md#folder-template) | `{code}` |
| `download.min_free_mb` | integer 0 to 1048576 | `10240` |
| `download.paused` | `0` or `1` | `0` |
| `download.pause_reason` | `manual`, `disk_space`, `mega_quota`, `mega_unavailable`, `mega_signed_out`, or empty | empty |

## Normalization

These rules carry over from DLTreeDownloader-SQLite unchanged.

- Text: convert to string, trim. An empty string or `null` in any case becomes
  `NULL`.
- Work code: normalized text; `NULL` is a `missing_work_code` error and the row
  is skipped.
- Voice actors: split the raw text on runs of two or more whitespace
  characters, then on `、`, `，`, and `,`; trim each part; drop empties; remove
  duplicates keeping the first. The raw text is kept in `voice_actors_raw`;
  `work_voice_actors.position` is the name's 0-based index in that order.
- Sizes: `^([0-9]+(\.[0-9]+)?)\s*(B|KB|MB|GB|TB)$`, case-insensitive, with
  1024-based units, truncated to an integer. Non-empty text that does not match
  is an `invalid_size` error; the row still imports.
- Dates: an Excel date serial or date-time cell becomes `YYYY-MM-DD`. Text that
  matches `YYYY-MM-DD` with an optional ` HH:MM:SS` or `THH:MM:SS(.fff)` keeps
  the date part, and `YYYY年MM月DD日` (zero-padded) becomes `YYYY-MM-DD`.
  Other text, such as `2024/01/02` or `100-01-01`, is kept with an error. Read
  the workbook with raw cell values, so a cell's number format never changes
  the result. Raw values carry no cell type, so in a workbook any
  `DLsite_saledate` value that is digits with an optional fraction, from `1` to
  `2958465` (9999-12-31), is a serial in the workbook's date system (1900 or
  1904). Legacy database text is never read as a serial.

## Workbook Input

- The first worksheet; row 1 is the header. Headers match by trimmed name, in
  any order. Every column below is required; a missing one fails the import
  with `missing_columns`. Extra columns, such as `File_LRCSize`, are ignored.

  | Column | Field |
  | --- | --- |
  | `DLsite_RJcode` | `code` |
  | `Links_mega` | links |
  | `DLsite_saledate` | `sale_date` |
  | `DLsite_CV` | `voice_actors_raw` |
  | `DLsite_title` | `title` |
  | `DLsite_Remark` | `note` |
  | `DLsite_Type` | `work_type` |
  | `DLsite_Club` | `circle` |
  | `DLsite_TAG` | `tags_raw` |
  | `File_SourceSize` | `archive_size_raw`, `archive_size_bytes` |
  | `File_MP3Size` | `mp3_size_raw`, `mp3_size_bytes` |

- Rows whose cells are all empty are skipped and not counted.
- `Links_mega` is JSON: an object whose keys are link groups, each an array of
  `{"FileNames": file name, "MEGALinks": URL, "Size": size}`. `Size` is a
  non-negative integer or a string of digits. Read groups in document order (a streaming decoder, not a
  Go map). Errors:
  - Not JSON, or not an object: `invalid_mega_json`. The work's existing links
    stay as they are.
  - A group that is not an array: `invalid_mega_group`; the group is skipped.
  - An item that is not an object or lacks a valid `FileNames`, `MEGALinks`, or
    `Size`:
    `invalid_mega_link_item`; the item is skipped.
  - An empty cell means an empty link set.
- A code that appears again later in the same file: `duplicate_work_code`; the
  later row is skipped, and its other row errors are not recorded.
- Size target: a workbook of 100,000 rows and 300,000 links imports in well
  under a minute.

## Sync Engine

`importer.Run` drives every import, from the web UI or the CLI.

1. Sniff the file: a ZIP (`PK\x03\x04`) is a workbook, `SQLite format 3\x00` is
   a legacy database; anything else returns `ErrUnsupportedFile` and records
   nothing (the upload handler sniffs first and answers `415`). Hash and size
   it.
2. In one short transaction, refuse with `ErrImportRunning` if any `imports`
   row is `running`; otherwise insert this import as `running` and commit. From
   here on, every outcome ends the row as `completed` or `failed`. Before that
   transaction, `Run` also refuses at once when an import already runs on the
   same `*store.DB` in this process, or when the read pool sees a `running`
   row, so a second import never waits for the writer an import holds.
   The first progress report (phase `reading`) carries the new import id.
3. Open the source and check its headers or schema. Failure ends the import as
   `failed` with `unreadable_file` or `missing_columns`.
4. One write transaction (`BEGIN IMMEDIATE`) for everything below. Count the
   active works first (`active_before`). For each source row:
   - Parse and normalize; write row errors to `import_errors` (at most 50,000
     per import; later errors are only counted).
   - New code: insert, with `first_import_id`, `last_import_id`, and
     `changed_revision` set to this import. Bucket: inserted.
   - Known code: always set `last_import_id` and `source_row`. If
     `is_deleted = 1`, clear it and set `changed_revision`. Bucket: restored.
     Otherwise, if any stored field or the link set changed, bucket updated;
     else unchanged. Each work lands in exactly one bucket.
   - Voice actor rows are rewritten only when `voice_actors_raw` changed.
   - Links: unless the JSON root was invalid, compare `set_hash` with the
     active set. On a difference, soft-delete the active rows
     (`deleted_import_id`, `deleted_at`), insert the new ones, count a link set
     change, and recompute `link_count`, `link_bytes`, `size_bytes`, and
     `downloaded_link_count`. Each new row takes `downloaded_at` as described
     under [`download_links`](#download_links). Queued download items keep
     pointing at the old rows; the scheduler fails them with `link_removed`.
   - A change to `title`, `circle`, or `size_bytes` sets `changed_revision`.
   - Report progress every 500 rows and check for cancellation. `Total` is
     the row count a legacy database reports, or for a workbook the last row
     of the sheet's `<dimension>` minus the header; `0` when the workbook has
     none (files written by excelize carry only `A1`).
     An unknown `Total` stays `0` until the last report of the phase, which
     carries the final row count as both `Done` and `Total`.
   - An inserted work with a non-empty link set counts as a link set change.
5. Full sync (on by default): the works to remove are the active ones whose
   `last_import_id` is not this import. If there are any, and
   `allow_large_removal` is off, and `removed * 100 > threshold * active_before`,
   roll back and fail with `large_removal` and the message
   `would remove N of M works (P%)`, where `P` is `N * 100 / M` rounded down.
   A source with no data rows always fails with `empty_source` under full
   sync. Otherwise soft-delete them and set `changed_revision`. A removed
   work's links stay active, so a later restore with the same links is not a
   link set change. A restore clears `deleted_at`.
6. Finish inside the same transaction: set `status = completed`, the counts,
   `index_changed` (works whose `changed_revision` is this import), and
   `finished_at`. Commit. The commit of a large import takes seconds (it
   writes the transaction to the WAL and checkpoints it), so `finished_at` is
   set again right after it, best effort.
7. Any error after step 2: roll back, then set `status = failed`, `error_code`,
   `message`, `finished_at`, with counts left at zero.

Error codes on `imports.error_code`: `unreadable_file`, `missing_columns`,
`empty_source`, `large_removal`, `canceled`, `interrupted`, `internal`. When `serve` starts, it marks every `running` row `failed` with
`interrupted`.

Row error types: `missing_work_code`, `duplicate_work_code`,
`invalid_sale_date_format`, `invalid_size`, `invalid_mega_json`,
`invalid_mega_group`, `invalid_mega_link_item`. `raw_value` is cut to 2,000
characters.

## Index Revision

- Current revision: `COALESCE(MAX(changed_revision), 0)` over `works`.
- `entryCount`: active works.
- `updatedAt`: `finished_at` of the import whose id is the revision; `null`
  when the revision is `0`.

Because an import commits its works and its own `finished_at` in one
transaction, a reader never sees a revision without its time. Right after the
commit that time moves forward once, to the end of the commit. Import ids only
grow (`AUTOINCREMENT`), so the revision never decreases and is never reused. An
import that changes no index-visible field leaves the revision where it was.

## Legacy Import

A DLTreeDownloader-SQLite database (`schema_meta.schema_version = '1'`) imports
through the same engine, opened read-only:

- Works: `works` rows with `is_deleted = 0`, ordered by `id`. `work_code`,
  `title`, `tags_raw`, `sale_date`, `voice_actor_raw`, `note`, `work_type`,
  `circle_raw`, `archive_size_raw`, `mp3_size_raw`, `source_row_number` map to
  the same fields; sizes are parsed again from the raw text.
- Links: active `download_links` of the work, ordered by `link_group`,
  `link_order`, `id`; `mega_url` becomes `url`. A link with an empty file name
  or URL, or a negative size, is an `invalid_mega_link_item` and is skipped.
  Legacy links keep their group (`C`), so the first workbook import after a
  legacy import rewrites each work's link set once; `downloaded_at` carries
  over by URL.
- Row numbers in errors are the legacy `works.id`.
- Downloads: when the legacy `downloads` table has a row with
  `status = 'completed'` for a work, every active link of that work whose
  `downloaded_at` is `NULL` gets the newest such row's `requested_at`
  (normalized to RFC 3339 UTC; a time without a zone is read as UTC, and a
  value that does not parse is ignored), and `downloaded_link_count` is
  recomputed. The
  legacy table records whole works, not links, so this is the closest match.
- Any other schema version is `unreadable_file`.
