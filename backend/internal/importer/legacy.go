package importer

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yexca/dltree/backend/internal/store"
)

// legacySource reads a DLTreeDownloader-SQLite database (schema version 1)
// read-only. Works and their links are two ordered queries merged on the
// work id.
type legacySource struct {
	db    *sql.DB
	works *sql.Rows
	links *sql.Rows
	total int

	pending    *legacyLink // the next link row, not yet consumed
	linksEnded bool

	// downloaded maps a legacy work id to the newest requested_at of its
	// completed downloads, as RFC 3339 UTC.
	downloaded map[int64]string
}

type legacyLink struct {
	workID    int64
	group     string
	order     int64
	fileName  sql.NullString
	url       sql.NullString
	sizeBytes sql.NullInt64
}

func openLegacy(ctx context.Context, filePath string) (*legacySource, error) {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return nil, unreadable("the database could not be opened", err)
	}
	uriPath := filepath.ToSlash(abs)
	if !strings.HasPrefix(uriPath, "/") {
		// A Windows path (C:/...) needs a leading slash, or the URI reads
		// the drive as its authority: file:///C:/...
		uriPath = "/" + uriPath
	}
	rawQuery := "mode=ro&_pragma=query_only(1)&_pragma=trusted_schema(0)&_pragma=busy_timeout(5000)"
	if _, err := os.Stat(abs + "-wal"); errors.Is(err, os.ErrNotExist) {
		rawQuery += "&immutable=1"
	}
	dsn := (&url.URL{Scheme: "file", Path: uriPath, RawQuery: rawQuery}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, unreadable("the database could not be opened", err)
	}
	db.SetMaxOpenConns(2)
	ls := &legacySource{db: db}
	ok := false
	defer func() {
		if !ok {
			ls.Close()
		}
	}()

	if err := requireLegacyTables(ctx, db); err != nil {
		return nil, unreadable("the file is not a DLTreeDownloader database", err)
	}
	var version string
	if err := db.QueryRowContext(ctx, `SELECT value FROM schema_meta WHERE key = 'schema_version'`).Scan(&version); err != nil {
		return nil, unreadable("the file is not a DLTreeDownloader database", err)
	}
	if version != "1" {
		return nil, unreadable("the legacy database schema version is not supported", nil)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE is_deleted = 0`).Scan(&ls.total); err != nil {
		return nil, unreadable("the legacy database could not be read", err)
	}
	if ls.downloaded, err = legacyDownloads(ctx, db); err != nil {
		return nil, unreadable("the legacy database could not be read", err)
	}
	ls.works, err = db.QueryContext(ctx, `
		SELECT id, work_code, title, tags_raw, sale_date, voice_actor_raw, note,
		       work_type, circle_raw, archive_size_raw, mp3_size_raw, source_row_number
		FROM works WHERE is_deleted = 0 ORDER BY id`)
	if err != nil {
		return nil, unreadable("the legacy database could not be read", err)
	}
	ls.links, err = db.QueryContext(ctx, `
		SELECT work_id, link_group, link_order, file_name, mega_url, size_bytes
		FROM download_links WHERE is_deleted = 0
		ORDER BY work_id, link_group, link_order, id`)
	if err != nil {
		return nil, unreadable("the legacy database could not be read", err)
	}
	ok = true
	return ls, nil
}

func (ls *legacySource) Total() int { return ls.total }

func (ls *legacySource) Next() (sourceRow, bool, error) {
	if !ls.works.Next() {
		if err := ls.works.Err(); err != nil {
			return sourceRow{}, false, unreadable("the legacy database could not be read", err)
		}
		return sourceRow{}, false, nil
	}
	var (
		id     int64
		code   sql.NullString
		f      [9]sql.NullString
		srcRow sql.NullInt64
	)
	if err := ls.works.Scan(&id, &code, &f[0], &f[1], &f[2], &f[3], &f[4], &f[5], &f[6], &f[7], &f[8], &srcRow); err != nil {
		return sourceRow{}, false, unreadable("the legacy database could not be read", err)
	}
	row := normalizeRow(int(id), rawFields{
		Code:        code.String,
		Title:       f[0].String,
		Tags:        f[1].String,
		SaleDate:    f[2].String,
		VoiceActors: f[3].String,
		Note:        f[4].String,
		WorkType:    f[5].String,
		Circle:      f[6].String,
		ArchiveSize: f[7].String,
		MP3Size:     f[8].String,
	}, false, false)
	row.SourceRow = srcRow
	if at, ok := ls.downloaded[id]; ok {
		row.DownloadedAt = sql.NullString{String: at, Valid: true}
	}

	links, err := ls.linksFor(id)
	if err != nil {
		return sourceRow{}, false, err
	}
	if row.Code.Valid {
		for _, l := range links {
			if !l.fileName.Valid || normalizeText(l.fileName.String).String == "" {
				row.addLinkError(l, msgLinkNoFileName)
				continue
			}
			if !l.url.Valid || normalizeText(l.url.String).String == "" {
				row.addLinkError(l, msgLinkNoURL)
				continue
			}
			if !l.sizeBytes.Valid || l.sizeBytes.Int64 < 0 {
				row.addLinkError(l, msgLinkBadSize)
				continue
			}
			row.Links.Links = append(row.Links.Links, link{
				Group:    l.group,
				Order:    int(l.order),
				FileName: normalizeText(l.fileName.String).String,
				URL:      normalizeText(l.url.String).String,
				Size:     l.sizeBytes.Int64,
			})
		}
	}
	return row, true, nil
}

func (r *sourceRow) addLinkError(l legacyLink, msg string) {
	raw := strings.TrimSpace(l.fileName.String)
	if strings.TrimSpace(l.url.String) != "" {
		if raw != "" {
			raw += " [link]"
		} else {
			raw = "[link]"
		}
	}
	r.Errors = append(r.Errors, rowError{
		Row:      r.Row,
		Code:     r.Code,
		Type:     "invalid_mega_link_item",
		Message:  msg,
		RawValue: redactRawLinks(raw),
	})
}

// linksFor consumes the link rows of workID. Links of works that are not
// listed (deleted works) are skipped on the way.
func (ls *legacySource) linksFor(workID int64) ([]legacyLink, error) {
	var out []legacyLink
	for {
		if ls.pending == nil {
			if ls.linksEnded {
				return out, nil
			}
			if !ls.links.Next() {
				ls.linksEnded = true
				if err := ls.links.Err(); err != nil {
					return nil, unreadable("the legacy database could not be read", err)
				}
				return out, nil
			}
			var l legacyLink
			if err := ls.links.Scan(&l.workID, &l.group, &l.order, &l.fileName, &l.url, &l.sizeBytes); err != nil {
				return nil, unreadable("the legacy database could not be read", err)
			}
			ls.pending = &l
		}
		switch {
		case ls.pending.workID < workID:
			ls.pending = nil
		case ls.pending.workID == workID:
			out = append(out, *ls.pending)
			ls.pending = nil
		default:
			return out, nil
		}
	}
}

func (ls *legacySource) Close() error {
	var errs []error
	if ls.works != nil {
		errs = append(errs, ls.works.Close())
	}
	if ls.links != nil {
		errs = append(errs, ls.links.Close())
	}
	if ls.db != nil {
		errs = append(errs, ls.db.Close())
	}
	return errors.Join(errs...)
}

// requireLegacyTables verifies that the required legacy schema objects are
// plain tables (not views or virtual tables) before querying them.
func requireLegacyTables(ctx context.Context, db *sql.DB) error {
	var n int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table'
		  AND name IN ('schema_meta', 'works', 'download_links')
		  AND upper(ltrim(COALESCE(sql, ''))) NOT LIKE 'CREATE VIRTUAL TABLE%'`).Scan(&n); err != nil {
		return err
	}
	if n != 3 {
		return errors.New("missing required legacy tables")
	}
	return nil
}

// legacyDownloads reads the legacy downloads table: per work, the newest
// requested_at of a completed download. Times that do not parse are skipped.
func legacyDownloads(ctx context.Context, db *sql.DB) (map[int64]string, error) {
	out := map[int64]string{}
	var n int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name = 'downloads'
		  AND upper(ltrim(COALESCE(sql, ''))) NOT LIKE 'CREATE VIRTUAL TABLE%'`).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT work_id, requested_at FROM downloads WHERE status = 'completed'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	newest := map[int64]time.Time{}
	for rows.Next() {
		var id int64
		var raw sql.NullString
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		t, ok := parseLegacyTime(raw.String)
		if !ok {
			continue
		}
		if cur, seen := newest[id]; !seen || t.After(cur) {
			newest[id] = t
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for id, t := range newest {
		out[id] = store.Timestamp(t)
	}
	return out, nil
}

// parseLegacyTime reads a DLTreeDownloader time: RFC 3339, or an ISO date-time
// without a zone (read as UTC), with T or a space, with or without fractions.
func parseLegacyTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05.999999999Z07:00", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}
