# DLTree

DLTree is a self-hosted web app that imports DL tree workbooks into SQLite,
lists every work in a web UI, manages a MEGAcmd login, downloads works through
a persistent queue, and serves the read-only
[Work Index API](docs/design/work-index-api.md) that Kikoto reads.

The architecture and API contracts are in [docs/design](docs/design/README.md).

## Getting Started

DLTree runs from one Docker image, `yexca/dltree` or `ghcr.io/yexca/dltree`,
for `linux/amd64` and `linux/arm64`.

1. Put [`docker-compose.yml`](docker-compose.yml) in a new folder, and
   [`.env.example`](.env.example) beside it under the name `.env`.
2. In `.env`, set `DLTREE_IMAGE=yexca/dltree:latest`.
3. Run `docker compose up -d` and open <http://localhost:7648>.
4. Import a workbook on **Imports**. Public MEGA links download without an
   account; to use yours, sign in on **Settings**.

The port is open to this computer only. Before you publish it on a LAN or behind
a reverse proxy, set `DLTREE_ADMIN_PASSWORD` in `.env`: the web UI controls the
MEGA account. [Compose](docs/design/deployment.md#compose) explains the folders
and the other settings.

To connect Kikoto (v0.12.0 or later), create a token on **Settings** and add a
source of type DLTree;
[Reaching DLTree From Kikoto](docs/design/deployment.md#reaching-dltree-from-kikoto)
says which address to use.

To upgrade, run `docker compose pull`, then `docker compose up -d`. The release
notes are in [`docs/history`](docs/history).

## Development

```bash
make dev-backend    # Go server on 127.0.0.1:7648, data under .dev/
make dev-frontend   # Vite on 127.0.0.1:5173, proxies /api and /work-index
make check          # sensitive-data, docs, commit, backend, and frontend checks
```

To refuse commits that hold real data or lack the commit format, enable the
optional [Git hooks](docs/design/deployment.md#sensitive-data-check).

MEGA works only in the Docker image or on Linux. On native Windows the
development server runs without it: the MEGA account and downloads say that
they are unavailable, and everything else works. See
[Native Windows](docs/design/deployment.md#native-windows).
