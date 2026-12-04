-- DLTree schema v1. Times are RFC 3339 UTC text, e.g. 2026-01-01T00:00:00Z.
-- See docs/design/data-model.md for the rules behind each column.

CREATE TABLE imports (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('xlsx', 'legacy_sqlite')),
    source_name TEXT NOT NULL,
    source_size INTEGER,
    source_sha256 TEXT,
    trigger TEXT NOT NULL CHECK (trigger IN ('web', 'cli')),
    full_sync INTEGER NOT NULL CHECK (full_sync IN (0, 1)),
    allow_large_removal INTEGER NOT NULL DEFAULT 0 CHECK (allow_large_removal IN (0, 1)),
    status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'failed')),
    error_code TEXT,
    message TEXT,
    started_at TEXT NOT NULL,
    finished_at TEXT,
    total_rows INTEGER NOT NULL DEFAULT 0,
    inserted_works INTEGER NOT NULL DEFAULT 0,
    updated_works INTEGER NOT NULL DEFAULT 0,
    unchanged_works INTEGER NOT NULL DEFAULT 0,
    restored_works INTEGER NOT NULL DEFAULT 0,
    removed_works INTEGER NOT NULL DEFAULT 0,
    link_sets_changed INTEGER NOT NULL DEFAULT 0,
    error_count INTEGER NOT NULL DEFAULT 0,
    index_changed INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX imports_status ON imports(status);

CREATE TABLE import_errors (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    import_id INTEGER NOT NULL REFERENCES imports(id) ON DELETE CASCADE,
    row_number INTEGER,
    work_code TEXT,
    error_type TEXT NOT NULL,
    message TEXT NOT NULL,
    raw_value TEXT,
    created_at TEXT NOT NULL
);

CREATE INDEX import_errors_import ON import_errors(import_id, id);
CREATE INDEX import_errors_import_type ON import_errors(import_id, error_type);

CREATE TABLE works (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code TEXT NOT NULL UNIQUE,
    title TEXT,
    circle TEXT,
    voice_actors_raw TEXT,
    tags_raw TEXT,
    sale_date TEXT,
    work_type TEXT,
    note TEXT,
    archive_size_raw TEXT,
    archive_size_bytes INTEGER,
    mp3_size_raw TEXT,
    mp3_size_bytes INTEGER,
    link_count INTEGER NOT NULL DEFAULT 0,
    link_bytes INTEGER NOT NULL DEFAULT 0,
    size_bytes INTEGER,
    source_row INTEGER,
    is_deleted INTEGER NOT NULL DEFAULT 0 CHECK (is_deleted IN (0, 1)),
    deleted_at TEXT,
    first_import_id INTEGER NOT NULL REFERENCES imports(id),
    last_import_id INTEGER NOT NULL REFERENCES imports(id),
    changed_revision INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX works_code_nocase ON works(code COLLATE NOCASE);
CREATE INDEX works_active_code ON works(is_deleted, code);
CREATE INDEX works_changed_revision ON works(changed_revision);
CREATE INDEX works_last_import ON works(last_import_id);
CREATE INDEX works_sale_date ON works(sale_date);
CREATE INDEX works_size ON works(size_bytes);
CREATE INDEX works_updated ON works(updated_at);
CREATE INDEX works_circle ON works(circle);
CREATE INDEX works_type ON works(work_type);

CREATE TABLE voice_actors (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE work_voice_actors (
    work_id INTEGER NOT NULL REFERENCES works(id) ON DELETE CASCADE,
    voice_actor_id INTEGER NOT NULL REFERENCES voice_actors(id),
    position INTEGER NOT NULL,
    PRIMARY KEY (work_id, voice_actor_id)
);

CREATE INDEX work_voice_actors_actor ON work_voice_actors(voice_actor_id, work_id);

CREATE TABLE download_links (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    work_id INTEGER NOT NULL REFERENCES works(id) ON DELETE CASCADE,
    link_group TEXT NOT NULL,
    link_order INTEGER NOT NULL,
    file_name TEXT NOT NULL,
    url TEXT NOT NULL,
    size_bytes INTEGER NOT NULL CHECK (size_bytes >= 0),
    set_hash TEXT NOT NULL,
    first_import_id INTEGER NOT NULL REFERENCES imports(id),
    is_deleted INTEGER NOT NULL DEFAULT 0 CHECK (is_deleted IN (0, 1)),
    deleted_import_id INTEGER REFERENCES imports(id),
    deleted_at TEXT,
    created_at TEXT NOT NULL
);

CREATE INDEX download_links_work_active ON download_links(work_id, is_deleted, link_group, link_order);

CREATE TABLE api_tokens (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    token_hint TEXT NOT NULL,
    created_at TEXT NOT NULL,
    last_used_at TEXT
);

CREATE TABLE admin_sessions (
    id_hash TEXT PRIMARY KEY,
    created_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);

CREATE INDEX admin_sessions_expires ON admin_sessions(expires_at);

CREATE TABLE settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
