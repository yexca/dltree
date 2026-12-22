# Web UI

A single-page app in `frontend/`: React 19, TypeScript, Vite, Tailwind CSS v4,
lucide-react icons, i18next. It talks only to the [Admin API](admin-api.md).

## Visual Direction

Kikoto's Anthropic preset with its Original (default) accent, and nothing else:
no preset picker, no palette picker, no custom hue. Light, dark, and system
modes stay.

Take from Kikoto's frontend, and trim to what DLTree uses:

- Tokens: the `:root` and `.dark` blocks of its stylesheet (background, card,
  popover, primary, secondary, muted, accent, destructive, the success,
  warning, info, error families, border, input, ring, radius, control sizes,
  shadows, `--font-sans`, `--font-heading`). Drop preset and palette selectors,
  player, glass, and native-shell variables.
- Its Tailwind color and radius mapping onto those tokens.
- Its UI primitives: button, icon-button, card, badge,
  input, field, checkbox, switch, dialog, skeleton, toast. Copy and simplify;
  do not import from Kikoto.
- Rules from Kikoto's design guide: Semantic Tokens (status
  color means state, never identity), Action Hierarchy, Helper Text (avoid
  explanatory text; the layout explains), Failure and Recovery.

Type: page titles and the wordmark use `--font-heading` (serif); everything else
`--font-sans`. Codes, hashes, and file names use a monospace stack. Numbers in
tables are tabular and right-aligned.

## Shell

```text
+------------+---------------------------------------------------+
| DLTree     |  Works                                [actions]   |
|            +---------------------------------------------------+
| Overview   |                                                   |
| Works      |                  page content                     |
| Imports  * |                                                   |
| Downloads *|                                                   |
| Settings   |                                                   |
|            |                                                   |
| ---------- |                                                   |
| [theme]    |                                                   |
| Sign out   |                                                   |
| v0.1.0     |                                                   |
+------------+---------------------------------------------------+
```

- Desktop (1024px and up): a fixed 15rem sidebar with the wordmark, five
  destinations (icon and label), and a footer with the theme switch
  (light / dark / system, a three-way segmented control), Sign out when a
  password is configured, and the version.
- `*` A running import shows a small spinner and its percent beside Imports,
  from `GET /api/jobs?active=true` polled every 2 seconds while one is active
  and every 15 seconds otherwise. Beside Downloads, the count of queued and
  running items (a spinner while any runs, a pause icon while paused), from
  `GET /api/downloads/queue` on the same schedule.
- Header: the page title (h1, serif) and the page's own actions at the end. No
  description line.
- Below 1024px: a top bar with a menu button that opens the sidebar as a sheet.
- Widths: every page is one centered column, 80rem at most, so the page edges
  stay put from one page to the next. On Works it holds the table and the
  drawer beside it.
- `/` focuses the Works search from anywhere.

Routes (history API, no hash; a small router of our own, no dependency):

| Path | Page |
| --- | --- |
| `/` | Overview |
| `/works` | Works (query string holds the list state) |
| `/imports` | Imports |
| `/imports/:id` | Import detail |
| `/downloads` | Downloads |
| `/downloads/:id` | Download detail |
| `/settings` | Settings |
| `/mega` | Goes to `/settings`, for older links |
| `/sign-in` | Sign-in (only when `authRequired` and not authenticated) |

On start the app calls `GET /api/session`. A `401` from any call sends the user
to `/sign-in` and back to the page afterwards.

## Pages

### Overview

- Attention list first: what will not get better without the administrator, one
  line each with its explanation and a link to the page that deals with it.
  In this order:
  1. Downloads unavailable, with the queue status `message`.
  2. The queue paused by itself, with the reason, what to do before Resume, and
     the link the [Downloads](#downloads) notice gives (Downloads for the
     transfer quota).
  3. A MEGAcmd problem (`message` in MegaStatus), unless the queue is paused
     with `mega_unavailable`.
  4. The last import failed, with its reason.
  5. Failed downloads a retry can still help: the `total` of `view=unresolved`.
  6. Row errors of the last import, when it completed.

  A pause by hand is a choice and public links need no MEGA account, so neither
  a manual pause nor a signed-out MEGA is listed. With nothing to list, one line
  says "Nothing needs attention", once every source has answered; items show as
  they become known. A source that fails shows "Some checks failed" with Retry.
- Three stat tiles: Works (active, with the removed count when not zero), Files
  (count and total size), Downloaded (out of all files that are not `.par2`
  files).
- Downloads card: the queue state (Running, Paused with its reason, Idle,
  Unavailable) and the running and queued item counts, live from the shell's
  queue poll, and a link to `/downloads`.
- Last import card: file name, status badge, relative time, the counts that
  are not zero (inserted, updated, restored, removed, errors), a link to its
  detail. Empty state: "No imports yet" and a primary "Import a workbook"
  button to `/imports`.
- MEGA card: a status badge (Signed in as …, Signed out, MEGAcmd missing) and a
  link to Settings. `GET /api/mega/status` loads on its own, so a slow MEGAcmd
  never holds the page.
- Work Index card: the base URL to give Kikoto (`window.location.origin`) with
  a copy button, access state (Open, or "Token required (n tokens)"), the index
  revision with its relative time, and a link to Settings.
- `GET /api/overview` and the failed downloads load again when the shell's polls
  show that an import started or finished, or that the running or queued item
  count changed.

### Works

- Toolbar: search input (debounced 250 ms), status segmented control (Active,
  Removed, All), Type select (from `/api/works/types`), Download select (Any,
  Not downloaded, Partly downloaded, Downloaded, In queue), sort select with
  an order toggle, and the result count at the end.
- Active `circle` and `voiceActor` filters show as removable chips under the
  toolbar.
- Table: a checkbox, Code (mono), Title with a second muted line
  "circle · voice actors", Type, Sale date, Size, Files, Updated. Files shows
  `downloaded / total`, counting files that are not `.par2` files
  (`downloadedLinkCount` out of `linkCount - par2LinkCount`), with a check
  icon when complete. While `downloadActive` it shows a spinner, or a pause
  icon when the queue is paused and nothing runs. Where the table is too narrow
  for the Files column, the same text and icon are a second line under Size.
  Beside the drawer, Sale date and Updated give their room to the title.
  Removed works are muted with a Removed badge. Long text truncates with a
  title tooltip. Header cells sort, and the header stays in view while the
  page scrolls.
- The list reloads by itself when the queue's running or queued count changes
  and when an import starts or finishes (the types too). Rows dim only while
  they answer earlier filters or an earlier page, and a failed reload keeps
  them.
- Selection: the checkbox column and a header checkbox for the page. The
  selection is a set of codes kept in memory across pages and filters (not in
  the URL), at most 500. While it is not empty, a bar floats at the bottom of
  the list, so no row moves when it appears: a Clear icon button, "n
  selected", and a primary Download. Once the whole page is selected and the
  filters match more works, it also offers "Select all n" ("Select the first
  500" past the limit), which reads the matching works in the list's order.
- Download opens a confirm dialog: works, files, and size still to download
  (from the selected rows' counts and `linkBytes`; `.par2` files are left out,
  as the request leaves them out, and the size of a work that has some
  downloaded files or `.par2` files is its share by file count, marked as an
  estimate), the free space and pending bytes from QueueStatus, and Download.
  The result toasts the queued count and lists skipped works with their reason;
  queued works leave the selection. A `507` or `503` shows its message in the
  dialog.
- Pager: page size (25, 50, 100), previous and next, page numbers with gaps.
- All list state lives in the URL query (`q`, `status`, `type`, `download`,
  `circle`, `voiceActor`, `sort`, `order`, `page`, `pageSize`, `work`), so
  Back, reload, and shared links restore the view. Defaults are left out of
  the URL.
- Selecting a row sets `work=<code>` and opens the detail drawer: a 30rem panel
  beside the table on wide screens, a full-height sheet on narrow ones; Esc and
  the close button clear `work`.
- Drawer content, in order: the code with a copy button; the title (serif,
  marked `lang="ja"` so Japanese text gets a serif font too); badges for type
  and Removed; the circle, then the voice actors, each a button that sets the
  list filter; Files; Details, a definition list (sale date; tags; note;
  archive size; MP3 size; first and last import as links; changed revision);
  and Downloads.
- Files: the heading shows the file count, or `downloaded / total` as in the
  table once any file is downloaded. Per file a checkbox, the file name
  (mono), size, its state (a Downloaded badge with the date in a tooltip,
  Queued, a percent while running, or else a `par2` outline badge for a
  `.par2` file, with a tooltip that it is a recovery file), and a copy-link
  icon button; then the total, "Copy all links", and a primary
  "Download (size)" for the checked files. Files not yet downloaded, not in
  the queue, and not `.par2` files start checked; a `.par2` file can still be
  checked by hand. Download sends `linkIds` for the checked files without a
  dialog, shows the toast, and refreshes the drawer, which then polls the work
  every 2 seconds while any of its files is queued or running. It also reloads
  when the queue's counts change.
- Downloads: the work's finished downloads
  (`GET /api/downloads?work=<code>&view=history`, latest 5) with status and a
  link to each.
- Loading uses skeleton rows; an error replaces the table with a retry card
  while the toolbar stays usable.

### Imports

- Upload card: a drop zone and file button accepting `.xlsx`, `.sqlite3`,
  `.db`; the selected file's name and size; a switch "Remove works missing
  from this file" (on); a checkbox "Allow large removal" (off; disabled while
  the switch is off; its label shows the threshold, "more than 10%"); a
  primary Import button.
- Upload progress from `XMLHttpRequest` upload events, then the job's phase
  and rows (`done / total`) from `GET /api/jobs/{id}` every second. On finish:
  a toast, the result inline, and the history refreshes. A `large_removal`
  failure shows its message and a "Retry with large removal allowed" action
  that re-sends the same file.
- History table: started (relative), file, kind (Workbook, Legacy database),
  status badge, duration, inserted, updated, removed, errors. A row opens
  `/imports/:id`.
- Import detail: the summary (options, times, every count) and the errors
  table (row, code, type, message, raw value cut to one line and expandable),
  with a type filter, paging, and "Download CSV".

### Downloads

- Header: the queue state badge (Running, Idle, or Paused by you) and Pause or
  Resume (the queue's state decides which).
- Queue notice, only when the queue cannot move by itself. After an automatic
  pause it replaces the badge: the reason in words (disk space low, MEGA
  transfer quota, MEGAcmd unavailable, MEGA signed out), what to do before
  Resume, and a link to Settings, where that is done (none for the transfer
  quota). When `available` is false, an error with its `message` replaces the
  counts.
- Queue summary, one strip: running and queued item counts, pending size, and
  the disk as a bar of used / total with the minimum free space marked.
- Active list (`view=active`, polled every 2 seconds while not empty, else
  every 15). A download with a running item shows the code (mono) and title,
  the folder (mono, muted), a progress bar of `doneBytes / totalBytes` with the
  file counts, a status badge, and Cancel (with a confirm). The others wait
  under "Queued", one line each: code, title, file count (`completed / total`
  when partly finished), size, Cancel. Five waiting ones show until the list
  is opened. Every row expands to its items: file name, size, status badge,
  percent while running. A row's title opens `/downloads/:id`.
- Failed list (`view=unresolved`), only when there are any: code, title, the
  reasons from `errorCodes` in words, how many files failed (not on a phone),
  when, and Retry. Retry all retries the listed ones in order and stops at the
  first refusal. Five show until the list is opened.
- History table (`view=history`, paged), with a result filter (`status`):
  finished (relative), code, title, status badge, files (`completed / total`),
  size, duration (from `startedAt`; a dash when nothing started). A row opens
  `/downloads/:id`.
- Download detail: the summary (work as a link to `/works?work=<code>`,
  folder, times, counts) and the items table (position, file name, size,
  status, attempts, error code, message cut to one line and expandable).
  Retry (when any item failed or was canceled) and Cancel (while active) in
  the header. A `running` download with no running item shows Paused while the
  queue is paused, else Queued.

### Settings

- MEGA, first because other pages link here for the account: the MEGAcmd
  version or "MEGAcmd missing" (with the missing commands), the account line,
  and storage as a bar with used / total. The header shows when the status was
  checked and a Refresh icon button (`?refresh=1`). It loads on its own, so a
  slow MEGAcmd never holds the other cards.
  - Signed out: "Sign in" opens a dialog with email, password, and a 2FA code
    field that appears when the server answers `mega_2fa_required` (with the
    password kept) or when "I have a 2FA code" is chosen. Signing in can take
    half a minute; the button shows progress, and the dialog stays open and
    disabled until it ends.
  - Signed in: a "Sign out of MEGA" outline-destructive button with a confirm
    dialog. While download items run, the dialog says they stop and the queue
    pauses.
- Work Index API: the base URL with copy; the tokens table (name, `…hint`,
  created, last used, Revoke with confirm); "Create token" opens a dialog for a
  name and then shows the token once with a copy button and a warning that it
  will not be shown again. When `envToken` is true, a read-only row "From
  environment".
- Import: the large-removal threshold (number input, percent, 1 to 100) and
  Save.
- Downloads: concurrent downloads (1 to 8), folder template (mono text input
  with the variables as buttons that insert themselves, and a live preview
  from `GET /api/downloads/folder-preview`, debounced 250 ms, showing the
  rendered folder or the validation message), minimum free space (in GB, with
  enough decimals to keep the stored megabytes), and Save. Each card saves only
  its own section.
- About: version.

### Sign-in

A centered card with the wordmark, a password field, and Sign in.

## Code Organization

```text
frontend/src/
  app/          App, router, shell (sidebar, header), theme mode, session gate
  pages/        Overview, Works, Imports, ImportDetail, Downloads, DownloadDetail, Settings, SignIn
  features/     works/ (list state <-> URL, table, drawer, selection), imports/ (upload, job polling),
                downloads/ (queue polling, progress, request dialog), overview/ (attention list),
                mega/ (account card, sign-in dialog), settings/ (minimum free space units)
  components/   page parts shared across pages (page header, detail rows, copy button); ui/ primitives copied from Kikoto
  lib/          api client (fetch wrapper, X-DLTree-Request header, error type), hooks (useQuery, usePolling,
                useInterval), format (bytes, dates, numbers), i18n setup
  i18n/en.json  every UI string
```

- `lib/api.ts` holds typed functions for every route in the Admin API and the
  response types; pages never call `fetch` directly.
- Imports point down, `pages -> features -> components -> lib`, and lint refuses
  the other way. `app/` composes the pages; features and pages use only its
  router, session, and job hooks.
- Page data loads with `useQuery`; a page that reloads on a timer adds
  `useInterval`, and one that follows a value the shell already polls reloads
  with `useOnChange`. A poll whose next wait depends on the answer (the active
  job, the download queue, a followed import job) uses `usePolling`. Lint bans
  `setTimeout` and `setInterval` outside `lib/hooks.ts` and a short list of
  UI timers.
- Package manager: npm, as in Kikoto, with a committed `package-lock.json`.
  Node 24 (`.nvmrc`).
- Tests (Vitest): the works URL-state parser and serializer, the byte and date
  formatters, the API error mapping, the works selection (page toggle, the
  500 cap, removal after a request), the drawer's default file selection, the
  download status shown while the queue is paused, and the minimum free space
  units.
  No browser tests.
- Dev: `npm run dev` serves on 127.0.0.1:5173 and proxies `/api` and
  `/work-index` to `127.0.0.1:7648`, keeping the browser's `Host` for the
  server's [host and origin checks](overview.md#security-model).
  `VITE_MOCK=1` turns on a dev-only mock of the Admin API (a Vite plugin with
  synthetic data), so the UI runs without the server; the mock never ships in
  the build.
