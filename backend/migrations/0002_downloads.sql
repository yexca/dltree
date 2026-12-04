-- DLTree schema v2: downloads. See docs/design/data-model.md#downloads-and-download_items
-- and docs/design/downloads.md for the rules behind each column.

ALTER TABLE works ADD COLUMN downloaded_link_count INTEGER NOT NULL DEFAULT 0;

ALTER TABLE download_links ADD COLUMN downloaded_at TEXT;

CREATE TABLE downloads (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    work_id INTEGER NOT NULL REFERENCES works(id),
    folder TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'completed', 'failed', 'canceled')),
    total_bytes INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT
);

CREATE INDEX downloads_status ON downloads(status, id);
CREATE INDEX downloads_work ON downloads(work_id, status);

CREATE TABLE download_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    download_id INTEGER NOT NULL REFERENCES downloads(id) ON DELETE CASCADE,
    link_id INTEGER NOT NULL REFERENCES download_links(id),
    position INTEGER NOT NULL,
    file_name TEXT NOT NULL,
    size_bytes INTEGER NOT NULL CHECK (size_bytes >= 0),
    status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'completed', 'failed', 'canceled')),
    attempts INTEGER NOT NULL DEFAULT 0,
    exit_code INTEGER,
    error_code TEXT CHECK (error_code IN ('link_removed', 'link_unavailable', 'mega_failed', 'stalled')),
    message TEXT,
    started_at TEXT,
    finished_at TEXT
);

CREATE INDEX download_items_queue ON download_items(status, download_id, position);
CREATE INDEX download_items_link ON download_items(link_id, status);
CREATE INDEX download_items_download ON download_items(download_id, position);
