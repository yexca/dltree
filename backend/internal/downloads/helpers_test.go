package downloads_test

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/downloads/downloadstest"
	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

const gb = int64(1) << 30

type harness struct {
	t       *testing.T
	db      *store.DB
	q       *downloads.Queue
	fake    *downloadstest.Fake
	dir     string
	free    atomic.Int64
	imp     int64
	started bool
}

type harnessOption func(*downloads.Options)

func withStall(d time.Duration) harnessOption {
	return func(o *downloads.Options) { o.StallTimeout = d }
}

// withSlowSample samples once a second, for a test that lets minutes pass.
func withSlowSample() harnessOption {
	return func(o *downloads.Options) { o.SampleInterval = time.Second }
}

func newHarness(t *testing.T, opts ...harnessOption) *harness {
	t.Helper()
	h := &harness{t: t, db: workstest.OpenDB(t), fake: downloadstest.New(), dir: filepath.Join(t.TempDir(), "downloads")}
	h.free.Store(100 * gb)
	h.imp = workstest.AddImport(t, h.db, workstest.Import{})
	o := downloads.Options{
		DB:             h.db,
		MEGA:           h.fake,
		Dir:            h.dir,
		DiskSpace:      func(string) (int64, int64, error) { return h.free.Load(), 200 * gb, nil },
		SampleInterval: 2 * time.Millisecond,
		StopTimeout:    time.Second,
	}
	for _, fn := range opts {
		fn(&o)
	}
	h.q = downloads.New(o)
	if err := h.q.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.q.Shutdown(ctx); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return h
}

func (h *harness) start() {
	h.t.Helper()
	h.q.Start()
	h.started = true
}

// addWork adds a work with links (URLs on mega.example) and returns its id.
func (h *harness) addWork(w workstest.Work) int64 {
	h.t.Helper()
	if w.ImportID == 0 {
		w.ImportID = h.imp
	}
	return workstest.AddWork(h.t, h.db, w)
}

func link(order int, name string, size int64) workstest.Link {
	return workstest.Link{Order: order, FileName: name, URL: "https://mega.example/file/" + name, Size: size}
}

func url(name string) string { return "https://mega.example/file/" + name }

// linkID returns the id of the active link of code with file name.
func (h *harness) linkID(code, name string) int64 {
	h.t.Helper()
	var id int64
	if err := h.db.Read.QueryRow(`SELECT l.id FROM download_links l JOIN works w ON w.id = l.work_id
		WHERE w.code = ? AND l.file_name = ? AND l.is_deleted = 0`, code, name).Scan(&id); err != nil {
		h.t.Fatalf("link %s/%s: %v", code, name, err)
	}
	return id
}

func (h *harness) exec(query string, args ...any) {
	h.t.Helper()
	if _, err := h.db.Write.Exec(query, args...); err != nil {
		h.t.Fatalf("%s: %v", query, err)
	}
}

func (h *harness) setSetting(key, value string) {
	h.t.Helper()
	h.exec(`INSERT INTO settings(key, value, updated_at) VALUES (?, ?, '2026-01-01T00:00:00Z')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err := h.q.ReloadSettings(context.Background()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) create(reqs ...downloads.WorkRequest) downloads.CreateResult {
	h.t.Helper()
	res, err := h.q.Create(context.Background(), reqs)
	if err != nil {
		h.t.Fatalf("create: %v", err)
	}
	return res
}

func (h *harness) createOne(code string) int64 {
	h.t.Helper()
	res := h.create(downloads.WorkRequest{Code: code})
	if len(res.Downloads) != 1 {
		h.t.Fatalf("create %s = %+v", code, res)
	}
	return res.Downloads[0].ID
}

func (h *harness) get(id int64) downloads.Download {
	h.t.Helper()
	d, err := h.q.Get(context.Background(), id)
	if err != nil {
		h.t.Fatalf("get %d: %v", id, err)
	}
	return d
}

// waitStatus waits until download id has status.
func (h *harness) waitStatus(id int64, status string) downloads.Download {
	h.t.Helper()
	var d downloads.Download
	if !h.fake.WaitFor(func() bool { d = h.get(id); return d.Status == status }) {
		h.t.Fatalf("download %d status = %s, want %s; items %+v", id, d.Status, status, d.Items)
	}
	return d
}

// waitIdle waits until no item runs, so every staging directory is gone.
func (h *harness) waitIdle() {
	h.t.Helper()
	if !h.fake.WaitFor(func() bool {
		st, err := h.q.Status(context.Background())
		return err == nil && st.Running == 0 && h.partialEmpty()
	}) {
		h.t.Fatalf("queue never went idle; staging %v", h.partialEntries())
	}
}

func (h *harness) waitStarted(n int) {
	h.t.Helper()
	if !h.fake.WaitFor(func() bool { return len(h.fake.Started()) >= n }) {
		h.t.Fatalf("started %v, want %d", h.fake.Started(), n)
	}
}

func (h *harness) partialEntries() []string {
	entries, _ := os.ReadDir(filepath.Join(h.dir, downloads.PartialDirName))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (h *harness) partialEmpty() bool { return len(h.partialEntries()) == 0 }

func (h *harness) status() downloads.QueueStatus {
	h.t.Helper()
	st, err := h.q.Status(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

// paused reports whether the queue is paused with reason in memory.
func (h *harness) paused(reason downloads.PauseReason) bool {
	st := h.status()
	return st.Paused && st.PauseReason != nil && *st.PauseReason == reason
}

// storedPause returns the stored pause settings, empty when never stored.
func (h *harness) storedPause() (paused, reason string) {
	h.db.Read.QueryRow(`SELECT value FROM settings WHERE key = ?`, downloads.KeyPaused).Scan(&paused)
	h.db.Read.QueryRow(`SELECT value FROM settings WHERE key = ?`, downloads.KeyPauseReason).Scan(&reason)
	return paused, reason
}

// waitPaused waits until the queue is paused with reason, in memory and stored.
func (h *harness) waitPaused(reason downloads.PauseReason) {
	h.t.Helper()
	if !h.fake.WaitFor(func() bool {
		paused, stored := h.storedPause()
		return h.paused(reason) && paused == "1" && stored == string(reason)
	}) {
		paused, stored := h.storedPause()
		h.t.Fatalf("queue = %+v, stored pause %q %q, want paused with %s", h.status(), paused, stored, reason)
	}
}

// waitEnded waits until no mega-get runs.
func (h *harness) waitEnded() {
	h.t.Helper()
	if !h.fake.WaitFor(func() bool { active, _ := h.fake.Active(); return active == 0 }) {
		h.t.Fatal("mega-get never ended")
	}
}

// holdWriter begins a write transaction, as an import in this process does,
// or one in another process (a second DB on the same file).
func (h *harness) holdWriter(otherProcess bool) *sql.Tx {
	h.t.Helper()
	db := h.db
	if otherProcess {
		var seq int
		var name, path string
		if err := h.db.Read.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
			h.t.Fatal(err)
		}
		other, err := store.Open(context.Background(), path, 1)
		if err != nil {
			h.t.Fatal(err)
		}
		h.t.Cleanup(func() { other.Close() })
		db = other
	}
	held, err := db.Write.Begin()
	if err != nil {
		h.t.Fatal(err)
	}
	return held
}

// failOutcomes makes recording an outcome fail with an error that is not a
// busy writer, until the returned function runs. Canceling still works.
func (h *harness) failOutcomes() (repair func()) {
	h.t.Helper()
	h.exec(`CREATE TRIGGER fail_outcomes BEFORE UPDATE OF status ON download_items
		WHEN OLD.status = 'running' AND NEW.status <> 'canceled'
		BEGIN SELECT RAISE(ABORT, 'example failure'); END`)
	return func() { h.exec(`DROP TRIGGER fail_outcomes`) }
}

func expectHTTPError(t *testing.T, err error, status int, code string) {
	t.Helper()
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != status || he.Code != code {
		t.Fatalf("error = %v, want %d %s", err, status, code)
	}
}

func itemStatuses(d downloads.Download) []string {
	var out []string
	for _, it := range d.Items {
		out = append(out, it.Status)
	}
	return out
}

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

type downloadsFakeFile = downloadstest.File

func downloadsFileThatFails() downloadsFakeFile {
	return downloadsFakeFile{Name: "x", Err: errors.New("exec: mega-get could not start")}
}

// TestMain keeps the scheduler's logs out of test output unless -v is set.
func TestMain(m *testing.M) {
	flag.Parse()
	if !testing.Verbose() {
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	os.Exit(m.Run())
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}
