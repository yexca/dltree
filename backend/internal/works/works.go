// Package works answers the Admin API's read queries over the imported
// catalog: the work list, types, and detail, the import history and its row
// errors, and the overview. Every query runs on the read pool, so none waits
// for a running import. docs/design/admin-api.md is the specification.
package works

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/yexca/dltree/backend/internal/store"
)

// ErrNotFound means the requested row does not exist.
var ErrNotFound = errors.New("works: not found")

// Status filters works by deletion state.
type Status string

const (
	StatusActive  Status = "active"
	StatusRemoved Status = "removed"
	StatusAll     Status = "all"
)

// ParseStatus parses a status parameter; empty means active.
func ParseStatus(s string) (Status, bool) {
	switch Status(s) {
	case "":
		return StatusActive, true
	case StatusActive, StatusRemoved, StatusAll:
		return Status(s), true
	}
	return "", false
}

// sortColumns maps a sort parameter to its column.
var sortColumns = map[string]string{
	"code":     "w.code",
	"title":    "w.title",
	"circle":   "w.circle",
	"saleDate": "w.sale_date",
	"size":     "w.size_bytes",
	"updated":  "w.updated_at",
}

// ValidSort reports whether s is a known sort key.
func ValidSort(s string) bool { _, ok := sortColumns[s]; return ok }

// Download filter values. They count the links that are not .par2 files.
const (
	DownloadNone     = "none"     // has links, none downloaded
	DownloadPartial  = "partial"  // some downloaded
	DownloadComplete = "complete" // has links, all downloaded
	DownloadActive   = "active"   // has a queued or running download
)

// ValidDownload reports whether s is a download filter value (empty means
// none is applied).
func ValidDownload(s string) bool {
	switch s {
	case "", DownloadNone, DownloadPartial, DownloadComplete, DownloadActive:
		return true
	}
	return false
}

// activeDownloadsClause selects works with a queued or running download.
const activeDownloadsClause = `w.id IN (SELECT d.work_id FROM downloads d WHERE d.status IN ('queued', 'running'))`

func downloadClause(w *where, d string) {
	switch d {
	case DownloadNone:
		w.add("w.link_count > w.par2_link_count AND w.downloaded_link_count = 0")
	case DownloadPartial:
		w.add("w.downloaded_link_count > 0 AND w.downloaded_link_count < w.link_count - w.par2_link_count")
	case DownloadComplete:
		w.add("w.link_count > w.par2_link_count AND w.downloaded_link_count >= w.link_count - w.par2_link_count")
	case DownloadActive:
		w.add(activeDownloadsClause)
	}
}

// ListParams selects a page of works. The handler validates the values.
type ListParams struct {
	Query      string
	Status     Status
	Type       string
	Circle     string
	VoiceActor string
	// Download is a download filter value; empty applies none.
	Download string
	// Sort is a key of the sort table; empty means "code".
	Sort string
	// Desc reverses the order.
	Desc     bool
	Page     int
	PageSize int
}

// ListItem is one row of the work list.
type ListItem struct {
	Code        string   `json:"code"`
	Title       *string  `json:"title"`
	Circle      *string  `json:"circle"`
	VoiceActors []string `json:"voiceActors"`
	WorkType    *string  `json:"workType"`
	SaleDate    *string  `json:"saleDate"`
	SizeBytes   *int64   `json:"sizeBytes"`
	LinkCount   int64    `json:"linkCount"`
	LinkBytes   int64    `json:"linkBytes"`
	// Par2LinkCount counts active links that are .par2 files.
	Par2LinkCount int64 `json:"par2LinkCount"`
	// DownloadedLinkCount counts active links that are not .par2 files and
	// have downloadedAt set.
	DownloadedLinkCount int64 `json:"downloadedLinkCount"`
	// DownloadActive is true while the work has a queued or running download.
	DownloadActive bool   `json:"downloadActive"`
	Deleted        bool   `json:"deleted"`
	UpdatedAt      string `json:"updatedAt"`
}

// Page is a paged list.
type Page[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

type where struct {
	clauses []string
	args    []any
}

func (w *where) add(clause string, args ...any) {
	w.clauses = append(w.clauses, clause)
	w.args = append(w.args, args...)
}

func (w *where) sql() string {
	if len(w.clauses) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w.clauses, " AND ")
}

func statusClause(w *where, s Status) {
	switch s {
	case StatusActive, "":
		w.add("w.is_deleted = 0")
	case StatusRemoved:
		w.add("w.is_deleted = 1")
	}
}

// scanStatusClause is statusClause for sorts other than code: the unary plus
// keeps SQLite from walking the (is_deleted, code) index and looking up every
// row, which is slower than one pass over the table.
func scanStatusClause(w *where, s Status) {
	switch s {
	case StatusActive, "":
		w.add("+w.is_deleted = 0")
	case StatusRemoved:
		w.add("+w.is_deleted = 1")
	}
}

// escapeLike escapes LIKE wildcards; the queries use ESCAPE '\'.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// List returns one page of works. NULL values sort last in both orders and
// ties break by code.
func List(ctx context.Context, db *store.DB, p ListParams) (Page[ListItem], error) {
	col, ok := sortColumns[p.Sort]
	if !ok {
		col = sortColumns["code"]
	}
	var w where
	if col == "w.code" {
		statusClause(&w, p.Status)
	} else {
		scanStatusClause(&w, p.Status)
	}
	if q := strings.TrimSpace(p.Query); q != "" {
		pat := "%" + escapeLike(q) + "%"
		w.add(`(w.code LIKE ? ESCAPE '\' OR w.title LIKE ? ESCAPE '\' OR w.circle LIKE ? ESCAPE '\' OR w.voice_actors_raw LIKE ? ESCAPE '\')`,
			pat, pat, pat, pat)
	}
	if p.Type != "" {
		w.add("w.work_type = ?", p.Type)
	}
	if p.Circle != "" {
		w.add("w.circle = ?", p.Circle)
	}
	if p.VoiceActor != "" {
		w.add(`w.id IN (SELECT wva.work_id FROM work_voice_actors wva
			JOIN voice_actors va ON va.id = wva.voice_actor_id WHERE va.name = ?)`, p.VoiceActor)
	}
	downloadClause(&w, p.Download)

	out := Page[ListItem]{Items: []ListItem{}, Page: p.Page, PageSize: p.PageSize}

	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, fmt.Errorf("works: list: %w", err)
	}
	defer tx.Rollback()

	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM works w`+w.sql(), w.args...).Scan(&out.Total); err != nil {
		return out, fmt.Errorf("works: count: %w", err)
	}
	offset := (p.Page - 1) * p.PageSize
	if out.Total == 0 || offset >= out.Total {
		return out, nil
	}

	dir := "ASC"
	if p.Desc {
		dir = "DESC"
	}
	order := col + " " + dir
	if col != "w.code" {
		order = col + " IS NULL, " + col + " " + dir + ", w.code ASC"
	}

	// Sort only the narrow keys, then read the page's rows by id: a deep page
	// keeps offset+limit entries in SQLite's sorter, so they must be small.
	pageIDs, err := pageWorkIDs(ctx, tx, w, order, p.PageSize, offset)
	if err != nil {
		return out, err
	}
	if len(pageIDs) == 0 {
		return out, nil
	}
	ids := make([]any, len(pageIDs))
	index := make(map[int64]int, len(pageIDs))
	for i, id := range pageIDs {
		ids[i] = id
		index[id] = i
	}
	out.Items = make([]ListItem, len(pageIDs))
	rows, err := tx.QueryContext(ctx, `SELECT w.id, w.code, w.title, w.circle, w.work_type, w.sale_date, w.size_bytes,
		w.link_count, w.link_bytes, w.par2_link_count, w.downloaded_link_count, w.is_deleted, w.updated_at FROM works w
		WHERE w.id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, ids...)
	if err != nil {
		return out, fmt.Errorf("works: list: %w", err)
	}
	for rows.Next() {
		var it ListItem
		var id int64
		var title, circle, wtype, sale sql.NullString
		var size sql.NullInt64
		if err := rows.Scan(&id, &it.Code, &title, &circle, &wtype, &sale, &size,
			&it.LinkCount, &it.LinkBytes, &it.Par2LinkCount, &it.DownloadedLinkCount, &it.Deleted, &it.UpdatedAt); err != nil {
			rows.Close()
			return out, fmt.Errorf("works: list: %w", err)
		}
		it.Title, it.Circle, it.WorkType, it.SaleDate = store.StringPtr(title), store.StringPtr(circle), store.StringPtr(wtype), store.StringPtr(sale)
		it.SizeBytes = store.Int64Ptr(size)
		it.VoiceActors = []string{}
		out.Items[index[id]] = it
	}
	if err := rows.Close(); err != nil {
		return out, fmt.Errorf("works: list: %w", err)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("works: list: %w", err)
	}

	if len(ids) > 0 {
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT d.work_id FROM downloads d
			WHERE d.work_id IN (?`+strings.Repeat(",?", len(ids)-1)+`) AND d.status IN ('queued', 'running')`, ids...)
		if err != nil {
			return out, fmt.Errorf("works: active downloads: %w", err)
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return out, fmt.Errorf("works: active downloads: %w", err)
			}
			if i, ok := index[id]; ok {
				out.Items[i].DownloadActive = true
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return out, fmt.Errorf("works: active downloads: %w", err)
		}
	}

	if len(ids) > 0 {
		rows, err := tx.QueryContext(ctx, `SELECT wva.work_id, va.name FROM work_voice_actors wva
			JOIN voice_actors va ON va.id = wva.voice_actor_id
			WHERE wva.work_id IN (?`+strings.Repeat(",?", len(ids)-1)+`)
			ORDER BY wva.work_id, wva.position`, ids...)
		if err != nil {
			return out, fmt.Errorf("works: voice actors: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				return out, fmt.Errorf("works: voice actors: %w", err)
			}
			if i, ok := index[id]; ok {
				out.Items[i].VoiceActors = append(out.Items[i].VoiceActors, name)
			}
		}
		if err := rows.Err(); err != nil {
			return out, fmt.Errorf("works: voice actors: %w", err)
		}
	}
	return out, nil
}

// pageWorkIDs returns the ids of one page of works in order.
func pageWorkIDs(ctx context.Context, tx *sql.Tx, w where, order string, limit, offset int) ([]int64, error) {
	args := append(append([]any{}, w.args...), limit, offset)
	rows, err := tx.QueryContext(ctx, `SELECT w.id FROM works w`+w.sql()+` ORDER BY `+order+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("works: list: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("works: list: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("works: list: %w", err)
	}
	return ids, nil
}

// TypeCount is one work type and how many works have it.
type TypeCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// Types returns the work types of works in status, most common first. Works
// without a type are left out.
func Types(ctx context.Context, db *store.DB, status Status) ([]TypeCount, error) {
	var w where
	statusClause(&w, status)
	w.add("w.work_type IS NOT NULL")
	rows, err := db.Read.QueryContext(ctx, `SELECT w.work_type, COUNT(*) AS n FROM works w`+w.sql()+
		` GROUP BY w.work_type ORDER BY n DESC, w.work_type`, w.args...)
	if err != nil {
		return nil, fmt.Errorf("works: types: %w", err)
	}
	defer rows.Close()
	items := []TypeCount{}
	for rows.Next() {
		var t TypeCount
		if err := rows.Scan(&t.Value, &t.Count); err != nil {
			return nil, fmt.Errorf("works: types: %w", err)
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("works: types: %w", err)
	}
	return items, nil
}

// Size is a raw size cell and its parsed bytes.
type Size struct {
	Raw   *string `json:"raw"`
	Bytes *int64  `json:"bytes"`
}

// Link is an active download link.
type Link struct {
	ID        int64  `json:"id"`
	Group     string `json:"group"`
	Order     int    `json:"order"`
	FileName  string `json:"fileName"`
	SizeBytes int64  `json:"sizeBytes"`
	URL       string `json:"url"`
	// Par2 is true for a .par2 file, which a request leaves out unless it
	// names the link.
	Par2         bool    `json:"par2"`
	DownloadedAt *string `json:"downloadedAt"`
	// ActiveDownload is the queued or running item fetching the link. Its
	// DoneBytes is 0 here; the handler fills in a running item's progress.
	ActiveDownload *ActiveDownload `json:"activeDownload"`
}

// ActiveDownload is a queued or running download item of a link.
type ActiveDownload struct {
	DownloadID int64  `json:"downloadId"`
	ItemID     int64  `json:"itemId"`
	Status     string `json:"status"`
	DoneBytes  int64  `json:"doneBytes"`
}

// Detail is one work with its active links.
type Detail struct {
	Code                string   `json:"code"`
	Title               *string  `json:"title"`
	Circle              *string  `json:"circle"`
	VoiceActors         []string `json:"voiceActors"`
	VoiceActorsRaw      *string  `json:"voiceActorsRaw"`
	Tags                *string  `json:"tags"`
	WorkType            *string  `json:"workType"`
	SaleDate            *string  `json:"saleDate"`
	Note                *string  `json:"note"`
	ArchiveSize         Size     `json:"archiveSize"`
	MP3Size             Size     `json:"mp3Size"`
	SizeBytes           *int64   `json:"sizeBytes"`
	LinkCount           int64    `json:"linkCount"`
	LinkBytes           int64    `json:"linkBytes"`
	Par2LinkCount       int64    `json:"par2LinkCount"`
	DownloadedLinkCount int64    `json:"downloadedLinkCount"`
	Deleted             bool     `json:"deleted"`
	DeletedAt           *string  `json:"deletedAt"`
	FirstImportID       int64    `json:"firstImportId"`
	LastImportID        int64    `json:"lastImportId"`
	ChangedRevision     int64    `json:"changedRevision"`
	CreatedAt           string   `json:"createdAt"`
	UpdatedAt           string   `json:"updatedAt"`
	Links               []Link   `json:"links"`
}

// Get returns the work whose code is code: an exact match first, otherwise a
// case-insensitive one. Removed works are found too. ErrNotFound otherwise.
func Get(ctx context.Context, db *store.DB, code string) (Detail, error) {
	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Detail{}, fmt.Errorf("works: get: %w", err)
	}
	defer tx.Rollback()

	const cols = `SELECT id, code, title, circle, voice_actors_raw, tags_raw, work_type, sale_date, note,
		archive_size_raw, archive_size_bytes, mp3_size_raw, mp3_size_bytes, size_bytes,
		link_count, link_bytes, par2_link_count, downloaded_link_count, is_deleted, deleted_at, first_import_id, last_import_id,
		changed_revision, created_at, updated_at FROM works `
	var d Detail
	var id int64
	scan := func(row *sql.Row) error {
		var title, circle, vaRaw, tags, wtype, sale, note, aRaw, mRaw, deletedAt sql.NullString
		var aBytes, mBytes, size sql.NullInt64
		err := row.Scan(&id, &d.Code, &title, &circle, &vaRaw, &tags, &wtype, &sale, &note,
			&aRaw, &aBytes, &mRaw, &mBytes, &size, &d.LinkCount, &d.LinkBytes, &d.Par2LinkCount, &d.DownloadedLinkCount, &d.Deleted, &deletedAt,
			&d.FirstImportID, &d.LastImportID, &d.ChangedRevision, &d.CreatedAt, &d.UpdatedAt)
		if err != nil {
			return err
		}
		d.Title, d.Circle, d.VoiceActorsRaw, d.Tags = store.StringPtr(title), store.StringPtr(circle), store.StringPtr(vaRaw), store.StringPtr(tags)
		d.WorkType, d.SaleDate, d.Note, d.DeletedAt = store.StringPtr(wtype), store.StringPtr(sale), store.StringPtr(note), store.StringPtr(deletedAt)
		d.ArchiveSize = Size{Raw: store.StringPtr(aRaw), Bytes: store.Int64Ptr(aBytes)}
		d.MP3Size = Size{Raw: store.StringPtr(mRaw), Bytes: store.Int64Ptr(mBytes)}
		d.SizeBytes = store.Int64Ptr(size)
		return nil
	}
	err = scan(tx.QueryRowContext(ctx, cols+`WHERE code = ?`, code))
	if errors.Is(err, sql.ErrNoRows) {
		err = scan(tx.QueryRowContext(ctx, cols+`WHERE code = ? COLLATE NOCASE ORDER BY code LIMIT 1`, code))
	}
	if errors.Is(err, sql.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("works: get: %w", err)
	}

	d.VoiceActors = []string{}
	rows, err := tx.QueryContext(ctx, `SELECT va.name FROM work_voice_actors wva
		JOIN voice_actors va ON va.id = wva.voice_actor_id WHERE wva.work_id = ? ORDER BY wva.position`, id)
	if err != nil {
		return Detail{}, fmt.Errorf("works: get voice actors: %w", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return Detail{}, fmt.Errorf("works: get voice actors: %w", err)
		}
		d.VoiceActors = append(d.VoiceActors, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return Detail{}, fmt.Errorf("works: get voice actors: %w", err)
	}

	d.Links = []Link{}
	rows, err = tx.QueryContext(ctx, `SELECT l.id, l.link_group, l.link_order, l.file_name, l.size_bytes, l.url,
		l.is_par2, l.downloaded_at, i.download_id, i.id, i.status
		FROM download_links l
		LEFT JOIN download_items i ON i.id = (SELECT a.id FROM download_items a
			WHERE a.link_id = l.id AND a.status IN ('queued', 'running') ORDER BY a.id DESC LIMIT 1)
		WHERE l.work_id = ? AND l.is_deleted = 0 ORDER BY l.link_group, l.link_order, l.id`, id)
	if err != nil {
		return Detail{}, fmt.Errorf("works: get links: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var l Link
		var downloadedAt, itemStatus sql.NullString
		var downloadID, itemID sql.NullInt64
		if err := rows.Scan(&l.ID, &l.Group, &l.Order, &l.FileName, &l.SizeBytes, &l.URL,
			&l.Par2, &downloadedAt, &downloadID, &itemID, &itemStatus); err != nil {
			return Detail{}, fmt.Errorf("works: get links: %w", err)
		}
		l.DownloadedAt = store.StringPtr(downloadedAt)
		if itemID.Valid {
			l.ActiveDownload = &ActiveDownload{DownloadID: downloadID.Int64, ItemID: itemID.Int64, Status: itemStatus.String}
		}
		d.Links = append(d.Links, l)
	}
	if err := rows.Err(); err != nil {
		return Detail{}, fmt.Errorf("works: get links: %w", err)
	}
	return d, nil
}
