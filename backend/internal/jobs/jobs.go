// Package jobs runs imports in the background and keeps their live state in
// memory: one import at a time, the active jobs and the 20 most recently
// finished. The durable record of an import is its imports row; a job is only
// the progress view. docs/design/admin-api.md#jobs is the specification.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/yexca/dltree/backend/internal/importer"
	"github.com/yexca/dltree/backend/internal/store"
)

// Importer sniffs and runs imports. Production uses DBImporter; tests fake
// it.
type Importer interface {
	DetectKind(path string) (importer.SourceKind, error)
	Run(ctx context.Context, path string, opts importer.Options, progress func(importer.Progress)) (importer.Result, error)
}

// DBImporter is the production Importer: importer.DetectKind and importer.Run
// against DB, with TempDir for the import's temporary files.
type DBImporter struct {
	DB      *store.DB
	TempDir string
}

// DetectKind calls importer.DetectKind.
func (d DBImporter) DetectKind(path string) (importer.SourceKind, error) {
	return importer.DetectKind(path)
}

// Run calls importer.Run.
func (d DBImporter) Run(ctx context.Context, path string, opts importer.Options, progress func(importer.Progress)) (importer.Result, error) {
	opts.TempDir = d.TempDir
	return importer.Run(ctx, d.DB, path, opts, progress)
}

// Errors from StartImport.
var (
	// ErrBusy means a job is already queued or running.
	ErrBusy = errors.New("jobs: an import is already running")
	// ErrClosed means the manager is shutting down.
	ErrClosed = errors.New("jobs: shutting down")
)

// Job statuses.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
)

// keepFinished is how many finished jobs stay visible.
const keepFinished = 20

// Progress is a job's latest progress report.
type Progress struct {
	Phase string `json:"phase"`
	Done  int    `json:"done"`
	Total *int   `json:"total"`
}

// JobError is a failed job's code and message.
type JobError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Job is a snapshot of one job.
type Job struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	SourceName string    `json:"sourceName"`
	ImportID   *int64    `json:"importId"`
	Progress   *Progress `json:"progress"`
	Error      *JobError `json:"error"`
	CreatedAt  string    `json:"createdAt"`
	StartedAt  *string   `json:"startedAt"`
	FinishedAt *string   `json:"finishedAt"`

	seq int64
}

// Active reports whether the job is queued or running.
func (j Job) Active() bool { return j.Status == StatusQueued || j.Status == StatusRunning }

// Manager holds the jobs. It is safe for concurrent use.
type Manager struct {
	imp Importer

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu     sync.Mutex
	jobs   map[string]*Job
	seq    int64
	closed bool
	now    func() time.Time
}

// NewManager returns a manager that runs imports with imp.
func NewManager(imp Importer) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{imp: imp, ctx: ctx, cancel: cancel, jobs: map[string]*Job{}, now: time.Now}
}

// Busy reports whether a job is queued or running.
func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.busyLocked()
}

func (m *Manager) busyLocked() bool {
	for _, j := range m.jobs {
		if j.Active() {
			return true
		}
	}
	return false
}

// DetectKind sniffs path with the importer.
func (m *Manager) DetectKind(path string) (importer.SourceKind, error) {
	return m.imp.DetectKind(path)
}

// StartImport starts an import job for the file at path and returns its
// snapshot. It takes ownership of path: the file is deleted when StartImport
// fails or when the job ends. The caller sniffs the file first.
func (m *Manager) StartImport(path string, opts importer.Options) (Job, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		removeUpload(path)
		return Job{}, ErrClosed
	}
	if m.busyLocked() {
		m.mu.Unlock()
		removeUpload(path)
		return Job{}, ErrBusy
	}
	m.seq++
	j := &Job{
		ID:         newID(),
		Kind:       "import",
		Status:     StatusQueued,
		SourceName: opts.SourceName,
		CreatedAt:  store.Timestamp(m.now()),
		seq:        m.seq,
	}
	m.jobs[j.ID] = j
	snap := *j
	m.wg.Add(1)
	m.mu.Unlock()

	go m.run(j.ID, path, opts)
	return snap, nil
}

func (m *Manager) run(id, path string, opts importer.Options) {
	defer m.wg.Done()
	defer removeUpload(path)

	m.update(id, func(j *Job) {
		j.Status = StatusRunning
		t := store.Timestamp(m.now())
		j.StartedAt = &t
	})

	res, err := m.imp.Run(m.ctx, path, opts, func(p importer.Progress) {
		m.update(id, func(j *Job) {
			if j.ImportID == nil && p.ImportID > 0 {
				importID := p.ImportID
				j.ImportID = &importID
			}
			pr := &Progress{Phase: string(p.Phase), Done: p.Done}
			if p.Total > 0 {
				total := p.Total
				pr.Total = &total
			}
			j.Progress = pr
		})
	})

	m.update(id, func(j *Job) {
		t := store.Timestamp(m.now())
		j.FinishedAt = &t
		if res.ImportID > 0 && j.ImportID == nil {
			importID := res.ImportID
			j.ImportID = &importID
		}
		switch {
		case err != nil:
			j.Status = StatusFailed
			j.Error = startError(err)
		case res.Status == StatusCompleted:
			j.Status = StatusCompleted
		default:
			j.Status = StatusFailed
			code, msg := res.ErrorCode, res.Message
			if code == "" {
				code = "internal"
			}
			if msg == "" {
				msg = "The import failed."
			}
			j.Error = &JobError{Code: code, Message: msg}
		}
	})
	m.prune()
}

// startError maps an error from Run (nothing recorded) to a job error.
func startError(err error) *JobError {
	switch {
	case errors.Is(err, importer.ErrImportRunning):
		return &JobError{Code: "import_running", Message: "Another import is running."}
	case errors.Is(err, importer.ErrUnsupportedFile):
		return &JobError{Code: "unsupported_file", Message: "The file is not a workbook or a DLTreeDownloader database."}
	case errors.Is(err, context.Canceled):
		return &JobError{Code: "canceled", Message: "The import was canceled."}
	default:
		slog.Error("import did not start", "err", err)
		return &JobError{Code: "internal", Message: "The import could not start."}
	}
}

func (m *Manager) update(id string, fn func(*Job)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		fn(j)
	}
}

// prune keeps the newest keepFinished finished jobs.
func (m *Manager) prune() {
	m.mu.Lock()
	defer m.mu.Unlock()
	var finished []*Job
	for _, j := range m.jobs {
		if !j.Active() {
			finished = append(finished, j)
		}
	}
	if len(finished) <= keepFinished {
		return
	}
	sort.Slice(finished, func(a, b int) bool { return finished[a].seq > finished[b].seq })
	for _, j := range finished[keepFinished:] {
		delete(m.jobs, j.ID)
	}
}

// Get returns a snapshot of the job with id.
func (m *Manager) Get(id string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return Job{}, false
	}
	return *j, true
}

// List returns snapshots of the jobs, newest first; activeOnly keeps queued
// and running ones.
func (m *Manager) List(activeOnly bool) []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		if activeOnly && !j.Active() {
			continue
		}
		out = append(out, *j)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].seq > out[b].seq })
	return out
}

// Shutdown refuses new jobs, cancels running ones (the importer rolls back
// and records them as canceled), and waits for them until ctx ends.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.cancel()
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func removeUpload(path string) {
	if path == "" {
		return
	}
	for _, p := range []string{path, path + "-shm", path + "-wal"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("could not delete upload", "err", err)
		}
	}
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b[:])
}
