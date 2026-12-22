# DLTree

DLTree is a self-hosted web app that imports DL tree workbooks into SQLite,
lists every work in a web UI, manages a MEGAcmd login, downloads works through
a persistent queue, and serves the read-only
[Work Index API](docs/design/work-index-api.md) that Kikoto reads.

The architecture and API contracts are in [docs/design](docs/design/README.md).

## Development

```bash
make dev-backend    # Go server on 127.0.0.1:7648, data under .dev/
make dev-frontend   # Vite on 127.0.0.1:5173, proxies /api and /work-index
make check          # sensitive-data, backend, and frontend checks
```

To refuse commits that hold real data, enable the optional
[pre-commit hook](docs/design/deployment.md#sensitive-data-check).

MEGA works only in the Docker image or on Linux. On native Windows the
development server runs without it: the MEGA account and downloads say that
they are unavailable, and everything else works. See
[Native Windows](docs/design/deployment.md#native-windows).
