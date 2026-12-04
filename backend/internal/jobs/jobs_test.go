package jobs_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/importer"
	"github.com/yexca/dltree/backend/internal/jobs"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

// fakeImporter runs imports under the test's control: each Run reports the
// progress it is sent on steps and returns what it is sent on results.
type fakeImporter struct {
	started chan importer.Options
	steps   chan importer.Progress
	results chan fakeResult
}

type fakeResult struct {
	res importer.Result
	err error
}

func newFake() *fakeImporter {
	return &fakeImporter{
		started: make(chan importer.Options, 1),
		steps:   make(chan importer.Progress),
		results: make(chan fakeResult),
	}
}

func (f *fakeImporter) DetectKind(string) (importer.SourceKind, error) { return importer.KindXLSX, nil }

func (f *fakeImporter) Run(ctx context.Context, path string, opts importer.Options, progress func(importer.Progress)) (importer.Result, error) {
	f.started <- opts
	for {
		select {
		case p := <-f.steps:
			progress(p)
			f.steps <- p // acknowledge, so the test sees the update
		case r := <-f.results:
			return r.res, r.err
		case <-ctx.Done():
			return importer.Result{ImportID: 7, Status: "failed", ErrorCode: "canceled", Message: "The import was canceled."}, nil
		}
	}
}

func (f *fakeImporter) step(p importer.Progress) {
	f.steps <- p
	<-f.steps
}

func upload(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "upload-1")
	if err := os.WriteFile(p, []byte("PK\x03\x04"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func waitFor(t *testing.T, m *jobs.Manager, id string, cond func(jobs.Job) bool) jobs.Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := m.Get(id); ok && cond(j) {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	j, _ := m.Get(id)
	t.Fatalf("job never reached the condition: %+v", j)
	return j
}

func TestJobLifecycle(t *testing.T) {
	f := newFake()
	m := jobs.NewManager(f)
	path := upload(t)

	job, err := m.StartImport(path, importer.Options{SourceName: "Example.xlsx", Trigger: importer.TriggerWeb, FullSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != jobs.StatusQueued || job.Kind != "import" || job.SourceName != "Example.xlsx" || job.ImportID != nil || job.Progress != nil || len(job.ID) != 16 {
		t.Fatalf("new job = %+v", job)
	}
	if opts := <-f.started; !opts.FullSync || opts.Trigger != importer.TriggerWeb {
		t.Fatalf("options = %+v", opts)
	}
	if !m.Busy() {
		t.Fatal("manager not busy while a job runs")
	}
	if _, err := m.StartImport(upload(t), importer.Options{}); !errors.Is(err, jobs.ErrBusy) {
		t.Fatalf("second start = %v", err)
	}

	f.step(importer.Progress{ImportID: 3, Phase: importer.PhaseReading, Done: 0})
	j, _ := m.Get(job.ID)
	if j.Status != jobs.StatusRunning || j.StartedAt == nil || j.ImportID == nil || *j.ImportID != 3 || j.Progress.Total != nil {
		t.Fatalf("after first progress = %+v", j)
	}
	f.step(importer.Progress{ImportID: 3, Phase: importer.PhaseApplying, Done: 500, Total: 1000})
	j, _ = m.Get(job.ID)
	if j.Progress.Phase != "applying" || j.Progress.Done != 500 || *j.Progress.Total != 1000 {
		t.Fatalf("progress = %+v", j.Progress)
	}
	if active := m.List(true); len(active) != 1 {
		t.Fatalf("active jobs = %d", len(active))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("upload deleted while the job runs")
	}

	f.results <- fakeResult{res: importer.Result{ImportID: 3, Status: "completed"}}
	j = waitFor(t, m, job.ID, func(j jobs.Job) bool { return !j.Active() })
	if j.Status != jobs.StatusCompleted || j.FinishedAt == nil || j.Error != nil {
		t.Fatalf("finished = %+v", j)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("upload not deleted: %v", err)
	}
	if m.Busy() || len(m.List(true)) != 0 || len(m.List(false)) != 1 {
		t.Fatal("finished job still active")
	}
}

func TestStartImportRefusalDeletesUpload(t *testing.T) {
	f := newFake()
	m := jobs.NewManager(f)
	first, _ := m.StartImport(upload(t), importer.Options{})
	<-f.started
	second := upload(t)
	if _, err := m.StartImport(second, importer.Options{}); !errors.Is(err, jobs.ErrBusy) {
		t.Fatal(err)
	}
	if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("refused upload not deleted")
	}
	f.results <- fakeResult{res: importer.Result{ImportID: 1, Status: "completed"}}
	waitFor(t, m, first.ID, func(j jobs.Job) bool { return !j.Active() })
}

func TestFailedJobs(t *testing.T) {
	cases := []struct {
		name     string
		result   fakeResult
		wantCode string
		importID bool
	}{
		{"recorded failure", fakeResult{res: importer.Result{ImportID: 4, Status: "failed", ErrorCode: "large_removal", Message: "would remove 5 of 10 works (50%)"}}, "large_removal", true},
		{"cli import running", fakeResult{err: importer.ErrImportRunning}, "import_running", false},
		{"database unreachable", fakeResult{err: errors.New("disk I/O error at /config/dltree.db")}, "internal", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			m := jobs.NewManager(f)
			job, _ := m.StartImport(upload(t), importer.Options{})
			<-f.started
			f.results <- c.result
			j := waitFor(t, m, job.ID, func(j jobs.Job) bool { return !j.Active() })
			if j.Status != jobs.StatusFailed || j.Error == nil || j.Error.Code != c.wantCode || (j.ImportID != nil) != c.importID {
				t.Fatalf("job = %+v, error %+v", j, j.Error)
			}
			if c.wantCode == "large_removal" && j.Error.Message != "would remove 5 of 10 works (50%)" {
				t.Fatalf("message = %q", j.Error.Message)
			}
			if c.wantCode == "internal" && j.Error.Message != "The import could not start." {
				t.Fatalf("internal message leaks details: %q", j.Error.Message)
			}
		})
	}
}

func TestKeepsTwentyFinishedJobs(t *testing.T) {
	f := newFake()
	m := jobs.NewManager(f)
	var ids []string
	for i := 0; i < 23; i++ {
		job, err := m.StartImport(upload(t), importer.Options{})
		if err != nil {
			t.Fatal(err)
		}
		<-f.started
		f.results <- fakeResult{res: importer.Result{ImportID: int64(i + 1), Status: "completed"}}
		waitFor(t, m, job.ID, func(j jobs.Job) bool { return !j.Active() })
		ids = append(ids, job.ID)
	}
	list := m.List(false)
	if len(list) != 20 || list[0].ID != ids[22] || list[19].ID != ids[3] {
		t.Fatalf("kept %d jobs, newest %s", len(list), list[0].ID)
	}
	if _, ok := m.Get(ids[0]); ok {
		t.Fatal("oldest job still visible")
	}
}

func TestShutdownCancelsRunningImport(t *testing.T) {
	f := newFake()
	m := jobs.NewManager(f)
	path := upload(t)
	job, _ := m.StartImport(path, importer.Options{})
	<-f.started

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	j, _ := m.Get(job.ID)
	if j.Status != jobs.StatusFailed || j.Error.Code != "canceled" {
		t.Fatalf("job after shutdown = %+v", j)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("upload not deleted after shutdown")
	}
	if _, err := m.StartImport(upload(t), importer.Options{}); !errors.Is(err, jobs.ErrClosed) {
		t.Fatalf("start after shutdown = %v", err)
	}
}

func TestImportSettings(t *testing.T) {
	db := workstest.OpenDB(t)
	ctx := context.Background()
	s, err := jobs.LoadImportSettings(ctx, db)
	if err != nil || s.LargeRemovalThresholdPercent != 10 {
		t.Fatalf("default = %+v, %v", s, err)
	}
	if err := jobs.SaveImportSettings(ctx, db, jobs.ImportSettings{LargeRemovalThresholdPercent: 25}); err != nil {
		t.Fatal(err)
	}
	if err := jobs.SaveImportSettings(ctx, db, jobs.ImportSettings{LargeRemovalThresholdPercent: 30}); err != nil {
		t.Fatal(err)
	}
	if s, _ := jobs.LoadImportSettings(ctx, db); s.LargeRemovalThresholdPercent != 30 {
		t.Fatalf("stored = %+v", s)
	}
	db.Write.Exec(`UPDATE settings SET value = 'abc'`)
	if s, _ := jobs.LoadImportSettings(ctx, db); s.LargeRemovalThresholdPercent != 10 {
		t.Fatalf("invalid stored value = %+v", s)
	}
}
