# DLTree

DLTree imports DL tree workbooks into SQLite, lists every work in a web UI,
manages a MEGAcmd login, and serves the read-only
[Work Index API](docs/design/work-index-api.md) that Kikoto uses to show which
works the list has.

It is a Go and TypeScript rewrite of DLTreeDownloader-SQLite, run with Docker
Compose instead of as a CLI.

## Status

v1 is in development. The design is in [docs/design](docs/design/README.md).

## Development

```bash
make dev-backend    # Go server on 127.0.0.1:7648, data under .dev/
make dev-frontend   # Vite on 127.0.0.1:5173, proxies /api and /work-index
make check          # backend and frontend checks
```
