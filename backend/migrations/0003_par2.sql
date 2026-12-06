-- DLTree schema v3: .par2 recovery files. See docs/design/data-model.md#download_links
-- and docs/design/downloads.md#requesting. This column is the one place that
-- says which links are .par2 files.

ALTER TABLE download_links ADD COLUMN is_par2 INTEGER
    GENERATED ALWAYS AS (lower(substr(file_name, -5)) = '.par2') VIRTUAL;

ALTER TABLE works ADD COLUMN par2_link_count INTEGER NOT NULL DEFAULT 0;

UPDATE works SET
    par2_link_count = (SELECT COUNT(*) FROM download_links l
        WHERE l.work_id = works.id AND l.is_deleted = 0 AND l.is_par2),
    downloaded_link_count = (SELECT COUNT(*) FROM download_links l
        WHERE l.work_id = works.id AND l.is_deleted = 0 AND NOT l.is_par2 AND l.downloaded_at IS NOT NULL);
