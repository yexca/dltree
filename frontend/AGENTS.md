# Frontend Agent Guide

The root [`AGENTS.md`](../AGENTS.md) invariants apply here. Open only the spec
section a change needs; the table at the end lists them.

## Rules

- Every UI string goes through i18next; the strings live in
  `src/i18n/en.json`.
- Semantic color tokens only. Status color means state, never identity.
- Pages call the typed client in `src/lib/api.ts`, never `fetch` directly.
  Its types follow the [Admin API](../docs/design/admin-api.md); change the
  spec page with the shape.
- UI primitives in `src/components/ui` are copied from Kikoto and simplified;
  never import from Kikoto.
- The dev mock in `mock/` (`VITE_MOCK=1`) serves synthetic data shaped like
  the Admin API and never ships in the build. Keep it in step when a shape
  changes.
- Tests are Vitest unit tests for state, formatting, and mapping logic; no
  browser tests.

## Which Page To Open

| Change | Page |
| --- | --- |
| Colors, type, primitives | [Visual Direction](../docs/design/web-ui.md#visual-direction) |
| Sidebar, header, theme, session gate | [Shell](../docs/design/web-ui.md#shell) |
| One page's behavior | Its section under [Pages](../docs/design/web-ui.md#pages) |
| Folders, API client, dev server, mock | [Code Organization](../docs/design/web-ui.md#code-organization) |
| A request or response shape | [Admin API](../docs/design/admin-api.md), its resource section |
| Download requests and queue display | [Downloads](../docs/design/downloads.md) |
