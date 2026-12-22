# Frontend Agent Guide

The root [`AGENTS.md`](../AGENTS.md) invariants apply here. Open only the spec
section a change needs; the table at the end lists them.

## Lint Enforces

`.oxlintrc.json` holds these, and each message names the way to use instead:

- Imports point down: `pages -> features -> components -> lib`. Nothing in
  `src/` imports the dev mock.
- UI text goes through i18next; the strings live in `src/i18n/en.json`.
- Semantic color tokens only, no palette classes or literal colors.
- `fetch` only in `src/lib/api.ts`; timers only in `src/lib/hooks.ts` and the
  few files listed for one-off UI timers.
- A file stays under 800 lines, tests aside. A disable comment names its rule.

## Rules

- Status color means state, never identity.
- The types in `src/lib/api.ts` follow the
  [Admin API](../docs/design/admin-api.md); change the spec page and the mock
  in `mock/` (`VITE_MOCK=1`, synthetic data) with the shape.
- Page data loads with `useQuery` (plus `useInterval` to reload on a timer);
  a poll whose next wait depends on the answer uses `usePolling`.
- A label and value in a `<dl>` is `DetailRow` or `DetailItem` from
  `src/components/details.tsx`; add a layout there instead of a local copy.
- UI primitives in `src/components/ui` are copied from Kikoto and simplified.
- Tests are Vitest unit tests for state, formatting, and mapping logic; no
  browser tests.

## Code To Copy

| New | Copy |
| --- | --- |
| Page that loads data | [`ImportDetailPage.tsx`](src/pages/ImportDetailPage.tsx) |
| Write behind a dialog | [`CancelDialog.tsx`](src/features/downloads/CancelDialog.tsx) |
| Write from a button | `QueueControl` in [`DownloadsPage.tsx`](src/pages/DownloadsPage.tsx) |
| State logic with its test | [`state.ts`](src/features/downloads/state.ts), [`state.test.ts`](src/features/downloads/state.test.ts) |

## Which Page To Open

| Change | Page |
| --- | --- |
| Colors, type, primitives | [Visual Direction](../docs/design/web-ui.md#visual-direction) |
| Sidebar, header, theme, session gate | [Shell](../docs/design/web-ui.md#shell) |
| One page's behavior | Its section under [Pages](../docs/design/web-ui.md#pages) |
| Folders, API client, dev server, mock | [Code Organization](../docs/design/web-ui.md#code-organization) |
| A request or response shape | [Admin API](../docs/design/admin-api.md), its resource section |
| Download requests and queue display | [Downloads](../docs/design/downloads.md) |
