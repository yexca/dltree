package downloads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/yexca/dltree/backend/internal/httpx"
)

// MaxRequestWorks is the most works one request may name.
const MaxRequestWorks = 500

// WorkRequest names one work of a request. LinkIDs nil takes every active
// link that is not yet downloaded and not a .par2 file; a non-empty list
// takes exactly those.
type WorkRequest struct {
	Code    string  `json:"code"`
	LinkIDs []int64 `json:"linkIds"`
}

// Skip reasons.
const (
	SkipAlreadyDownloaded = "already_downloaded"
	SkipAlreadyQueued     = "already_queued"
	SkipNoLinks           = "no_links"
)

// Skipped is a work the request queued nothing for.
type Skipped struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// CreateResult answers POST /api/downloads.
type CreateResult struct {
	Downloads []Summary `json:"downloads"`
	Skipped   []Skipped `json:"skipped"`
}

func errUnavailable(msg string) *httpx.Error {
	return httpx.NewError(http.StatusServiceUnavailable, "downloads_unavailable", msg)
}

// checkAvailable returns a 503 *httpx.Error when downloads are unavailable.
func (q *Queue) checkAvailable() error {
	if ok, msg := q.Availability(); !ok {
		return errUnavailable(msg)
	}
	return nil
}

type plannedLink struct {
	id       int64
	fileName string
	size     int64
}

type plannedWork struct {
	workID int64
	code   string
	tmpl   TemplateWork
	links  []plannedLink
	skip   string
}

func addSaturating(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func (p plannedWork) bytes() int64 {
	var n int64
	for _, l := range p.links {
		n = addSaturating(n, l.size)
	}
	return n
}

// plan resolves every work of the request and the links to queue for it.
// It runs once on the read pool for the space check and again inside the
// write transaction.
func plan(ctx context.Context, tx queryer, reqs []WorkRequest) ([]plannedWork, error) {
	out := make([]plannedWork, 0, len(reqs))
	seen := map[int64]string{}
	for _, r := range reqs {
		id, err := resolveWork(ctx, tx, r.Code)
		if errors.Is(err, ErrNotFound) {
			return nil, httpx.BadRequest(fmt.Sprintf("No work has the code %q.", r.Code))
		}
		if err != nil {
			return nil, err
		}
		if first, dup := seen[id]; dup {
			return nil, httpx.BadRequest(fmt.Sprintf("The work %q is listed more than once (also as %q).", r.Code, first))
		}
		seen[id] = r.Code

		p := plannedWork{workID: id}
		var title, circle, wtype, sale sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT code, title, circle, work_type, sale_date FROM works WHERE id = ?`, id).
			Scan(&p.code, &title, &circle, &wtype, &sale); err != nil {
			return nil, fmt.Errorf("downloads: read work: %w", err)
		}
		var va sql.NullString
		err = tx.QueryRowContext(ctx, `SELECT va.name FROM work_voice_actors wva JOIN voice_actors va ON va.id = wva.voice_actor_id
			WHERE wva.work_id = ? ORDER BY wva.position LIMIT 1`, id).Scan(&va)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("downloads: read voice actor: %w", err)
		}
		p.tmpl = TemplateWork{Code: p.code, Title: title.String, Circle: circle.String, VoiceActor: va.String,
			WorkType: wtype.String, SaleDate: sale.String}

		type activeLink struct {
			plannedLink
			par2, downloaded, queued bool
		}
		rows, err := tx.QueryContext(ctx, `SELECT l.id, l.file_name, l.size_bytes, l.is_par2, l.downloaded_at IS NOT NULL,
			EXISTS (SELECT 1 FROM download_items i WHERE i.link_id = l.id AND i.status IN ('queued', 'running'))
			FROM download_links l WHERE l.work_id = ? AND l.is_deleted = 0
			ORDER BY l.link_group, l.link_order, l.id`, id)
		if err != nil {
			return nil, fmt.Errorf("downloads: read links: %w", err)
		}
		var links []activeLink
		for rows.Next() {
			var l activeLink
			if err := rows.Scan(&l.id, &l.fileName, &l.size, &l.par2, &l.downloaded, &l.queued); err != nil {
				rows.Close()
				return nil, fmt.Errorf("downloads: read links: %w", err)
			}
			links = append(links, l)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, fmt.Errorf("downloads: read links: %w", err)
		}

		var chosen map[int64]bool
		if r.LinkIDs != nil {
			chosen = map[int64]bool{}
			active := map[int64]bool{}
			for _, l := range links {
				active[l.id] = true
			}
			for _, lid := range r.LinkIDs {
				if !active[lid] {
					return nil, httpx.BadRequest(fmt.Sprintf("Link %d is not an active link of the work %q.", lid, p.code))
				}
				chosen[lid] = true
			}
		}
		leftQueued, wanted := false, 0
		for _, l := range links {
			if chosen != nil && !chosen[l.id] {
				continue
			}
			if chosen == nil && l.par2 {
				continue
			}
			wanted++
			if chosen == nil && l.downloaded {
				continue
			}
			if l.queued {
				leftQueued = true
				continue
			}
			p.links = append(p.links, l.plannedLink)
		}
		if len(p.links) == 0 {
			switch {
			case wanted == 0:
				p.skip = SkipNoLinks
			case leftQueued:
				p.skip = SkipAlreadyQueued
			default:
				p.skip = SkipAlreadyDownloaded
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// checkSpace refuses with 507 when free - pending - requested < minFree. A
// file system that cannot be read skips the check (downloads are then
// unavailable anyway).
func (q *Queue) checkSpace(ctx context.Context, requested int64) error {
	if requested <= 0 {
		return nil
	}
	free, _, err := q.disk(q.dir)
	if err != nil {
		return nil
	}
	pending, err := q.pendingBytes(ctx, q.db.Read)
	if err != nil {
		return err
	}
	q.mu.Lock()
	minFree := q.minFreeMB << 20
	q.mu.Unlock()
	if free < minFree || pending > free-minFree || requested > free-minFree-pending {
		return httpx.NewError(http.StatusInsufficientStorage, "insufficient_storage", fmt.Sprintf(
			"Not enough free space: %s free, %s pending in the queue, %s requested, and %s must stay free.",
			formatBytes(free), formatBytes(pending), formatBytes(requested), formatBytes(minFree)))
	}
	return nil
}

// Create queues downloads for the named works, in request order.
func (q *Queue) Create(ctx context.Context, reqs []WorkRequest) (CreateResult, error) {
	res := CreateResult{Downloads: []Summary{}, Skipped: []Skipped{}}
	if len(reqs) < 1 || len(reqs) > MaxRequestWorks {
		return res, httpx.BadRequest(fmt.Sprintf("works must list 1 to %d works.", MaxRequestWorks))
	}
	for _, r := range reqs {
		if strings.TrimSpace(r.Code) == "" {
			return res, httpx.BadRequest("Every work needs a code.")
		}
		if r.LinkIDs != nil && len(r.LinkIDs) == 0 {
			return res, httpx.BadRequest(fmt.Sprintf("linkIds of %q must be null or a non-empty list.", r.Code))
		}
	}
	if err := q.checkAvailable(); err != nil {
		return res, err
	}

	// The space check runs on the whole request before the transaction.
	rtx, err := q.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return res, fmt.Errorf("downloads: create: %w", err)
	}
	planned, err := plan(ctx, rtx, reqs)
	rtx.Rollback()
	if err != nil {
		return res, err
	}
	var requested int64
	for _, p := range planned {
		requested = addSaturating(requested, p.bytes())
	}
	if err := q.checkSpace(ctx, requested); err != nil {
		return res, err
	}

	tx, err := q.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("downloads: create: %w", err)
	}
	defer tx.Rollback()
	settings, err := loadSettings(ctx, tx)
	if err != nil {
		return res, err
	}
	if planned, err = plan(ctx, tx, reqs); err != nil {
		return res, err
	}
	now := q.timestamp()
	var ids []int64
	for _, p := range planned {
		if p.skip != "" {
			res.Skipped = append(res.Skipped, Skipped{Code: p.code, Reason: p.skip})
			continue
		}
		folder, err := RenderFolder(settings.FolderTemplate, p.tmpl)
		if err != nil {
			return res, fmt.Errorf("downloads: render folder: %w", err)
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO downloads(work_id, folder, status, total_bytes, created_at)
			VALUES (?, ?, 'queued', ?, ?)`, p.workID, folder, p.bytes(), now)
		if err != nil {
			return res, fmt.Errorf("downloads: insert download: %w", err)
		}
		id, err := r.LastInsertId()
		if err != nil {
			return res, fmt.Errorf("downloads: insert download: %w", err)
		}
		for pos, l := range p.links {
			if _, err := tx.ExecContext(ctx, `INSERT INTO download_items(download_id, link_id, position, file_name,
				size_bytes, status) VALUES (?, ?, ?, ?, ?, 'queued')`, id, l.id, pos, l.fileName, l.size); err != nil {
				return res, fmt.Errorf("downloads: insert item: %w", err)
			}
		}
		ids = append(ids, id)
	}
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("downloads: create: %w", err)
	}
	q.Wake()
	sums, err := q.summaries(ctx, ids)
	if err != nil {
		return res, err
	}
	res.Downloads = sums
	return res, nil
}

// summaries reads the summaries of ids, in that order.
func (q *Queue) summaries(ctx context.Context, ids []int64) ([]Summary, error) {
	if len(ids) == 0 {
		return []Summary{}, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	tx, err := q.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("downloads: summaries: %w", err)
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, summarySelect+` WHERE d.id IN (?`+strings.Repeat(",?", len(ids)-1)+`) ORDER BY d.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("downloads: summaries: %w", err)
	}
	sums, err := scanSummaries(rows)
	if err != nil {
		return nil, err
	}
	if err := q.fillCounts(ctx, tx, sums); err != nil {
		return nil, err
	}
	return sums, nil
}

// Cancel cancels the download's queued and running items and returns it. A
// finished download is returned unchanged.
func (q *Queue) Cancel(ctx context.Context, id int64) (Download, error) {
	tx, err := q.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return Download{}, fmt.Errorf("downloads: cancel: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM downloads WHERE id = ?`, id).Scan(&exists); err != nil {
		return Download{}, fmt.Errorf("downloads: cancel: %w", err)
	}
	if exists == 0 {
		return Download{}, ErrNotFound
	}
	now := q.timestamp()
	r, err := tx.ExecContext(ctx, `UPDATE download_items SET status = 'canceled', finished_at = ?
		WHERE download_id = ? AND status IN ('queued', 'running')`, now, id)
	if err != nil {
		return Download{}, fmt.Errorf("downloads: cancel: %w", err)
	}
	if n, _ := r.RowsAffected(); n > 0 {
		if err := refreshDownload(ctx, tx, id); err != nil {
			return Download{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Download{}, fmt.Errorf("downloads: cancel: %w", err)
	}
	// Running items stop in the background; their rows already say canceled.
	q.mu.Lock()
	for _, ri := range q.running {
		if ri.downloadID == id {
			ri.stop(stopCanceled)
		}
	}
	q.mu.Unlock()
	return q.Get(ctx, id)
}

// Retry queues the download's failed and canceled items again and returns
// it. With nothing to retry it is returned unchanged.
func (q *Queue) Retry(ctx context.Context, id int64) (Download, error) {
	var bytes int64
	var exists int
	if err := q.db.Read.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM downloads WHERE id = ?),
		COALESCE(SUM(size_bytes), 0) FROM download_items
		WHERE download_id = ? AND status IN ('failed', 'canceled')
		  AND NOT EXISTS (
			SELECT 1 FROM download_items o
			WHERE o.link_id = download_items.link_id AND o.status IN ('queued', 'running')
		  )`,
		id, id).Scan(&exists, &bytes); err != nil {
		return Download{}, fmt.Errorf("downloads: retry: %w", err)
	}
	if exists == 0 {
		return Download{}, ErrNotFound
	}
	if err := q.checkAvailable(); err != nil {
		return Download{}, err
	}
	if err := q.checkSpace(ctx, bytes); err != nil {
		return Download{}, err
	}
	tx, err := q.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return Download{}, fmt.Errorf("downloads: retry: %w", err)
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, `UPDATE download_items SET status = 'queued', exit_code = NULL, error_code = NULL,
		message = NULL, finished_at = NULL
		WHERE download_id = ? AND status IN ('failed', 'canceled')
		  AND NOT EXISTS (
			SELECT 1 FROM download_items o
			WHERE o.link_id = download_items.link_id AND o.status IN ('queued', 'running')
		  )`, id)
	if err != nil {
		return Download{}, fmt.Errorf("downloads: retry: %w", err)
	}
	if n, _ := r.RowsAffected(); n > 0 {
		// A finished download starts a new run; one that is still active goes on.
		if _, err := tx.ExecContext(ctx, `UPDATE downloads SET started_at = NULL
			WHERE id = ? AND finished_at IS NOT NULL`, id); err != nil {
			return Download{}, fmt.Errorf("downloads: retry: %w", err)
		}
		if err := refreshDownload(ctx, tx, id); err != nil {
			return Download{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Download{}, fmt.Errorf("downloads: retry: %w", err)
	}
	q.Wake()
	return q.Get(ctx, id)
}

// SetPaused pauses the queue with reason manual, or resumes it. Resuming
// needs downloads to be available.
func (q *Queue) SetPaused(ctx context.Context, paused bool) (QueueStatus, error) {
	if paused {
		if err := q.setPause(ctx, true, PauseManual); err != nil {
			return QueueStatus{}, err
		}
	} else {
		if err := q.checkAvailable(); err != nil {
			return QueueStatus{}, err
		}
		if err := q.setPause(ctx, false, PauseNone); err != nil {
			return QueueStatus{}, err
		}
		q.Wake()
	}
	return q.Status(ctx)
}

// setPause changes the pause state for a request, stored and in memory
// together, once it has the writer.
func (q *Queue) setPause(ctx context.Context, paused bool, reason PauseReason) error {
	tx, err := q.db.BeginWrite(ctx)
	if err != nil {
		return fmt.Errorf("downloads: store pause: %w", err)
	}
	defer tx.Rollback()
	q.mu.Lock()
	prevPaused, prevReason := q.paused, q.pauseReason
	q.paused, q.pauseReason = paused, reason
	q.mu.Unlock()
	if err = q.putPause(ctx, tx); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		q.mu.Lock()
		// A pause the scheduler set meanwhile stays.
		if q.paused == paused && q.pauseReason == reason {
			q.paused, q.pauseReason = prevPaused, prevReason
		}
		q.mu.Unlock()
		return fmt.Errorf("downloads: store pause: %w", err)
	}
	return nil
}

// pauseNow pauses the queue in memory at once, for a reason the scheduler
// found. The caller then stores it with persist, which may take long.
func (q *Queue) pauseNow(reason PauseReason) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.paused, q.pauseReason = true, reason
}

// storePause stores the pause state held in memory.
func (q *Queue) storePause(ctx context.Context) error {
	tx, err := q.db.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := q.putPause(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// putPause writes the pause state held in memory, not the one that asked for
// the write: a resume or another pause may have come while it waited. setPause
// changes memory only while it holds the writer, so the two end up the same.
func (q *Queue) putPause(ctx context.Context, tx *sql.Tx) error {
	q.mu.Lock()
	paused, reason := q.paused, q.pauseReason
	q.mu.Unlock()
	now := q.timestamp()
	v := "0"
	if paused {
		v = "1"
	}
	if err := putSetting(ctx, tx, KeyPaused, v, now); err != nil {
		return err
	}
	return putSetting(ctx, tx, KeyPauseReason, string(reason), now)
}

// FolderPreview renders tmpl (the stored template when nil) for the work
// with code, or for ExampleWork when code is empty or unknown. A bad
// template is a 400 that names the problem.
func (q *Queue) FolderPreview(ctx context.Context, tmpl *string, code string) (string, error) {
	t := ""
	if tmpl != nil {
		t = *tmpl
	} else {
		s, err := LoadSettings(ctx, q.db)
		if err != nil {
			return "", err
		}
		t = s.FolderTemplate
	}
	if err := ValidateTemplate(t); err != nil {
		return "", httpx.BadRequestFrom(err)
	}
	w := ExampleWork
	if code != "" {
		tx, err := q.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return "", fmt.Errorf("downloads: preview: %w", err)
		}
		defer tx.Rollback()
		if p, err := plan(ctx, tx, []WorkRequest{{Code: code}}); err == nil {
			w = p[0].tmpl
		} else {
			var he *httpx.Error
			if !errors.As(err, &he) {
				return "", err
			}
		}
	}
	return RenderFolder(t, w)
}

// refreshDownload sets a download's status and finish time from its items
// (docs/design/downloads.md#completion).
func refreshDownload(ctx context.Context, tx *sql.Tx, id int64) error {
	var c Counts
	rows, err := tx.QueryContext(ctx, `SELECT status, COUNT(*) FROM download_items WHERE download_id = ? GROUP BY status`, id)
	if err != nil {
		return fmt.Errorf("downloads: refresh: %w", err)
	}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			rows.Close()
			return fmt.Errorf("downloads: refresh: %w", err)
		}
		c.add(s, n)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("downloads: refresh: %w", err)
	}
	status := downloadStatus(c)
	final := status != StatusQueued && status != StatusRunning
	_, err = tx.ExecContext(ctx, `UPDATE downloads SET status = ?,
		finished_at = CASE WHEN ? THEN (SELECT MAX(finished_at) FROM download_items WHERE download_id = downloads.id) END
		WHERE id = ?`, status, final, id)
	if err != nil {
		return fmt.Errorf("downloads: refresh: %w", err)
	}
	return nil
}

func downloadStatus(c Counts) string {
	switch {
	case c.Total == 0 || c.Queued == c.Total:
		return StatusQueued
	case c.Running > 0 || c.Queued > 0:
		return StatusRunning
	case c.Completed == c.Total:
		return StatusCompleted
	case c.Failed > 0:
		return StatusFailed
	default:
		return StatusCanceled
	}
}
