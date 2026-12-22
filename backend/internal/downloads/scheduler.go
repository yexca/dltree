package downloads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// stopReason says why a running item was stopped.
type stopReason int

const (
	stopNone     stopReason = iota
	stopCanceled            // the administrator canceled its download
	stopRequeue             // shutdown or MEGA sign-out: back to queued
	stopStalled             // no staged bytes for the stall timeout
)

// runningItem is an item the scheduler started. It stays in Queue.running
// until its goroutine has finished, cleaned up, and written its outcome.
type runningItem struct {
	id, downloadID, workID int64
	url                    string
	size                   int64
	folder                 string
	staging                string
	done                   atomic.Int64
	finished               chan struct{}

	// Guarded by Queue.mu.
	reason stopReason
	cancel context.CancelFunc
}

// stop records the reason and ends the mega-get client. Queue.mu is held.
func (ri *runningItem) stop(r stopReason) {
	if ri.reason != stopNone {
		return
	}
	ri.reason = r
	if ri.cancel != nil {
		ri.cancel()
	}
}

// The scheduler's own writes wait (BeginWrite) for the writer an import in
// this or another process holds, for as long as it takes. Starting an item is
// only put off by that; what a run left to record must also survive other
// errors, so persist repeats it.
const (
	// writeRetry is the wait before a write that failed is tried again.
	writeRetry = 5 * time.Second
	// writeLogEvery is how often a write that keeps failing is logged.
	writeLogEvery = 10 * time.Minute
	// stopWriteWait is what a write still gets once the queue stops: long
	// enough for the import that stops with the server to free the writer.
	stopWriteWait = 5 * time.Second
)

// maxMessageChars bounds download_items.message.
const maxMessageChars = 1000

// Recover prepares the queue after a start (docs/design/downloads.md#restart):
// running items go back to queued and the staging directory is emptied. Call
// it before Start; Start cancels MEGAcmd's own transfers.
func (q *Queue) Recover(ctx context.Context) error {
	s, err := loadSettings(ctx, q.db.Read)
	if err != nil {
		return err
	}
	q.mu.Lock()
	q.paused, q.pauseReason = s.Paused, s.PauseReason
	q.concurrency, q.minFreeMB = s.Concurrency, s.MinFreeMB
	q.mu.Unlock()

	tx, err := q.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("downloads: recover: %w", err)
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT download_id FROM download_items WHERE status = 'running'`)
	if err != nil {
		return fmt.Errorf("downloads: recover: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("downloads: recover: %w", err)
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("downloads: recover: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE download_items SET status = 'queued', finished_at = NULL
		WHERE status = 'running'`); err != nil {
		return fmt.Errorf("downloads: recover: %w", err)
	}
	for _, id := range ids {
		if err := refreshDownload(ctx, tx, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("downloads: recover: %w", err)
	}
	if len(ids) > 0 {
		slog.Info("download items returned to the queue after a restart", "downloads", len(ids))
	}

	if q.dir != "" {
		entries, err := os.ReadDir(q.partialDir())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			logWarn("read the download staging directory", "err", err)
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(q.partialDir(), e.Name())); err != nil {
				logWarn("empty the download staging directory", "err", err)
			}
		}
	}
	return nil
}

// Start runs the scheduler in the background. It first cancels every
// download transfer MEGAcmd holds (best effort), so a transfer MEGAcmd
// resumes on its own never races one the scheduler starts again.
func (q *Queue) Start() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.started || q.stopping {
		return
	}
	q.started = true
	q.loopDone = make(chan struct{})
	go q.loop(q.ctx)
}

func (q *Queue) loop(ctx context.Context) {
	defer close(q.loopDone)
	if ok, _ := q.Availability(); ok {
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		if err := q.mega.CancelAllDownloads(cctx); err != nil && ctx.Err() == nil {
			logWarn("cancel MEGAcmd download transfers at start", "err", err)
		}
		cancel()
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		q.schedule(ctx)
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		case <-tick.C:
		}
	}
}

// candidate is the next queued item.
type candidate struct {
	id, downloadID, workID int64
	size                   int64
	url, folder            string
	linkDeleted            bool
}

// schedule starts queued items while the queue is not paused and fewer than
// the concurrency run.
func (q *Queue) schedule(ctx context.Context) {
	if ok, _ := q.Availability(); !ok {
		return
	}
	for ctx.Err() == nil {
		q.mu.Lock()
		if q.paused || q.stopping || len(q.running) >= q.concurrency {
			q.mu.Unlock()
			return
		}
		exclude := make(map[int64]bool, len(q.running))
		for id := range q.running {
			exclude[id] = true
		}
		minFree := q.minFreeMB << 20
		q.mu.Unlock()

		c, ok, err := q.nextQueued(ctx, exclude)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("read the download queue", "err", err)
			}
			return
		}
		if !ok {
			return
		}
		if c.linkDeleted {
			if err := q.failLinkRemoved(ctx, c); err != nil {
				if ctx.Err() == nil {
					slog.Error("fail a download item whose link was removed", "item_id", c.id, "err", err)
				}
				return
			}
			continue
		}
		if free, _, err := q.disk(q.dir); err == nil {
			q.mu.Lock()
			var runningPending int64
			for _, ri := range q.running {
				runningPending += max(ri.size-ri.done.Load(), 0)
			}
			q.mu.Unlock()
			if free-runningPending-c.size < minFree {
				slog.Warn("download queue paused: not enough free space", "item_id", c.id,
					"free", formatBytes(free), "needed", formatBytes(runningPending+c.size+minFree))
				q.pauseNow(PauseDiskSpace)
				q.persist("store the download queue pause", c.id, q.storePause)
				return
			}
		}

		q.mu.Lock()
		if q.paused || q.stopping || len(q.running) >= q.concurrency {
			q.mu.Unlock()
			return
		}
		ri := &runningItem{id: c.id, downloadID: c.downloadID, workID: c.workID, url: c.url, size: c.size,
			folder: c.folder, staging: q.stagingDir(c.id), finished: make(chan struct{})}
		q.running[c.id] = ri
		q.wg.Add(1)
		q.mu.Unlock()
		go q.run(ri)
	}
}

func (q *Queue) nextQueued(ctx context.Context, exclude map[int64]bool) (candidate, bool, error) {
	rows, err := q.db.Read.QueryContext(ctx, `SELECT i.id, i.download_id, l.work_id, i.size_bytes, l.url, d.folder, l.is_deleted
		FROM download_items i JOIN download_links l ON l.id = i.link_id JOIN downloads d ON d.id = i.download_id
		WHERE i.status = 'queued' ORDER BY i.download_id, i.position LIMIT ?`, len(exclude)+1)
	if err != nil {
		return candidate{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.downloadID, &c.workID, &c.size, &c.url, &c.folder, &c.linkDeleted); err != nil {
			return candidate{}, false, err
		}
		if !exclude[c.id] {
			return c, true, nil
		}
	}
	return candidate{}, false, rows.Err()
}

func (q *Queue) failLinkRemoved(ctx context.Context, c candidate) error {
	tx, err := q.db.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := q.timestamp()
	r, err := tx.ExecContext(ctx, `UPDATE download_items SET status = 'failed', exit_code = NULL, error_code = ?,
		message = ?, finished_at = ? WHERE id = ? AND status = 'queued'`,
		ErrorLinkRemoved, "A later import replaced the work's links; this link is no longer listed.", now, c.id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n > 0 {
		if err := refreshDownload(ctx, tx, c.downloadID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// outcome is how a run ends.
type outcome struct {
	status    string
	exitCode  *int
	errorCode string
	message   string
	pause     PauseReason
}

// run fetches one item: mark it running, run mega-get into its staging
// directory, decide the outcome, move the file into place, clean up, and
// record the outcome. The item holds its place in the queue until that is
// written, so it is neither started twice nor forgotten.
func (q *Queue) run(ri *runningItem) {
	defer q.wg.Done()
	wake := true
	defer func() {
		q.mu.Lock()
		delete(q.running, ri.id)
		q.mu.Unlock()
		close(ri.finished)
		if wake {
			q.Wake()
		}
	}()

	q.mu.Lock()
	preReason := ri.reason
	q.mu.Unlock()
	if preReason != stopNone {
		return
	}

	if started, err := q.markRunning(q.ctx, ri); err != nil {
		wake = false
		if q.ctx.Err() == nil {
			slog.Error("start a download item", "item_id", ri.id, "err", err)
		}
		return
	} else if !started {
		return // canceled while it was being started
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.mu.Lock()
	ri.cancel = cancel
	reason := ri.reason
	q.mu.Unlock()

	var (
		res    GetResult
		getErr error
		ran    bool
		out    outcome
	)
	if reason == stopNone {
		os.RemoveAll(ri.staging)
		if err := os.MkdirAll(ri.staging, 0o755); err != nil {
			slog.Error("create a download staging directory", "item_id", ri.id, "err", err)
			out = outcome{status: StatusFailed, errorCode: ErrorMegaFailed, message: "The staging directory could not be created."}
		} else {
			stopSampling := make(chan struct{})
			sampled := make(chan struct{})
			go func() {
				defer close(sampled)
				q.sampleLoop(ri, stopSampling)
			}()
			res, getErr = q.mega.Get(ctx, ri.url, ri.staging)
			ran = true
			close(stopSampling)
			<-sampled
		}
	}
	q.mu.Lock()
	reason = ri.reason
	q.mu.Unlock()

	if out.status == "" {
		out = q.decide(ri, reason, ran, res, getErr)
	}
	if ran && getErr != nil && reason != stopNone {
		// The client is gone, but MEGAcmd's server keeps the transfer:
		// cancel the one whose destination is this staging directory.
		cctx, ccancel := context.WithTimeout(context.Background(), q.stopWait)
		if err := q.mega.CancelDownloadTo(cctx, ri.staging); err != nil {
			logWarn("cancel a stopped MEGAcmd transfer", "item_id", ri.id, "err", err)
		}
		ccancel()
	}
	if out.status == StatusCompleted {
		target := filepath.Join(q.dir, filepath.FromSlash(ri.folder))
		q.moveMu.Lock()
		q.mu.Lock()
		canceled := ri.reason == stopCanceled
		q.mu.Unlock()
		var (
			already bool
			err     error
		)
		if canceled {
			out = outcome{status: StatusCanceled}
		} else {
			already, err = moveIntoPlace(ri.staging, target)
		}
		q.moveMu.Unlock()
		if !canceled {
			switch {
			case err != nil:
				slog.Error("move a downloaded file into place", "item_id", ri.id, "err", err)
				out = outcome{status: StatusFailed, exitCode: out.exitCode, errorCode: ErrorMegaFailed,
					message: "The downloaded file could not be moved into the download folder."}
			case already:
				out.message = "already present"
			}
		}
	}
	if err := os.RemoveAll(ri.staging); err != nil {
		logWarn("remove a download staging directory", "item_id", ri.id, "err", err)
	}
	if out.status == StatusCompleted {
		ri.done.Store(ri.size) // the last sample may be older than the end
	}
	if out.pause != PauseNone {
		q.pauseNow(out.pause)
		slog.Warn("download queue paused", "reason", string(out.pause), "item_id", ri.id)
	}
	ended := q.timestamp()
	q.persist("record a download item's outcome", ri.id, func(ctx context.Context) error {
		return q.finish(ctx, ri, out, ended)
	})
}

// persist repeats write until it succeeds. Once the queue stops it gives up
// after stopWriteWait; Recover then repairs the row at the next start.
func (q *Queue) persist(what string, itemID int64, write func(context.Context) error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := context.AfterFunc(q.ctx, func() { time.AfterFunc(stopWriteWait, cancel) })
	defer stop()
	var logged time.Time
	for {
		err := write(ctx)
		if err == nil {
			return
		}
		if ctx.Err() == nil && (logged.IsZero() || time.Since(logged) >= writeLogEvery) {
			slog.Error(what+"; trying again", "item_id", itemID, "err", err)
			logged = time.Now()
		}
		select {
		case <-ctx.Done():
			slog.Warn(what+": given up because the server stops", "item_id", itemID)
			return
		case <-time.After(writeRetry):
		}
	}
}

// decide maps a run to its outcome (docs/design/downloads.md#running-an-item).
func (q *Queue) decide(ri *runningItem, reason stopReason, ran bool, res GetResult, getErr error) outcome {
	msg := q.cleanMessage(res.Message, ri.staging)
	exit := res.ExitCode
	var exitPtr *int
	if exit >= 0 {
		exitPtr = &exit
	}
	if reason == stopCanceled {
		return outcome{status: StatusCanceled}
	}
	if !ran || getErr != nil {
		switch reason {
		case stopRequeue:
			return outcome{status: StatusQueued}
		case stopStalled:
			return outcome{status: StatusFailed, errorCode: ErrorStalled,
				message: fmt.Sprintf("No data arrived for %s; the transfer was stopped.", humanDuration(q.stall))}
		}
		slog.Warn("mega-get could not run", "item_id", ri.id, "err", getErr)
		return outcome{status: StatusQueued, pause: PauseMegaUnavail, message: "MEGAcmd could not be run."}
	}
	switch res.Problem {
	case ProblemNone:
		if exit != 0 {
			return outcome{status: StatusFailed, exitCode: exitPtr, errorCode: ErrorMegaFailed, message: msg}
		}
		entries, _ := os.ReadDir(ri.staging)
		if len(entries) == 0 {
			if msg == "" {
				msg = "mega-get finished without writing a file."
			}
			return outcome{status: StatusFailed, exitCode: exitPtr, errorCode: ErrorMegaFailed, message: msg}
		}
		return outcome{status: StatusCompleted, exitCode: exitPtr}
	case ProblemQuota:
		return outcome{status: StatusQueued, exitCode: exitPtr, message: msg, pause: PauseMegaQuota}
	case ProblemUnavailable:
		return outcome{status: StatusQueued, exitCode: exitPtr, message: msg, pause: PauseMegaUnavail}
	case ProblemLinkUnavailable:
		return outcome{status: StatusFailed, exitCode: exitPtr, errorCode: ErrorLinkUnavailable, message: msg}
	default:
		return outcome{status: StatusFailed, exitCode: exitPtr, errorCode: ErrorMegaFailed, message: msg}
	}
}

func humanDuration(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		if d == time.Minute {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", d/time.Minute)
	}
	return d.String()
}

// cleanMessage removes the downloads directory (and so the staging path)
// from MEGAcmd's text and keeps its last 1,000 characters.
func (q *Queue) cleanMessage(msg, _ string) string {
	for _, pat := range q.dirPatterns {
		msg = pat.ReplaceAllString(msg, "")
	}
	msg = strings.TrimSpace(msg)
	if n := utf8.RuneCountInString(msg); n > maxMessageChars {
		r := []rune(msg)
		msg = strings.TrimSpace(string(r[len(r)-maxMessageChars:]))
	}
	return msg
}

func dirPatterns(dir string) []*regexp.Regexp {
	var pats []*regexp.Regexp
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" || seen[d] {
			return
		}
		seen[d] = true
		if p := pathPattern(d); p != nil {
			pats = append(pats, p)
		}
	}
	if abs, err := filepath.Abs(dir); err == nil {
		add(abs)
	}
	add(filepath.Clean(dir))
	add(dir)
	return pats
}

// pathPattern matches the downloads directory, with either separator, and
// the staging path under it: "<dir>/.dltree-partial/<id>/" or "<dir>/".
// A root directory matches nothing: removing it would eat every slash.
func pathPattern(dir string) *regexp.Regexp {
	parts := strings.FieldsFunc(dir, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) == 0 || len(strings.Join(parts, "")) < 2 {
		return nil
	}
	quoted := make([]string, len(parts))
	for i, p := range parts {
		quoted[i] = regexp.QuoteMeta(p)
	}
	sep := `[/\\]`
	lead := ""
	if strings.HasPrefix(dir, "/") || strings.HasPrefix(dir, `\`) {
		lead = sep + "+"
	}
	return regexp.MustCompile(lead + strings.Join(quoted, sep+"+") +
		`(` + sep + `+` + regexp.QuoteMeta(PartialDirName) + `(` + sep + `+\d+)?)?` + sep + `*`)
}

func (q *Queue) sampleLoop(ri *runningItem, stop <-chan struct{}) {
	t := time.NewTicker(q.sample)
	defer t.Stop()
	var last int64
	lastGrowth := q.now()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		n := stagedBytes(ri.staging)
		if n > last {
			last, lastGrowth = n, q.now()
		} else if n < last {
			// A restarted transfer may truncate or recreate its temp file;
			// lower the watermark so subsequent progress refreshes lastGrowth.
			last = n
		}
		ri.done.Store(min(n, ri.size))
		if q.now().Sub(lastGrowth) >= q.stall {
			q.mu.Lock()
			ri.stop(stopStalled)
			q.mu.Unlock()
			return
		}
	}
}

// markRunning marks the item running; false when it is no longer queued.
func (q *Queue) markRunning(ctx context.Context, ri *runningItem) (bool, error) {
	tx, err := q.db.BeginWrite(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	now := q.timestamp()
	r, err := tx.ExecContext(ctx, `UPDATE download_items SET status = 'running', attempts = attempts + 1,
		started_at = ?, finished_at = NULL, exit_code = NULL, error_code = NULL, message = NULL
		WHERE id = ? AND status = 'queued'`, now, ri.id)
	if err != nil {
		return false, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE downloads SET started_at = COALESCE(started_at, ?) WHERE id = ?`,
		now, ri.downloadID); err != nil {
		return false, err
	}
	if err := refreshDownload(ctx, tx, ri.downloadID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// finish writes the outcome of a run that ended at ended, with the pause it
// caused. An item that is no longer running (the administrator canceled it)
// keeps its row.
func (q *Queue) finish(ctx context.Context, ri *runningItem, out outcome, ended string) error {
	tx, err := q.db.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if out.pause != PauseNone {
		if err := q.putPause(ctx, tx); err != nil {
			return err
		}
	}
	var finished, code, msg, exit any
	if out.status != StatusQueued {
		finished = ended
	}
	if out.errorCode != "" {
		code = out.errorCode
	}
	if out.message != "" {
		msg = out.message
	}
	if out.exitCode != nil {
		exit = *out.exitCode
	}
	r, err := tx.ExecContext(ctx, `UPDATE download_items SET status = ?, exit_code = ?, error_code = ?, message = ?,
		finished_at = ? WHERE id = ? AND status = 'running'`, out.status, exit, code, msg, finished, ri.id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return tx.Commit()
	}
	if out.status == StatusCompleted {
		if err := markDownloaded(ctx, tx, ri.workID, ri.url, ended); err != nil {
			return err
		}
	}
	if err := refreshDownload(ctx, tx, ri.downloadID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	slog.Info("download item finished", "item_id", ri.id, "download_id", ri.downloadID, "status", out.status,
		"error_code", out.errorCode)
	return nil
}

// markDownloaded sets downloaded_at on every link row of the work with url
// (active or not) and recounts the work's downloaded links that are not .par2
// files. Neither touches updated_at or changed_revision.
func markDownloaded(ctx context.Context, tx *sql.Tx, workID int64, url, now string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE download_links SET downloaded_at = ? WHERE work_id = ? AND url = ?`,
		now, workID, url); err != nil {
		return fmt.Errorf("downloads: mark links: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE works SET downloaded_link_count = (SELECT COUNT(*) FROM download_links
		WHERE work_id = ? AND is_deleted = 0 AND NOT is_par2 AND downloaded_at IS NOT NULL) WHERE id = ?`,
		workID, workID); err != nil {
		return fmt.Errorf("downloads: count downloaded links: %w", err)
	}
	return nil
}

// moveIntoPlace moves each top-level entry of staging into target
// (docs/design/downloads.md#moving-into-place). It reports whether an entry
// was already present.
func moveIntoPlace(staging, target string) (alreadyPresent bool, err error) {
	entries, err := os.ReadDir(staging)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return false, err
	}
	for _, e := range entries {
		src := filepath.Join(staging, e.Name())
		dst := filepath.Join(target, e.Name())
		existing, err := os.Lstat(dst)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Rename(src, dst); err != nil {
				return alreadyPresent, err
			}
			continue
		}
		if err != nil {
			return alreadyPresent, err
		}
		staged, err := os.Lstat(src)
		if err != nil {
			return alreadyPresent, err
		}
		if existing.Mode().IsRegular() && staged.Mode().IsRegular() && existing.Size() == staged.Size() {
			if err := os.Remove(src); err != nil {
				return alreadyPresent, err
			}
			alreadyPresent = true
			continue
		}
		for n := 1; ; n++ {
			dst = filepath.Join(target, numberedName(e.Name(), n, e.IsDir()))
			if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) {
				break
			} else if err != nil {
				return alreadyPresent, err
			}
		}
		if err := os.Rename(src, dst); err != nil {
			return alreadyPresent, err
		}
	}
	return alreadyPresent, nil
}

// numberedName is "<stem> (<n>)<ext>"; a directory or a name without a
// stem keeps its whole name as the stem.
func numberedName(name string, n int, dir bool) string {
	ext := filepath.Ext(name)
	if dir || ext == name {
		ext = ""
	}
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), n, ext)
}

// Shutdown stops the scheduler: no item starts, running items stop and go
// back to queued. It returns when they have, or when ctx ends. An outcome that
// still waits for the writer is given up after stopWriteWait.
func (q *Queue) Shutdown(ctx context.Context) error {
	q.mu.Lock()
	q.stopping = true
	for _, ri := range q.running {
		ri.stop(stopRequeue)
	}
	done := q.loopDone
	q.mu.Unlock()
	q.cancel()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	all := make(chan struct{})
	go func() {
		q.wg.Wait()
		close(all)
	}()
	select {
	case <-all:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// StopForSignOut runs before mega-logout: it pauses the queue with
// mega_signed_out and stops running items back to queued, returning once
// they have (or when ctx ends).
func (q *Queue) StopForSignOut(ctx context.Context) error {
	if err := q.setPause(ctx, true, PauseMegaSignedOut); err != nil {
		return err
	}
	q.mu.Lock()
	var items []*runningItem
	for _, ri := range q.running {
		ri.stop(stopRequeue)
		items = append(items, ri)
	}
	q.mu.Unlock()
	for _, ri := range items {
		select {
		case <-ri.finished:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
