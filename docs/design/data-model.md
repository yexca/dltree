# DLTree: Data Model and Import

The schema is [`backend/migrations/0001_init.sql`](../../backend/migrations/0001_init.sql)
plus `0002_downloads.sql` (the download columns and tables below),
`0003_par2.sql` (`download_links.is_par2` and `works.par2_link_count`), and
`0004_work_types.sql` (`work_type_aliases` and `works.work_type_raw`).
This page gives the rules the columns follow. Times are RFC 3339 UTC text.
Booleans are `0`/`1` integers.

## Tables

| Table | Holds |
| --- | --- |
| `imports` | One row per import attempt, its options, status, and counts. Its `id` is also the index revision an import creates. A rewrite of index-visible values outside an import records itself here too ([Work Types](#work-types), [Voice Actors](#voice-actors)). |
| `import_errors` | Row-level problems an import found. Deleted with their import. |
| `works` | One row per work code ever imported. Soft-deleted when a full-sync import no longer lists it. |
| `work_type_aliases` | Spellings of a work type and the canonical value each stands for ([Work Types](#work-types)). Filled by migrations. |
| `voice_actors`, `work_voice_actors` | Voice actor names split from `works.voice_actors_raw`, in source order ([Voice Actors](#voice-actors)). |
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
| `title`, `circle`, `voice_actors_raw`, `tags_raw`, `note` | Normalized text (below). `circle` is the whole `DLsite_Club` cell; it is never split. |
| `work_type`, `work_type_raw` | `work_type_raw` is the normalized `DLsite_Type` text; `work_type` is its canonical value ([Work Types](#work-types)). Everything that shows, filters, or serves a type reads `work_type`. |
| `sale_date` | `YYYY-MM-DD` when the cell is a date or a date-time; otherwise the trimmed text, with an `invalid_sale_date_format` row error. |
| `archive_size_raw/_bytes`, `mp3_size_raw/_bytes` | Raw text and parsed bytes (below). Bytes are `NULL` when the text does not parse. |
| `link_count`, `link_bytes` | Count and byte sum of the work's active links. Kept in step by the sync engine. |
| `size_bytes` | Display size: the first value above zero of `archive_size_bytes`, `mp3_size_bytes`, `link_bytes`; else `NULL`. The Work Index API serves it as `sizeBytes`. |
| `source_row` | Row number in the last source that listed the work. Not a change. |
| `is_deleted`, `deleted_at` | Set when a full-sync import does not list the work. Cleared when a later import lists it again. |
| `first_import_id`, `last_import_id` | First import that listed the work, and the last one. |
| `changed_revision` | Id of the import that last changed an index-visible field (`code` on insert, `title`, `circle`, `size_bytes`, the voice actor names, `sale_date`, `work_type`) or flipped `is_deleted`. `first_import_id`, which the API serves as `listedRevision`, never changes and is not part of the rule. |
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
| `created_at`, `started_at`, `finished_at` | Created; first item of the current run started (`NULL` before that); latest `finished_at` of its items (`NULL` while one is active). A retry of a finished download clears the last two. |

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
(`download_id, position`), the lists of downloads by status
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
- Voice actors: [Voice Actors](#voice-actors).
- Work types: normalized text, then [Work Types](#work-types).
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

## Voice Actors

Split the raw text on runs of two or more whitespace characters, then on `、`,
`，`, and `,`, then on `/` and `／`; trim each part; drop empties; remove
duplicates keeping the first. The raw text is kept in `voice_actors_raw`;
`work_voice_actors.position` is the name's 0-based index in that order.

A slash does not always separate two people, so a name stays whole when:

- it is a single performer's credit: `N/A`, or a line of the
  [voice actor credits file](#voice-actor-credits-file) (matched without case
  or spaces around the slash);
- any part has no letter, as in a date typed into the cell
  (`2024/01/02 00:00`);
- any part starts with `cv:`, `cv：`, or `cv.`, which pairs a character with
  its performer (`Example character/cv:Name A`);
- any part has an unmatched bracket, as in `Name A（alias／other）`.

Slashes with no name between them are dropped.

Stored rows can predate the slash rule. `serve` and `import` compare them at
startup for every work whose raw text holds a slash, and rewrite those that
differ. Listed works that change move to a new revision, recorded as a
completed `imports` row with source name `Voice actor cleanup`; removed works
are rewritten without moving. Joined names that no work uses any more are
deleted. When every work agrees, nothing is written. Nothing is written while
an import runs either, for the reason given under
[Index Revision](#index-revision); the next start does it.

### Voice Actor Credits File

`$DLTREE_CONFIG_DIR/voice-actor-credits.txt` is an optional, operator-kept
list of credits that hold a slash but name one performer, such as a name
beside its reading (`Name K/Reading K`). It is UTF-8 text with one credit per
line; blank lines, lines starting with `#`, and lines with no slash between
two parts are skipped. `serve` and `import` read it at startup, before the
comparison above, so adding a credit joins its stored names again and removing
one splits them, each at a new revision. A missing file lists nothing; a file
that cannot be read stops startup. Changes take effect at the next start.

## Work Types

Workbooks spell one category of work several ways: Japanese, simplified and
traditional Chinese, and synonyms. `work_type_aliases` maps a spelling to the
canonical value of its category, matched exactly against the normalized text.
A spelling with no row is stored as it is, so no type is ever dropped. A
canonical value is never an alias, so one lookup is enough.

| `work_type` | Category | Spellings it takes in include |
| --- | --- | --- |
| `音声·ASMR` | Voice and ASMR | `ボイス・ASMR`, `聲音·ASMR` |
| `视频` | Video | `動画`, `动画`, `動畫`, `動画·AI` |
| `角色扮演` | Role-playing game | `ロールプレイング` |
| `模拟` | Simulation game | `シミュレーション` |
| `冒险` | Adventure game | `アドベンチャー` |
| `动作` | Action game | `アクション` |
| `射击` | Shooting game | `シューティング` |
| `益智` | Puzzle game | `パズル`, `解谜` |
| `打字` | Typing game | `タイピング` |
| `桌游` | Table game | `テーブル`, `目录` |
| `电子小说` | Digital novel | `デジタルノベル` |
| `其他游戏` | Other game | `その他ゲーム` |
| `CG·插画` | CG and illustration | `CG`, `CG・イラスト` |
| `漫画` | Manga | `マンガ`, `电子漫画` |
| `有声漫画` | Voiced comic | `音声漫画`, `ボイスコミック`, `ボイコミ` |
| `小说` | Novel | `ノベル` |
| `音乐` | Music | `音楽` |
| `声音素材` | Sound material | `音素材` |
| `图片素材` | Image material | `画像素材` |
| `工具／装饰` | Tool and accessory | `ツール／アクセサリ` |
| `其他` | Other | `その他` |

The full list is the rows of `work_type_aliases`. A migration that changes it
also rewrites the stored works from `work_type_raw`. Where listed works change,
it takes a new revision by inserting a completed `imports` row (source name
`Work type cleanup`) and setting their `changed_revision` to its id, as
`0004_work_types.sql` does. Removed works are rewritten without moving.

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
2. Take the [import lock](#import-lock), or refuse at once with
   `ErrImportRunning`; a second import never waits for the first. Mark rows
   that dead imports left `running` as `failed`, then insert this import as
   `running`. From here on, every outcome ends the row as `completed` or
   `failed`, and the lock is released after that.
   The first progress report (phase `reading`) carries the new import id.
3. Make a temporary directory, `dltree-import-*` in `DLTREE_CACHE_DIR`, for the
   parts of a large workbook that are unzipped to disk (at most 2 GiB) and the
   rows of step 4; it is deleted when the import ends. Open the source and
   check its headers or schema. Failure ends the import as `failed` with
   `unreadable_file` or `missing_columns`.
4. Read every source row, parse and normalize it, and write the result to a
   file in the temporary directory. No transaction is open meanwhile, so other
   writers do not wait while a large workbook is parsed. The file keeps the
   rows out of memory, where those of a large workbook would take hundreds of
   megabytes. A source with no data rows fails with `empty_source` under full
   sync.
5. One write transaction (`BEGIN IMMEDIATE`) for everything below. Count the
   active works first (`active_before`). For each row read:
   - Write its row errors to `import_errors` (at most 50,000 per import; later
     errors are only counted).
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
   - A change to `title`, `circle`, `size_bytes`, the voice actor names,
     `sale_date`, or `work_type` sets `changed_revision`. Names are compared
     after splitting, and a new spelling of the same work type changes only
     `work_type_raw`, so neither rewriting counts by itself. `sale_date` is
     compared as stored, so one unparsed text replaced by another counts,
     although the API sends `null` for both.
   - An inserted work with a non-empty link set counts as a link set change.
6. Full sync (on by default): the works to remove are the active ones whose
   `last_import_id` is not this import. If there are any, and
   `allow_large_removal` is off, and `removed * 100 > threshold * active_before`,
   roll back and fail with `large_removal` and the message
   `would remove N of M works (P%)`, where `P` is `N * 100 / M` rounded down.
   Otherwise soft-delete them and set `changed_revision`. A removed work's
   links stay active, so a later restore with the same links is not a link set
   change. A restore clears `deleted_at`.
7. Finish inside the same transaction: set `status = completed`, the counts,
   `index_changed` (works whose `changed_revision` is this import), and
   `finished_at`. Commit. The commit of a large import takes seconds (it
   writes the transaction to the WAL and checkpoints it), so `finished_at` is
   set again right after it, best effort. An import whose row is no longer
   `running` fails here instead and changes nothing.
8. Any error after step 2: roll back, then set `status = failed`, `error_code`,
   `message`, `finished_at`, with counts left at zero.

Steps 4 and 5 (phases `reading` and `applying`) report progress every 500 rows
and check for cancellation. While reading, `Total` is the row count a legacy
database reports, or for a workbook the last row of the sheet's `<dimension>`
minus the header; `0` when the workbook has none (files written by excelize
carry only `A1`). An unknown `Total` stays `0` until the last report of the
phase, which carries the final row count as both `Done` and `Total`. While
applying, `Total` is that final count.

Error codes on `imports.error_code`: `unreadable_file`, `missing_columns`,
`empty_source`, `large_removal`, `canceled`, `interrupted`, `internal`.

Row error types: `missing_work_code`, `duplicate_work_code`,
`invalid_sale_date_format`, `invalid_size`, `invalid_mega_json`,
`invalid_mega_group`, `invalid_mega_link_item`. `raw_value` is cut to 2,000
characters.

### Import Lock

An import can run in the server or in a `dltree import` process, and either can
be killed at any point, which leaves its row `running`. To tell a dead import
from a live one, an import holds an exclusive lock from before its row exists
until the row has its final status. Whoever gets the lock knows that every row
still `running` is dead, marks it `failed` with `interrupted`, and deletes the
temporary directories dead imports left in `DLTREE_CACHE_DIR`:

- every import, before it inserts its own row;
- `serve` and `dltree import` when they start;
- `serve` every 15 seconds while a row is `running`, so the API stops answering
  `import_running` soon after an import is killed.

While the lock is held they leave the rows and the directories alone.

The lock is SQLite's file lock, held by an open exclusive transaction on an
empty database beside the real one, `<database>-import-lock`
(`store.DB.TryLock`). The operating system drops it when the process ends,
also on a kill or a container restart, and it works wherever the database file
itself does. A process id would not survive a container restart, and a
heartbeat would take a slow or suspended import for a dead one; an import could
not write one anyway while its own transaction holds the writer. Do not delete
the file while DLTree runs.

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

An import takes its id before it reads the file and commits its changes under
that id later. Whatever else takes a revision (the
[voice actor](#voice-actors) rewrite) therefore checks, inside its own write
transaction, that no import is `running`. A higher revision committed in
between would move a syncing client past the import's changes before they
exist, and it would never see them.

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
