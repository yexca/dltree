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
| MEGA       |                                                   |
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
  and every 15 seconds otherwise.
- Header: the page title (h1, serif) and the page's own actions at the end. No
  description line.
- Below 1024px: a top bar with a menu button that opens the sidebar as a sheet.
- Widths: Works fills the page; every other page is one centered column
  (max 56rem).
- `/` focuses the Works search from anywhere.

Routes (history API, no hash; a small router of our own, no dependency):

| Path | Page |
| --- | --- |
| `/` | Overview |
| `/works` | Works (query string holds the list state) |
| `/imports` | Imports |
| `/imports/:id` | Import detail |
| `/mega` | MEGA |
| `/settings` | Settings |
| `/sign-in` | Sign-in (only when `authRequired` and not authenticated) |

On start the app calls `GET /api/session`. A `401` from any call sends the user
to `/sign-in` and back to the page afterwards.

## Pages

### Overview

- A row of four stat tiles: Active works, Removed works, Files (count and total
  size), Index revision (with "updated" relative time).
- Last import card: file name, relative time, status badge, the counts that
  are not zero (inserted, updated, restored, removed, errors), a link to its
  detail. Empty state: "No imports yet" and a primary "Import a workbook"
  button to `/imports`.
- MEGA card: a status badge (Signed in as …, Signed out, MEGAcmd missing) and a
  link to `/mega`. Loads `GET /api/mega/status` on its own, so a slow MEGAcmd
  never holds the page.
- Work Index card: the base URL to give Kikoto (`window.location.origin`) with
  a copy button, and access state: Open, or "Token required (n tokens)", linking
  to Settings.

### Works

- Toolbar: search input (debounced 250 ms), status segmented control (Active,
  Removed, All), Type select (from `/api/works/types`), sort select with an
  order toggle, and the result count at the end.
- Active `circle` and `voiceActor` filters show as removable chips under the
  toolbar.
- Table: Code (mono), Title with a second muted line "circle · voice actors",
  Type, Sale date, Size, Files, Updated. Removed works are muted with a
  Removed badge. Long text truncates with a title tooltip. Header cells sort.
- Pager: page size (25, 50, 100), previous and next, page numbers with gaps.
- All list state lives in the URL query (`q`, `status`, `type`, `circle`,
  `voiceActor`, `sort`, `order`, `page`, `pageSize`, `work`), so Back, reload,
  and shared links restore the view. Defaults are left out of the URL.
- Selecting a row sets `work=<code>` and opens the detail drawer: a 30rem panel
  beside the table on wide screens, a full-height sheet on narrow ones; Esc and
  the close button clear `work`.
- Drawer content: the code with a copy button; the title (serif); badges for
  type and Removed; a definition list (circle and each voice actor are buttons
  that set the list filter; sale date; tags; note; archive size; MP3 size;
  first and last import as links; changed revision); and Files: file name
  (mono), size, a copy-link icon button per file, the total, and "Copy all
  links". Downloads come in v2; no download control in v1.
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

### MEGA

- Status card: MEGAcmd version or "Not installed" (with the missing commands),
  the account line, and storage as a bar with used / total. A Refresh icon
  button (`?refresh=1`).
- Signed out: a sign-in form with email, password, and a 2FA code field that
  appears when the server answers `mega_2fa_required` (with the password kept)
  or when "I have a 2FA code" is chosen. Signing in can take half a minute; the
  button shows progress and the form stays disabled.
- Signed in: a "Sign out of MEGA" outline-destructive button with a confirm
  dialog.

### Settings

- Work Index API: the base URL with copy; the tokens table (name, `…hint`,
  created, last used, Revoke with confirm); "Create token" opens a dialog for a
  name and then shows the token once with a copy button and a warning that it
  will not be shown again. When `envToken` is true, a read-only row "From
  environment".
- Import: the large-removal threshold (number input, percent, 1 to 100) and
  Save.
- About: version.

### Sign-in

A centered card with the wordmark, a password field, and Sign in.

## Code Organization

```text
frontend/src/
  app/          App, router, shell (sidebar, header), theme mode, session gate
  pages/        Overview, Works, Imports, ImportDetail, Mega, Settings, SignIn
  features/     works/ (list state <-> URL, table, drawer), imports/ (upload, job polling)
  components/ui primitives copied from Kikoto
  lib/          api client (fetch wrapper, X-DLTree-Request header, error type), format (bytes, dates, numbers), i18n setup
  i18n/en.json  every UI string
```

- `lib/api.ts` holds typed functions for every route in the Admin API and the
  response types; pages never call `fetch` directly.
- Package manager: npm, as in Kikoto, with a committed `package-lock.json`.
  Node 24 (`.nvmrc`).
- Tests (Vitest): the works URL-state parser and serializer, the byte and date
  formatters, the API error mapping. No browser tests in v1.
- Dev: `npm run dev` serves on 127.0.0.1:5173 and proxies `/api` and
  `/work-index` to `127.0.0.1:7648`. `VITE_MOCK=1` turns on a dev-only mock of
  the Admin API (a Vite plugin with synthetic data) so the UI can be built
  before the server lands; the mock never ships in the build.
