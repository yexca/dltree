package downloads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yexca/dltree/backend/internal/store"
)

// ErrNotFound means the download does not exist.
var ErrNotFound = errors.New("downloads: not found")

// Status values of downloads and download_items.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
	StatusCanceled  = "canceled"
)

// Item error codes.
const (
	ErrorLinkRemoved     = "link_removed"
	ErrorLinkUnavailable = "link_unavailable"
	ErrorMegaFailed      = "mega_failed"
	ErrorStalled         = "stalled"
)

// Counts are a download's items by status.
type Counts struct {
	Total     int `json:"total"`
	Queued    int `json:"queued"`
	Running   int `json:"running"`
	Completed int `json:"completed"`
	Failed    int `json:"failed"`
	Canceled  int `json:"canceled"`
}

func (c *Counts) add(status string, n int) {
	c.Total += n
	switch status {
	case StatusQueued:
		c.Queued += n
	case StatusRunning:
		c.Running += n
	case StatusCompleted:
		c.Completed += n
	case StatusFailed:
		c.Failed += n
	case StatusCanceled:
		c.Canceled += n
	}
}

// Summary is a DownloadSummary.
type Summary struct {
	ID        int64   `json:"id"`
	WorkCode  string  `json:"workCode"`
	WorkTitle *string `json:"workTitle"`
	Folder    string  `json:"folder"`
	Status    string  `json:"status"`
	Counts    Counts  `json:"counts"`
	// ErrorCodes are the failed items' error codes, each once, in item order.
	ErrorCodes []string `json:"errorCodes"`
	TotalBytes int64    `json:"totalBytes"`
	DoneBytes  int64    `json:"doneBytes"`
	CreatedAt  string   `json:"createdAt"`
	StartedAt  *string  `json:"startedAt"`
	FinishedAt *string  `json:"finishedAt"`
}

// Item is one download item.
type Item struct {
	ID         int64   `json:"id"`
	LinkID     int64   `json:"linkId"`
	Position   int     `json:"position"`
	FileName   string  `json:"fileName"`
	SizeBytes  int64   `json:"sizeBytes"`
	Status     string  `json:"status"`
	DoneBytes  int64   `json:"doneBytes"`
	Attempts   int     `json:"attempts"`
	ExitCode   *int64  `json:"exitCode"`
	ErrorCode  *string `json:"errorCode"`
	Message    *string `json:"message"`
	StartedAt  *string `json:"startedAt"`
	FinishedAt *string `json:"finishedAt"`
}

// Download is a Summary with its items.
type Download struct {
	Summary
	Items []Item `json:"items"`
}

// Page is a paged list.
type Page[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

// View selects active or finished downloads, or the failures left to retry.
type View string

const (
	ViewActive     View = "active"
	ViewHistory    View = "history"
	ViewUnresolved View = "unresolved"
)

// unresolvedWhere picks failed downloads that a retry can still help: one of
// their failed items has a link the work still lists, that no download has
// fetched, and that no newer or active item covers.
const unresolvedWhere = `d.status = 'failed' AND EXISTS (
	SELECT 1 FROM download_items i JOIN download_links l ON l.id = i.link_id
	WHERE i.download_id = d.id AND i.status = 'failed'
		AND l.is_deleted = 0 AND l.downloaded_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM download_items n WHERE n.link_id = i.link_id
			AND (n.id > i.id OR n.status IN ('queued', 'running'))))`

// ListParams selects a page of downloads.
type ListParams struct {
	View     View
	WorkCode string // empty: every work
	Status   string // a finished status, for ViewHistory; empty: every one
	Page     int
	PageSize int
}

// DoneBytes is what item itemID has staged so far while it runs, else 0.
func (q *Queue) DoneBytes(itemID int64) int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	if ri, ok := q.running[itemID]; ok {
		return ri.done.Load()
	}
	return 0
}

// List returns one page of downloads.
func (q *Queue) List(ctx context.Context, p ListParams) (Page[Summary], error) {
	out := Page[Summary]{Items: []Summary{}, Page: p.Page, PageSize: p.PageSize}
	tx, err := q.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, fmt.Errorf("downloads: list: %w", err)
	}
	defer tx.Rollback()

	where := `d.status IN ('queued', 'running')`
	order := `d.id`
	var args []any
	switch p.View {
	case ViewHistory:
		where = `d.status IN ('completed', 'failed', 'canceled')`
		if p.Status != "" {
			where = `d.status = ?`
			args = append(args, p.Status)
		}
		order = `d.finished_at DESC, d.id DESC`
	case ViewUnresolved:
		where = unresolvedWhere
		order = `d.finished_at DESC, d.id DESC`
	}
	if p.WorkCode != "" {
		id, err := resolveWork(ctx, tx, p.WorkCode)
		if errors.Is(err, ErrNotFound) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		where += ` AND d.work_id = ?`
		args = append(args, id)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM downloads d WHERE `+where, args...).Scan(&out.Total); err != nil {
		return out, fmt.Errorf("downloads: list: %w", err)
	}
	offset := (p.Page - 1) * p.PageSize
	if out.Total == 0 || offset >= out.Total {
		return out, nil
	}
	rows, err := tx.QueryContext(ctx, summarySelect+` WHERE `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, p.PageSize, offset)...)
	if err != nil {
		return out, fmt.Errorf("downloads: list: %w", err)
	}
	items, err := scanSummaries(rows)
	if err != nil {
		return out, err
	}
	if err := q.fillCounts(ctx, tx, items); err != nil {
		return out, err
	}
	out.Items = items
	return out, nil
}

// Get returns one download with its items.
func (q *Queue) Get(ctx context.Context, id int64) (Download, error) {
	tx, err := q.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Download{}, fmt.Errorf("downloads: get: %w", err)
	}
	defer tx.Rollback()
	return q.getTx(ctx, tx, id)
}

func (q *Queue) getTx(ctx context.Context, tx queryer, id int64) (Download, error) {
	rows, err := tx.QueryContext(ctx, summarySelect+` WHERE d.id = ?`, id)
	if err != nil {
		return Download{}, fmt.Errorf("downloads: get: %w", err)
	}
	sums, err := scanSummaries(rows)
	if err != nil {
		return Download{}, err
	}
	if len(sums) == 0 {
		return Download{}, ErrNotFound
	}
	if err := q.fillCounts(ctx, tx, sums); err != nil {
		return Download{}, err
	}
	d := Download{Summary: sums[0], Items: []Item{}}
	rows, err = tx.QueryContext(ctx, `SELECT id, link_id, position, file_name, size_bytes, status, attempts,
		exit_code, error_code, message, started_at, finished_at
		FROM download_items WHERE download_id = ? ORDER BY position`, id)
	if err != nil {
		return Download{}, fmt.Errorf("downloads: get items: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var it Item
		var exit sql.NullInt64
		var code, msg, started, finished sql.NullString
		if err := rows.Scan(&it.ID, &it.LinkID, &it.Position, &it.FileName, &it.SizeBytes, &it.Status,
			&it.Attempts, &exit, &code, &msg, &started, &finished); err != nil {
			return Download{}, fmt.Errorf("downloads: get items: %w", err)
		}
		it.ExitCode, it.ErrorCode, it.Message = store.Int64Ptr(exit), store.StringPtr(code), store.StringPtr(msg)
		it.StartedAt, it.FinishedAt = store.StringPtr(started), store.StringPtr(finished)
		switch it.Status {
		case StatusCompleted:
			it.DoneBytes = it.SizeBytes
		case StatusRunning:
			it.DoneBytes = q.DoneBytes(it.ID)
		}
		d.Items = append(d.Items, it)
	}
	if err := rows.Err(); err != nil {
		return Download{}, fmt.Errorf("downloads: get items: %w", err)
	}
	return d, nil
}

const summarySelect = `SELECT d.id, w.code, w.title, d.folder, d.status, d.total_bytes,
	d.created_at, d.started_at, d.finished_at FROM downloads d JOIN works w ON w.id = d.work_id`

func scanSummaries(rows *sql.Rows) ([]Summary, error) {
	defer rows.Close()
	out := []Summary{}
	for rows.Next() {
		s := Summary{ErrorCodes: []string{}}
		var title, started, finished sql.NullString
		if err := rows.Scan(&s.ID, &s.WorkCode, &title, &s.Folder, &s.Status, &s.TotalBytes,
			&s.CreatedAt, &started, &finished); err != nil {
			return nil, fmt.Errorf("downloads: scan: %w", err)
		}
		s.WorkTitle, s.StartedAt, s.FinishedAt = store.StringPtr(title), store.StringPtr(started), store.StringPtr(finished)
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("downloads: scan: %w", err)
	}
	return out, nil
}

// fillCounts sets the item counts, error codes, and done bytes of each summary.
func (q *Queue) fillCounts(ctx context.Context, tx queryer, sums []Summary) error {
	if len(sums) == 0 {
		return nil
	}
	ids := make([]any, len(sums))
	index := map[int64]int{}
	for i, s := range sums {
		ids[i] = s.ID
		index[s.ID] = i
	}
	rows, err := tx.QueryContext(ctx, `SELECT download_id, id, status, size_bytes, error_code FROM download_items
		WHERE download_id IN (?`+strings.Repeat(",?", len(ids)-1)+`) ORDER BY download_id, position`, ids...)
	if err != nil {
		return fmt.Errorf("downloads: counts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var did, iid, size int64
		var status string
		var code sql.NullString
		if err := rows.Scan(&did, &iid, &status, &size, &code); err != nil {
			return fmt.Errorf("downloads: counts: %w", err)
		}
		s := &sums[index[did]]
		s.Counts.add(status, 1)
		switch status {
		case StatusCompleted:
			s.DoneBytes += size
		case StatusRunning:
			s.DoneBytes += q.DoneBytes(iid)
		case StatusFailed:
			if code.Valid && !slices.Contains(s.ErrorCodes, code.String) {
				s.ErrorCodes = append(s.ErrorCodes, code.String)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("downloads: counts: %w", err)
	}
	return nil
}

// resolveWork finds a work id by code: exact, then case-insensitive.
func resolveWork(ctx context.Context, tx queryer, code string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM works WHERE code = ?`, code).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT id FROM works WHERE code = ? COLLATE NOCASE ORDER BY code LIMIT 1`, code).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("downloads: find work: %w", err)
	}
	return id, nil
}

// Disk is the downloads file system's space.
type Disk struct {
	FreeBytes    int64 `json:"freeBytes"`
	TotalBytes   int64 `json:"totalBytes"`
	MinFreeBytes int64 `json:"minFreeBytes"`
}

// QueueStatus is the queue's state as GET /api/downloads/queue reports it.
type QueueStatus struct {
	Available    bool         `json:"available"`
	Message      *string      `json:"message"`
	Paused       bool         `json:"paused"`
	PauseReason  *PauseReason `json:"pauseReason"`
	Concurrency  int          `json:"concurrency"`
	Running      int          `json:"running"`
	Queued       int          `json:"queued"`
	PendingBytes int64        `json:"pendingBytes"`
	Disk         *Disk        `json:"disk"`
}

// ItemCounts counts queued and running items.
type ItemCounts struct {
	Running     int          `json:"running"`
	Queued      int          `json:"queued"`
	Paused      bool         `json:"paused"`
	PauseReason *PauseReason `json:"pauseReason"`
}

// Counts returns the overview's queue counts.
func (q *Queue) Counts(ctx context.Context) (ItemCounts, error) {
	var c ItemCounts
	err := q.db.Read.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(status = 'running'), 0), COALESCE(SUM(status = 'queued'), 0)
		FROM download_items WHERE status IN ('queued', 'running')`).Scan(&c.Running, &c.Queued)
	if err != nil {
		return c, fmt.Errorf("downloads: counts: %w", err)
	}
	c.Paused, c.PauseReason = q.pauseState()
	return c, nil
}

func (q *Queue) pauseState() (bool, *PauseReason) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.paused {
		return false, nil
	}
	r := q.pauseReason
	return true, &r
}

// Status returns the queue status.
func (q *Queue) Status(ctx context.Context) (QueueStatus, error) {
	c, err := q.Counts(ctx)
	if err != nil {
		return QueueStatus{}, err
	}
	pending, err := q.pendingBytes(ctx, q.db.Read)
	if err != nil {
		return QueueStatus{}, err
	}
	st := QueueStatus{
		Paused:       c.Paused,
		PauseReason:  c.PauseReason,
		Running:      c.Running,
		Queued:       c.Queued,
		PendingBytes: pending,
	}
	ok, msg := q.Availability()
	st.Available = ok
	if !ok {
		st.Message = &msg
	}
	q.mu.Lock()
	st.Concurrency = q.concurrency
	minFree := q.minFreeMB << 20
	q.mu.Unlock()
	if free, total, err := q.disk(q.dir); err == nil {
		st.Disk = &Disk{FreeBytes: free, TotalBytes: total, MinFreeBytes: minFree}
	}
	return st, nil
}

// pendingBytes is what queued and running items still have to fetch. Like
// works.GetOverview it adds with TOTAL, so huge sizes stop at the largest int64
// instead of failing.
func (q *Queue) pendingBytes(ctx context.Context, tx queryer) (int64, error) {
	var total int64
	err := tx.QueryRowContext(ctx, `SELECT CAST(TOTAL(size_bytes) AS INTEGER) FROM download_items
		WHERE status IN ('queued', 'running')`).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("downloads: pending bytes: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM download_items WHERE status = 'running'`)
	if err != nil {
		return 0, fmt.Errorf("downloads: pending bytes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("downloads: pending bytes: %w", err)
		}
		total -= q.DoneBytes(id)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("downloads: pending bytes: %w", err)
	}
	return max(total, 0), nil
}
