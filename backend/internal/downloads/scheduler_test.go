package downloads_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fi.Size()
}

// seedQueue adds n works RJ0100000<i>, each with one link w<i>.zip, and
// queues them in order.
func seedQueue(h *harness, n int, block bool) []int64 {
	h.t.Helper()
	var ids []int64
	for i := 1; i <= n; i++ {
		name := "w" + strconv.Itoa(i) + ".zip"
		code := "RJ0100000" + strconv.Itoa(i)
		h.addWork(workstest.Work{Code: code, Links: []workstest.Link{link(0, name, 10)}})
		if block {
			h.fake.Block(url(name))
		}
		ids = append(ids, h.createOne(code))
	}
	return ids
}

func TestSchedulerOrderAndConcurrency(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a1.zip", 10), link(1, "a2.zip", 10)}})
	h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "b1.zip", 10)}})
	h.addWork(workstest.Work{Code: "RJ01000003", Links: []workstest.Link{link(0, "c1.zip", 10), link(1, "c2.zip", 10)}})
	all := []string{"a1.zip", "a2.zip", "b1.zip", "c1.zip", "c2.zip"}
	for _, n := range all {
		h.fake.Block(url(n))
	}
	a := h.createOne("RJ01000001")
	b := h.createOne("RJ01000002")
	c := h.createOne("RJ01000003")
	h.start()

	// Default concurrency 2: the first two items in queue order.
	h.waitStarted(2)
	time.Sleep(30 * time.Millisecond)
	// Items start in queue order; two started together may call mega-get in
	// either order.
	if got := sorted(h.fake.Started()); !reflect.DeepEqual(got, []string{url("a1.zip"), url("a2.zip")}) {
		t.Fatalf("started = %v", got)
	}
	if d := h.get(a); d.Status != downloads.StatusRunning || d.StartedAt == nil || d.Items[0].Attempts != 1 || d.Items[0].StartedAt == nil {
		t.Fatalf("running download = %+v", d)
	}
	if st := h.status(); st.Running != 2 || st.Queued != 3 || st.Concurrency != 2 {
		t.Fatalf("status = %+v", st)
	}

	// A live change to 3 starts one more at once.
	h.setSetting(downloads.KeyConcurrency, "3")
	h.waitStarted(3)
	if got := h.fake.Started()[2]; got != url("b1.zip") {
		t.Fatalf("third = %s", got)
	}
	// Lowering to 1 starts nothing until fewer than 1 run.
	h.setSetting(downloads.KeyConcurrency, "1")
	h.fake.Unblock(url("a1.zip"))
	h.fake.Unblock(url("a2.zip"))
	h.waitStatus(a, downloads.StatusCompleted)
	time.Sleep(30 * time.Millisecond)
	if n := len(h.fake.Started()); n != 3 {
		t.Fatalf("started %d with concurrency 1 and one running", n)
	}
	h.fake.Unblock(url("b1.zip"))
	h.waitStatus(b, downloads.StatusCompleted)
	h.waitStarted(4)
	time.Sleep(30 * time.Millisecond)
	if active, _ := h.fake.Active(); active != 1 {
		t.Fatalf("active = %d", active)
	}
	h.fake.Unblock(url("c1.zip"))
	h.fake.Unblock(url("c2.zip"))
	h.waitStatus(c, downloads.StatusCompleted)
	if got := h.fake.Started(); !reflect.DeepEqual(sorted(got[:2]), []string{url("a1.zip"), url("a2.zip")}) ||
		!reflect.DeepEqual(got[2:], []string{url("b1.zip"), url("c1.zip"), url("c2.zip")}) {
		t.Fatalf("order = %v", got)
	}
	if _, maxActive := h.fake.Active(); maxActive != 3 {
		t.Fatalf("max active = %d", maxActive)
	}
	h.waitIdle()
}

func TestPauseAndResume(t *testing.T) {
	h := newHarness(t)
	ids := seedQueue(h, 2, false)
	ctx := context.Background()
	st, err := h.q.SetPaused(ctx, true)
	if err != nil || !st.Paused || *st.PauseReason != downloads.PauseManual {
		t.Fatalf("pause = %+v, %v", st, err)
	}
	h.start()
	time.Sleep(50 * time.Millisecond)
	if n := len(h.fake.Started()); n != 0 {
		t.Fatalf("started %d while paused", n)
	}
	// The pause survives a restart.
	q2 := downloads.New(downloads.Options{DB: h.db, MEGA: h.fake, Dir: h.dir})
	if err := q2.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if c, _ := q2.Counts(ctx); !c.Paused || *c.PauseReason != downloads.PauseManual {
		t.Fatalf("after restart = %+v", c)
	}
	st, err = h.q.SetPaused(ctx, false)
	if err != nil || st.Paused || st.PauseReason != nil {
		t.Fatalf("resume = %+v, %v", st, err)
	}
	h.waitStatus(ids[1], downloads.StatusCompleted)
	h.waitStatus(ids[0], downloads.StatusCompleted)
}

func TestPauseLetsRunningItemsFinish(t *testing.T) {
	h := newHarness(t)
	h.setSetting(downloads.KeyConcurrency, "1")
	ids := seedQueue(h, 2, true)
	h.start()
	h.waitStarted(1)
	h.q.SetPaused(context.Background(), true)
	h.fake.Unblock(url("w1.zip"))
	h.waitStatus(ids[0], downloads.StatusCompleted)
	time.Sleep(30 * time.Millisecond)
	if n := len(h.fake.Started()); n != 1 || h.get(ids[1]).Status != downloads.StatusQueued {
		t.Fatalf("started %d after pause", n)
	}
}

func TestAutoPauses(t *testing.T) {
	cases := []struct {
		name   string
		result downloads.GetResult
		reason downloads.PauseReason
	}{
		{"quota", downloads.GetResult{ExitCode: 3, Problem: downloads.ProblemQuota, Message: "Transfer quota exceeded"}, downloads.PauseMegaQuota},
		{"unavailable", downloads.GetResult{ExitCode: 1, Problem: downloads.ProblemUnavailable, Message: "Unable to connect to service"}, downloads.PauseMegaUnavail},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			ids := seedQueue(h, 2, false)
			h.fake.SetResult(url("w1.zip"), c.result)
			h.setSetting(downloads.KeyConcurrency, "1")
			h.start()
			h.waitPaused(c.reason)
			h.waitIdle()
			d := h.get(ids[0])
			it := d.Items[0]
			if d.Status != downloads.StatusQueued || it.Status != downloads.StatusQueued || it.Attempts != 1 ||
				deref(it.ExitCode) != int64(c.result.ExitCode) || deref(it.Message) != c.result.Message || it.FinishedAt != nil {
				t.Fatalf("download = %+v item %+v", d.Summary, it)
			}
			if n := len(h.fake.Started()); n != 1 {
				t.Fatalf("started %d after the pause", n)
			}
			// Resume is the only way out; the item runs again.
			h.fake.SetResult(url("w1.zip"), downloads.GetResult{})
			if _, err := h.q.SetPaused(context.Background(), false); err != nil {
				t.Fatal(err)
			}
			d = h.waitStatus(ids[0], downloads.StatusCompleted)
			if d.Items[0].Attempts != 2 {
				t.Fatalf("attempts = %d", d.Items[0].Attempts)
			}
			h.waitStatus(ids[1], downloads.StatusCompleted)
		})
	}

	t.Run("client error", func(t *testing.T) {
		h := newHarness(t)
		ids := seedQueue(h, 1, false)
		h.fake.SetFile(url("w1.zip"), downloadsFileThatFails())
		h.start()
		h.waitPaused(downloads.PauseMegaUnavail)
		h.waitIdle()
		if d := h.get(ids[0]); d.Items[0].Status != downloads.StatusQueued {
			t.Fatalf("item = %+v", d.Items[0])
		}
	})

	t.Run("disk space", func(t *testing.T) {
		h := newHarness(t)
		const mb = int64(1) << 20
		h.setSetting(downloads.KeyMinFreeMB, "100")
		h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "big.bin", 50*mb)}})
		h.fake.SetFile(url("big.bin"), downloadsFile("big.bin", 10))
		id := h.createOne("RJ01000001")
		h.free.Store(150*mb - 1) // free - running pending - size < minFree
		h.start()
		h.waitPaused(downloads.PauseDiskSpace)
		if n := len(h.fake.Started()); n != 0 || h.get(id).Items[0].Status != downloads.StatusQueued || h.get(id).Items[0].Attempts != 0 {
			t.Fatalf("started %d; item %+v", n, h.get(id).Items[0])
		}
		h.free.Store(150 * mb)
		h.q.SetPaused(context.Background(), false)
		h.waitStatus(id, downloads.StatusCompleted)
	})

	t.Run("disk space counts running items", func(t *testing.T) {
		h := newHarness(t)
		const mb = int64(1) << 20
		h.setSetting(downloads.KeyMinFreeMB, "0")
		h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.bin", 60*mb), link(1, "b.bin", 60*mb)}})
		h.fake.SetFile(url("a.bin"), downloadsFile("a.bin", 10))
		h.fake.Block(url("a.bin"))
		id := h.createOne("RJ01000001")
		h.free.Store(100 * mb)
		h.start()
		h.waitPaused(downloads.PauseDiskSpace) // 100 - 60 (running) - 60 < 0
		h.waitStarted(1)
		if got := h.fake.Started(); len(got) != 1 {
			t.Fatalf("started = %v", got)
		}
		h.fake.Unblock(url("a.bin"))
		h.waitIdle()
		if d := h.get(id); !reflect.DeepEqual(itemStatuses(d), []string{"completed", "queued"}) || d.Status != downloads.StatusRunning {
			t.Fatalf("download %s items %v", d.Status, itemStatuses(d))
		}
	})

	t.Run("mega signed out", func(t *testing.T) {
		h := newHarness(t)
		ids := seedQueue(h, 3, true)
		h.start()
		h.waitStarted(2)
		if err := h.q.StopForSignOut(context.Background()); err != nil {
			t.Fatal(err)
		}
		// Running items are back in the queue before the call returns.
		for _, id := range ids {
			if d := h.get(id); d.Items[0].Status != downloads.StatusQueued || d.Status != downloads.StatusQueued {
				t.Fatalf("download %d = %s, item %s", id, d.Status, d.Items[0].Status)
			}
		}
		if !h.partialEmpty() {
			t.Fatalf("staging left: %v", h.partialEntries())
		}
		if c := h.fake.Canceled(); len(c) != 2 {
			t.Fatalf("canceled transfers = %v", c)
		}
		h.waitPaused(downloads.PauseMegaSignedOut)
		time.Sleep(30 * time.Millisecond)
		if n := len(h.fake.Started()); n != 2 {
			t.Fatalf("started %d after sign-out", n)
		}
	})
}

func downloadsFile(name string, size int64) downloadsFakeFile {
	return downloadsFakeFile{Name: name, Size: size}
}

// unresolved returns the ids of the unresolved view, in its order.
func unresolved(h *harness) []int64 {
	h.t.Helper()
	page, err := h.q.List(context.Background(), downloads.ListParams{View: downloads.ViewUnresolved, Page: 1, PageSize: 50})
	if err != nil {
		h.t.Fatal(err)
	}
	ids := []int64{}
	for _, d := range page.Items {
		ids = append(ids, d.ID)
	}
	if page.Total != len(ids) {
		h.t.Fatalf("total = %d, items %v", page.Total, ids)
	}
	return ids
}

func TestUnresolvedView(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 10), link(1, "b.zip", 10)}})
	h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "c.zip", 10)}})
	h.addWork(workstest.Work{Code: "RJ01000003", Links: []workstest.Link{link(0, "d.zip", 10)}})
	fail := downloads.GetResult{ExitCode: 9, Problem: downloads.ProblemFailed}
	h.fake.SetResult(url("a.zip"), fail)
	h.fake.SetResult(url("c.zip"), fail)
	first, other, gone := h.createOne("RJ01000001"), h.createOne("RJ01000002"), h.createOne("RJ01000003")
	h.exec(`UPDATE download_links SET is_deleted = 1, deleted_at = '2026-01-02T00:00:00Z' WHERE file_name = 'd.zip'`)
	h.start()
	for _, id := range []int64{first, other, gone} {
		h.waitStatus(id, downloads.StatusFailed)
	}
	h.exec(`UPDATE downloads SET finished_at = '2026-01-0' || id || 'T00:00:00Z'`)
	// The replaced link of RJ01000003 fails again on every retry, so it is not listed.
	if got := unresolved(h); !reflect.DeepEqual(got, []int64{other, first}) {
		t.Fatalf("unresolved = %v, want %v", got, []int64{other, first})
	}

	// A newer download of the same file replaces the old failure, while it
	// waits and after it fails too.
	if _, err := h.q.SetPaused(ctx, true); err != nil {
		t.Fatal(err)
	}
	second := h.createOne("RJ01000001")
	if got := unresolved(h); !reflect.DeepEqual(got, []int64{other}) {
		t.Fatalf("while queued again = %v", got)
	}
	if _, err := h.q.SetPaused(ctx, false); err != nil {
		t.Fatal(err)
	}
	h.waitStatus(second, downloads.StatusFailed)
	h.exec(`UPDATE downloads SET finished_at = '2026-01-09T00:00:00Z' WHERE id = ?`, second)
	if got := unresolved(h); !reflect.DeepEqual(got, []int64{second, other}) {
		t.Fatalf("after failing again = %v", got)
	}

	// Once the file is downloaded, no failure of it is left.
	h.fake.SetResult(url("a.zip"), downloads.GetResult{})
	if _, err := h.q.Retry(ctx, first); err != nil {
		t.Fatal(err)
	}
	h.waitStatus(first, downloads.StatusCompleted)
	if got := unresolved(h); !reflect.DeepEqual(got, []int64{other}) {
		t.Fatalf("after downloading = %v", got)
	}
}

func TestItemFailures(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{
		link(0, "gone.zip", 10), link(1, "fail.zip", 10), link(2, "empty.zip", 10), link(3, "ok.zip", 10)}})
	h.fake.SetResult(url("gone.zip"), downloads.GetResult{ExitCode: 54, Problem: downloads.ProblemLinkUnavailable,
		Message: "Failed to download " + h.dir + "/" + downloads.PartialDirName + "/1/x: resource not found"})
	h.fake.SetResult(url("fail.zip"), downloads.GetResult{ExitCode: 9, Problem: downloads.ProblemFailed, Message: strings.Repeat("x", 1500) + "end"})
	h.fake.SetFile(url("empty.zip"), downloadsFile("empty.zip", -1))
	id := h.createOne("RJ01000001")
	h.start()
	d := h.waitStatus(id, downloads.StatusFailed)
	h.waitIdle()
	gone, fail, empty, ok := d.Items[0], d.Items[1], d.Items[2], d.Items[3]
	if gone.Status != "failed" || deref(gone.ErrorCode) != downloads.ErrorLinkUnavailable || deref(gone.ExitCode) != int64(54) ||
		strings.Contains(*gone.Message, h.dir) || strings.Contains(*gone.Message, downloads.PartialDirName) || gone.FinishedAt == nil {
		t.Fatalf("gone = %+v (%q)", gone, deref(gone.Message))
	}
	if fail.Status != "failed" || deref(fail.ErrorCode) != downloads.ErrorMegaFailed || len([]rune(*fail.Message)) != 1000 ||
		!strings.HasSuffix(*fail.Message, "end") {
		t.Fatalf("fail = %+v", fail)
	}
	if empty.Status != "failed" || deref(empty.ErrorCode) != downloads.ErrorMegaFailed || deref(empty.ExitCode) != int64(0) {
		t.Fatalf("empty = %+v", empty)
	}
	if ok.Status != "completed" || ok.Message != nil || ok.DoneBytes != 10 {
		t.Fatalf("ok = %+v", ok)
	}
	if d.FinishedAt == nil || d.Counts.Failed != 3 || d.Counts.Completed != 1 || d.DoneBytes != 10 {
		t.Fatalf("download = %+v", d.Summary)
	}
	// Each code once, in item order.
	if want := []string{downloads.ErrorLinkUnavailable, downloads.ErrorMegaFailed}; !reflect.DeepEqual(d.ErrorCodes, want) {
		t.Fatalf("error codes = %v, want %v", d.ErrorCodes, want)
	}
}

func TestLinkRemoved(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 10), link(1, "b.zip", 10)}})
	id := h.createOne("RJ01000001")
	// A later import replaced the link set: the queued items point at old rows.
	h.exec(`UPDATE download_links SET is_deleted = 1, deleted_at = '2026-01-02T00:00:00Z' WHERE file_name = 'a.zip'`)
	h.start()
	d := h.waitStatus(id, downloads.StatusFailed)
	if a := d.Items[0]; a.Status != "failed" || deref(a.ErrorCode) != downloads.ErrorLinkRemoved || a.Attempts != 0 {
		t.Fatalf("removed item = %+v", a)
	}
	if d.Items[1].Status != "completed" {
		t.Fatalf("other item = %+v", d.Items[1])
	}
	if got := h.fake.Started(); !reflect.DeepEqual(got, []string{url("b.zip")}) {
		t.Fatalf("started = %v", got)
	}
}

func TestStalled(t *testing.T) {
	h := newHarness(t, withStall(80*time.Millisecond))
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 1000)}})
	h.fake.SetFile(url("a.zip"), downloadsFakeFile{Name: "a.zip", Size: 1000, Partial: 400})
	h.fake.Block(url("a.zip"))
	id := h.createOne("RJ01000001")
	h.start()
	h.waitStarted(1)
	staging := h.fake.Dir(url("a.zip"))
	// Progress is the staged bytes.
	if !h.fake.WaitFor(func() bool {
		d := h.get(id)
		return d.Items[0].DoneBytes == 400 && d.DoneBytes == 400
	}) {
		t.Fatalf("progress = %+v", h.get(id).Items[0])
	}
	d := h.waitStatus(id, downloads.StatusFailed)
	if it := d.Items[0]; deref(it.ErrorCode) != downloads.ErrorStalled || it.Message == nil {
		t.Fatalf("item = %+v", it)
	}
	h.waitIdle()
	if c := h.fake.Canceled(); !reflect.DeepEqual(c, []string{staging}) {
		t.Fatalf("canceled transfers = %v, want %s", c, staging)
	}
}

func TestCancel(t *testing.T) {
	h := newHarness(t)
	h.setSetting(downloads.KeyConcurrency, "1")
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 10), link(1, "b.zip", 10)}})
	h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "c.zip", 10)}})
	h.fake.Block(url("a.zip"))
	a := h.createOne("RJ01000001")
	b := h.createOne("RJ01000002")
	ctx := context.Background()

	// Cancel a queued download: nothing runs for it.
	d, err := h.q.Cancel(ctx, b)
	if err != nil || d.Status != downloads.StatusCanceled || d.FinishedAt == nil || d.Items[0].Status != "canceled" {
		t.Fatalf("cancel queued = %+v, %v", d, err)
	}
	h.start()
	h.waitStarted(1)
	staging := h.fake.Dir(url("a.zip"))

	// Cancel a running download: the client stops and the transfer is
	// canceled by its destination.
	d, err = h.q.Cancel(ctx, a)
	if err != nil || d.Status != downloads.StatusCanceled || !reflect.DeepEqual(itemStatuses(d), []string{"canceled", "canceled"}) {
		t.Fatalf("cancel running = %+v, %v", d, err)
	}
	h.waitIdle()
	if c := h.fake.Canceled(); !reflect.DeepEqual(c, []string{staging}) {
		t.Fatalf("canceled transfers = %v, want %s", c, staging)
	}
	time.Sleep(30 * time.Millisecond)
	if got := h.fake.Started(); len(got) != 1 {
		t.Fatalf("started = %v", got)
	}
	if d := h.get(a); d.Status != downloads.StatusCanceled || d.Items[0].Status != "canceled" {
		t.Fatalf("after stop = %+v", d)
	}
	// A finished download is returned unchanged.
	again, err := h.q.Cancel(ctx, a)
	if err != nil || !reflect.DeepEqual(again, h.get(a)) {
		t.Fatalf("cancel finished = %+v, %v", again, err)
	}
	if _, err := h.q.Cancel(ctx, 999); err != downloads.ErrNotFound {
		t.Fatalf("cancel unknown = %v", err)
	}

	// Retry queues the canceled items again; they run and complete.
	h.fake.Unblock(url("a.zip"))
	d, err = h.q.Retry(ctx, a)
	if err != nil || (d.Status != downloads.StatusQueued && d.Status != downloads.StatusRunning) || d.FinishedAt != nil {
		t.Fatalf("retry = %+v, %v", d, err)
	}
	d = h.waitStatus(a, downloads.StatusCompleted)
	if d.Items[0].Attempts != 2 || d.Items[1].Attempts != 1 {
		t.Fatalf("attempts = %d %d", d.Items[0].Attempts, d.Items[1].Attempts)
	}
	// Nothing to retry: unchanged.
	if again, err := h.q.Retry(ctx, a); err != nil || again.Status != downloads.StatusCompleted {
		t.Fatalf("retry completed = %+v, %v", again, err)
	}
	if _, err := h.q.Retry(ctx, 999); err != downloads.ErrNotFound {
		t.Fatalf("retry unknown = %v", err)
	}
}

func TestRetryFailedAndSpaceCheck(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 10)}})
	h.fake.SetResult(url("a.zip"), downloads.GetResult{ExitCode: 1, Problem: downloads.ProblemFailed, Message: "error"})
	id := h.createOne("RJ01000001")
	h.start()
	h.waitStatus(id, downloads.StatusFailed)
	h.waitIdle()
	h.setSetting(downloads.KeyMinFreeMB, "1")
	h.free.Store(1<<20 + 9)
	_, err := h.q.Retry(context.Background(), id)
	expectHTTPError(t, err, 507, "insufficient_storage")
	if h.get(id).Status != downloads.StatusFailed {
		t.Fatal("a refused retry changed the download")
	}
	h.free.Store(100 * gb)
	h.fake.SetResult(url("a.zip"), downloads.GetResult{})
	if _, err := h.q.Retry(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	d := h.waitStatus(id, downloads.StatusCompleted)
	if it := d.Items[0]; it.ErrorCode != nil || it.Message != nil || it.Attempts != 2 {
		t.Fatalf("item = %+v", it)
	}
}

// A download's start time is that of its last run, so its duration leaves out
// the time it lay finished before a retry.
func TestRetryStartTime(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	const old = "2026-01-01T00:00:00Z"
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 10), link(1, "b.zip", 10)}})
	h.fake.SetResult(url("a.zip"), downloads.GetResult{ExitCode: 1, Problem: downloads.ProblemFailed, Message: "error"})
	h.fake.Block(url("b.zip"))
	id := h.createOne("RJ01000001")
	h.start()
	if !h.fake.WaitFor(func() bool { d := h.get(id); return d.Counts.Failed == 1 && d.Counts.Running == 1 }) {
		t.Fatalf("download = %+v", h.get(id))
	}
	h.exec(`UPDATE downloads SET started_at = ? WHERE id = ?`, old, id)

	// Retried while another item runs, the run goes on.
	if _, err := h.q.Retry(ctx, id); err != nil {
		t.Fatal(err)
	}
	if d := h.get(id); deref(d.StartedAt) != old {
		t.Fatalf("started = %v after a retry while running, want %s", deref(d.StartedAt), old)
	}
	h.fake.Unblock(url("b.zip"))
	h.waitStatus(id, downloads.StatusFailed)
	h.waitIdle()

	// Retried after it finished, it has not started until an item does.
	if _, err := h.q.SetPaused(ctx, true); err != nil {
		t.Fatal(err)
	}
	h.fake.SetResult(url("a.zip"), downloads.GetResult{})
	d, err := h.q.Retry(ctx, id)
	if err != nil || d.StartedAt != nil || d.FinishedAt != nil {
		t.Fatalf("retried = %+v, %v; want no start or finish time", d.Summary, err)
	}
	if _, err := h.q.SetPaused(ctx, false); err != nil {
		t.Fatal(err)
	}
	if d := h.waitStatus(id, downloads.StatusCompleted); d.StartedAt == nil || *d.StartedAt == old {
		t.Fatalf("started = %v, want the retry's start", deref(d.StartedAt))
	}
}

func TestMoveIntoPlace(t *testing.T) {
	h := newHarness(t)
	h.setSetting(downloads.KeyFolderTemplate, "{circle}/{code}")
	h.addWork(workstest.Work{Code: "RJ01000001", Circle: "Example circle", Links: []workstest.Link{
		link(0, "new.zip", 10), link(1, "same.zip", 10), link(2, "other.zip", 10), link(3, "noext", 10)}})
	h.fake.SetFile(url("new.zip"), downloadsFile("new.zip", 10))
	h.fake.SetFile(url("same.zip"), downloadsFile("same.zip", 10))
	h.fake.SetFile(url("other.zip"), downloadsFile("other.zip", 10))
	h.fake.SetFile(url("noext"), downloadsFile("noext", 10))
	target := filepath.Join(h.dir, "Example circle", "RJ01000001")
	os.MkdirAll(target, 0o755)
	os.WriteFile(filepath.Join(target, "same.zip"), make([]byte, 10), 0o644)
	os.WriteFile(filepath.Join(target, "other.zip"), []byte("different size"), 0o644)
	os.WriteFile(filepath.Join(target, "other (1).zip"), []byte("taken"), 0o644)
	os.WriteFile(filepath.Join(target, "noext"), []byte("x"), 0o644)
	id := h.createOne("RJ01000001")
	h.start()
	d := h.waitStatus(id, downloads.StatusCompleted)
	h.waitIdle()
	if fileSize(t, filepath.Join(target, "new.zip")) != 10 || d.Items[0].Message != nil {
		t.Fatalf("new = %+v", d.Items[0])
	}
	if fileSize(t, filepath.Join(target, "same.zip")) != 10 || deref(d.Items[1].Message) != "already present" {
		t.Fatalf("same = %+v", d.Items[1])
	}
	if fileSize(t, filepath.Join(target, "other.zip")) != 14 || fileSize(t, filepath.Join(target, "other (1).zip")) != 5 ||
		fileSize(t, filepath.Join(target, "other (2).zip")) != 10 {
		t.Fatal("other.zip was not renamed to the first free (n)")
	}
	if fileSize(t, filepath.Join(target, "noext (1)")) != 10 {
		t.Fatal("noext was not renamed")
	}
	entries, _ := os.ReadDir(target)
	if len(entries) != 7 {
		t.Fatalf("target holds %d entries", len(entries))
	}
}

func TestCompletionMarksLinks(t *testing.T) {
	h := newHarness(t)
	shared := "https://mega.example/file/shared"
	wid := h.addWork(workstest.Work{Code: "RJ01000001", ChangedRevision: h.imp, UpdatedAt: "2026-01-01T00:00:00Z", Links: []workstest.Link{
		{Order: 0, FileName: "a.zip", URL: shared, Size: 10},
		{Order: 1, FileName: "b.zip", URL: url("b.zip"), Size: 10},
		{Order: 2, FileName: "a.par2", URL: url("a.par2"), Size: 10},
		{Order: 0, FileName: "old a.zip", URL: shared, Size: 10, Deleted: true},
	}})
	other := h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{{Order: 0, FileName: "x.zip", URL: shared, Size: 10}}})
	id := h.create(downloads.WorkRequest{Code: "RJ01000001",
		LinkIDs: []int64{h.linkID("RJ01000001", "a.zip"), h.linkID("RJ01000001", "a.par2")}}).Downloads[0].ID
	h.start()
	h.waitStatus(id, downloads.StatusCompleted)

	rows, _ := h.db.Read.Query(`SELECT work_id, file_name, downloaded_at FROM download_links ORDER BY id`)
	defer rows.Close()
	marked := map[string]bool{}
	for rows.Next() {
		var w int64
		var name string
		var at *string
		rows.Scan(&w, &name, &at)
		marked[name] = at != nil
		if at != nil && w != wid {
			t.Fatalf("another work's link %s was marked", name)
		}
	}
	if !marked["a.zip"] || !marked["old a.zip"] || !marked["a.par2"] || marked["b.zip"] || marked["x.zip"] {
		t.Fatalf("marked = %v", marked)
	}
	// The downloaded .par2 file is marked but not counted.
	var count, rev int64
	var updated string
	h.db.Read.QueryRow(`SELECT downloaded_link_count, changed_revision, updated_at FROM works WHERE id = ?`, wid).Scan(&count, &rev, &updated)
	if count != 1 || rev != h.imp || updated != "2026-01-01T00:00:00Z" {
		t.Fatalf("work: downloaded %d, revision %d, updated %s", count, rev, updated)
	}
	h.db.Read.QueryRow(`SELECT downloaded_link_count FROM works WHERE id = ?`, other).Scan(&count)
	if count != 0 {
		t.Fatalf("other work count = %d", count)
	}
}

// A CLI import holds the writer from another process, past the busy timeout:
// what finishes meanwhile is recorded once the import ends.
func TestOutcomesWaitForAnotherProcess(t *testing.T) {
	h := newHarness(t)
	ids := seedQueue(h, 2, true)
	h.fake.SetResult(url("w2.zip"), downloads.GetResult{ExitCode: 1, Problem: downloads.ProblemQuota})
	h.start()
	h.waitStarted(2)
	h.exec(`PRAGMA busy_timeout = 10`)
	held := h.holdWriter(true)
	defer held.Rollback()

	h.fake.Unblock(url("w1.zip"))
	h.fake.Unblock(url("w2.zip"))
	h.waitEnded()
	time.Sleep(200 * time.Millisecond) // several busy timeouts
	if d := h.get(ids[0]); d.Status != downloads.StatusRunning {
		t.Fatalf("status while the writer is held = %s", d.Status)
	}
	if err := held.Rollback(); err != nil {
		t.Fatal(err)
	}

	h.waitStatus(ids[0], downloads.StatusCompleted)
	h.waitPaused(downloads.PauseMegaQuota)
	h.waitStatus(ids[1], downloads.StatusQueued)
	var marked int
	h.db.Read.QueryRow(`SELECT COUNT(*) FROM download_links WHERE downloaded_at IS NOT NULL`).Scan(&marked)
	if marked != 1 {
		t.Fatalf("downloaded links = %d, want 1", marked)
	}
}

// The tests below run on synctest's clock: minutes of waiting pass at once.

// An import may hold the writer for longer than any limit. What ended
// meanwhile is recorded once it is free, and the queue stays paused and full
// until then.
func TestOutcomesOutlastLongImport(t *testing.T) {
	for _, c := range []struct {
		name         string
		otherProcess bool
	}{{"in the server", false}, {"in another process", true}} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t, withSlowSample())
				h.setSetting(downloads.KeyConcurrency, "3")
				h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 10), link(1, "b.zip", 10)}})
				h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "quota.zip", 10)}})
				h.addWork(workstest.Work{Code: "RJ01000003", Links: []workstest.Link{link(0, "next.zip", 10)}})
				for _, n := range []string{"a.zip", "b.zip", "quota.zip"} {
					h.fake.Block(url(n))
				}
				h.fake.SetResult(url("quota.zip"), downloads.GetResult{ExitCode: 17, Problem: downloads.ProblemQuota, Message: "Transfer quota exceeded"})
				done, quota, next := h.createOne("RJ01000001"), h.createOne("RJ01000002"), h.createOne("RJ01000003")
				h.start()
				h.waitStarted(3)
				held := h.holdWriter(c.otherProcess)
				defer held.Rollback()

				h.fake.Unblock(url("quota.zip"))
				h.fake.Unblock(url("a.zip"))
				time.Sleep(time.Minute)
				h.fake.Unblock(url("b.zip"))
				h.waitEnded()
				ended := store.Timestamp(time.Now())
				time.Sleep(10 * time.Minute)

				for _, it := range h.get(done).Items {
					if it.Status != downloads.StatusRunning || it.DoneBytes != it.SizeBytes {
						t.Errorf("item while the writer is held = %+v", it)
					}
				}
				if stored, _ := h.storedPause(); !h.paused(downloads.PauseMegaQuota) || stored == "1" {
					t.Errorf("queue while the writer is held = %+v, stored pause %q", h.status(), stored)
				}
				if err := held.Rollback(); err != nil {
					t.Fatal(err)
				}

				// The finish time is when the last item ended, not when the
				// writer was free.
				if d := h.waitStatus(done, downloads.StatusCompleted); deref(d.FinishedAt) != ended || deref(d.Items[1].FinishedAt) != ended {
					t.Fatalf("finished at %v, item %v, want %s", deref(d.FinishedAt), deref(d.Items[1].FinishedAt), ended)
				}
				h.waitPaused(downloads.PauseMegaQuota)
				if d := h.waitStatus(quota, downloads.StatusQueued); deref(d.Items[0].ExitCode) != int64(17) {
					t.Fatalf("quota item = %+v", d.Items[0])
				}
				time.Sleep(time.Minute)
				if got := h.fake.Started(); len(got) != 3 {
					t.Fatalf("started = %v, want each once and none after the pause", got)
				}
				h.fake.SetResult(url("quota.zip"), downloads.GetResult{})
				if _, err := h.q.SetPaused(context.Background(), false); err != nil {
					t.Fatal(err)
				}
				h.waitStatus(quota, downloads.StatusCompleted)
				h.waitStatus(next, downloads.StatusCompleted)
			})
		})
	}
}

// An outcome that cannot be written for another reason is tried again, and
// logged now and then only.
func TestOutcomeRetriedAfterError(t *testing.T) {
	var logs bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(before)
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, withSlowSample())
		id := seedQueue(h, 1, false)[0]
		repair := h.failOutcomes()
		h.start()
		h.waitStarted(1)
		time.Sleep(time.Hour)
		if d := h.get(id); d.Status != downloads.StatusRunning {
			t.Fatalf("status = %s", d.Status)
		}
		repair()
		time.Sleep(10 * time.Second)
		if d := h.get(id); d.Status != downloads.StatusCompleted || d.Items[0].Attempts != 1 {
			t.Fatalf("after the repair = %+v", d)
		}
	})
	if n := strings.Count(logs.String(), "example failure"); n < 1 || n > 7 {
		t.Fatalf("logged %d times in an hour:\n%s", n, logs.String())
	}
}

// A download canceled and retried while an outcome waits keeps its new state,
// and does not start again before the old run is through.
func TestCancelAndRetryWhileOutcomeWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, withSlowSample())
		ctx := context.Background()
		id := seedQueue(h, 1, false)[0]
		repair := h.failOutcomes()
		h.start()
		h.waitStarted(1)
		time.Sleep(time.Second)
		if d, err := h.q.Cancel(ctx, id); err != nil || d.Status != downloads.StatusCanceled {
			t.Fatalf("cancel = %+v, %v", d, err)
		}
		if d, err := h.q.Retry(ctx, id); err != nil || d.Status != downloads.StatusQueued {
			t.Fatalf("retry = %+v, %v", d, err)
		}
		repair()
		time.Sleep(time.Second)
		if d := h.get(id); d.Status != downloads.StatusQueued || len(h.fake.Started()) != 1 {
			t.Fatalf("while the outcome waits: %s, started %v", d.Status, h.fake.Started())
		}
		time.Sleep(10 * time.Second)
		if d := h.get(id); d.Status != downloads.StatusCompleted || d.Items[0].Attempts != 2 {
			t.Fatalf("after the retry = %+v", d)
		}
	})
}

// A resume that comes while a quota pause waits to be stored wins over it.
func TestResumeWhilePauseWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, withSlowSample())
		id := seedQueue(h, 1, false)[0]
		h.fake.SetResult(url("w1.zip"), downloads.GetResult{ExitCode: 17, Problem: downloads.ProblemQuota})
		repair := h.failOutcomes()
		h.start()
		h.waitStarted(1)
		time.Sleep(time.Second)
		if !h.paused(downloads.PauseMegaQuota) {
			t.Fatalf("queue = %+v", h.status())
		}
		h.fake.SetResult(url("w1.zip"), downloads.GetResult{})
		if st, err := h.q.SetPaused(context.Background(), false); err != nil || st.Paused {
			t.Fatalf("resume = %+v, %v", st, err)
		}
		repair()
		time.Sleep(10 * time.Second)
		if stored, _ := h.storedPause(); h.status().Paused || stored != "0" {
			t.Fatalf("queue = %+v, stored pause %q", h.status(), stored)
		}
		if d := h.get(id); d.Status != downloads.StatusCompleted {
			t.Fatalf("status = %s", d.Status)
		}
	})
}

// Signing out while an outcome waits records that outcome, then returns.
func TestSignOutWhileOutcomeWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, withSlowSample())
		ids := seedQueue(h, 2, true)
		h.start()
		h.waitStarted(2)
		held := h.holdWriter(false)
		defer held.Rollback()
		h.fake.Unblock(url("w1.zip"))
		time.AfterFunc(5*time.Minute, func() { held.Rollback() })
		if err := h.q.StopForSignOut(context.Background()); err != nil {
			t.Fatal(err)
		}
		if a, b := h.get(ids[0]).Status, h.get(ids[1]).Status; a != downloads.StatusCompleted || b != downloads.StatusQueued {
			t.Fatalf("after the sign-out: %s and %s", a, b)
		}
		h.waitPaused(downloads.PauseMegaSignedOut)
	})
}

// shutdown stops the queue as the server does and returns how long it took.
func (h *harness) shutdown() time.Duration {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	start := time.Now()
	if err := h.q.Shutdown(ctx); err != nil {
		h.t.Fatalf("shutdown after %s: %v", time.Since(start), err)
	}
	return time.Since(start)
}

func TestShutdownWhileOutcomeWaits(t *testing.T) {
	t.Run("the writer stays busy", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t, withSlowSample())
			id := seedQueue(h, 1, true)[0]
			h.start()
			h.waitStarted(1)
			held := h.holdWriter(true)
			defer held.Rollback()
			h.fake.Unblock(url("w1.zip"))
			time.Sleep(time.Minute)
			if d := h.shutdown(); d > 10*time.Second {
				t.Fatalf("shutdown took %s", d)
			}
			if d := h.get(id); d.Status != downloads.StatusRunning {
				t.Fatalf("status = %s", d.Status)
			}
			held.Rollback()

			// The next start fetches the item again and finds the file.
			h.q = downloads.New(downloads.Options{DB: h.db, MEGA: h.fake, Dir: h.dir,
				DiskSpace: func(string) (int64, int64, error) { return 100 * gb, 200 * gb, nil }})
			if err := h.q.Recover(context.Background()); err != nil {
				t.Fatal(err)
			}
			if d := h.get(id); d.Status != downloads.StatusQueued || d.Items[0].Status != downloads.StatusQueued {
				t.Fatalf("recovered = %s / %s", d.Status, d.Items[0].Status)
			}
			h.start()
			if d := h.waitStatus(id, downloads.StatusCompleted); deref(d.Items[0].Message) != "already present" {
				t.Fatalf("item = %+v", d.Items[0])
			}
		})
	})

	t.Run("the import stops with the server", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t, withSlowSample())
			id := seedQueue(h, 1, true)[0]
			h.start()
			h.waitStarted(1)
			held := h.holdWriter(false)
			defer held.Rollback()
			h.fake.Unblock(url("w1.zip"))
			time.Sleep(10 * time.Minute)
			time.AfterFunc(2*time.Second, func() { held.Rollback() })
			h.shutdown()
			if d := h.get(id); d.Status != downloads.StatusCompleted {
				t.Fatalf("status = %s", d.Status)
			}
		})
	})
}

// An item that waits for the writer to start, or to fail because its link was
// removed, stays queued and does not hold up the shutdown.
func TestShutdownWhileStartWaits(t *testing.T) {
	for _, removed := range []bool{false, true} {
		t.Run("link removed "+strconv.FormatBool(removed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t, withSlowSample())
				id := seedQueue(h, 1, false)[0]
				if removed {
					h.exec(`UPDATE download_links SET is_deleted = 1, deleted_at = '2026-01-02T00:00:00Z'`)
				}
				held := h.holdWriter(false)
				defer held.Rollback()
				h.start()
				time.Sleep(10 * time.Minute)
				if d := h.shutdown(); d > time.Second {
					t.Fatalf("shutdown took %s", d)
				}
				if d := h.get(id); d.Status != downloads.StatusQueued || len(h.fake.Started()) != 0 {
					t.Fatalf("status = %s, started %v", d.Status, h.fake.Started())
				}
			})
		})
	}
}

func TestRecover(t *testing.T) {
	h := newHarness(t)
	ids := seedQueue(h, 2, false)
	// A previous process left an item running and staged data behind.
	h.exec(`UPDATE download_items SET status = 'running', attempts = 1, started_at = '2026-01-01T00:00:00Z'
		WHERE download_id = ?`, ids[0])
	h.exec(`UPDATE downloads SET status = 'running', started_at = '2026-01-01T00:00:00Z' WHERE id = ?`, ids[0])
	junk := filepath.Join(h.dir, downloads.PartialDirName, "77")
	os.MkdirAll(junk, 0o755)
	os.WriteFile(filepath.Join(junk, "part"), []byte("x"), 0o644)

	q := downloads.New(downloads.Options{DB: h.db, MEGA: h.fake, Dir: h.dir,
		DiskSpace: func(string) (int64, int64, error) { return 100 * gb, 200 * gb, nil }})
	if err := q.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := h.get(ids[0]); d.Status != downloads.StatusQueued || d.Items[0].Status != downloads.StatusQueued {
		t.Fatalf("recovered = %s / %s", d.Status, d.Items[0].Status)
	}
	if !h.partialEmpty() {
		t.Fatalf("staging = %v", h.partialEntries())
	}
	q.Start()
	t.Cleanup(func() { q.Shutdown(context.Background()) })
	h.q = q
	if !h.fake.WaitFor(func() bool { return h.fake.CancelAllCount() == 1 }) {
		t.Fatal("MEGAcmd's transfers were not canceled at start")
	}
	d := h.waitStatus(ids[0], downloads.StatusCompleted)
	if d.Items[0].Attempts != 2 {
		t.Fatalf("attempts = %d", d.Items[0].Attempts)
	}
	h.waitStatus(ids[1], downloads.StatusCompleted)
}

func TestShutdownRequeues(t *testing.T) {
	h := newHarness(t)
	ids := seedQueue(h, 3, true)
	h.start()
	h.waitStarted(2)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.q.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if d := h.get(id); d.Status != downloads.StatusQueued || d.Items[0].Status != downloads.StatusQueued {
			t.Fatalf("download %d = %s, item %s", id, d.Status, d.Items[0].Status)
		}
	}
	if len(h.fake.Canceled()) != 2 || !h.partialEmpty() {
		t.Fatalf("canceled %v, staging %v", h.fake.Canceled(), h.partialEntries())
	}
	if n := len(h.fake.Started()); n != 2 {
		t.Fatalf("started %d", n)
	}
}

// TestEndToEnd drives a batch through the scheduler with the Go fake: a
// folder template, several works and files, mixed outcomes, and the files
// in place at the end. Integration runs of the image drive the real client
// against internal/mega/testdata/fake-megacmd.
func TestEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.setSetting(downloads.KeyFolderTemplate, "{circle}/{sale_year}/{code} {title}")
	h.setSetting(downloads.KeyConcurrency, "3")
	var reqs []downloads.WorkRequest
	for i := 1; i <= 12; i++ {
		code := "RJ0100" + strconv.Itoa(1000+i)
		var links []workstest.Link
		for j := 0; j < 1+i%3; j++ {
			name := code + ".part" + strconv.Itoa(j+1) + ".rar"
			links = append(links, workstest.Link{Order: j, FileName: name, URL: url(code + "-" + strconv.Itoa(j)), Size: int64(100 + j)})
			h.fake.SetFile(url(code+"-"+strconv.Itoa(j)), downloadsFile(name, int64(100+j)))
		}
		h.addWork(workstest.Work{Code: code, Title: "Example title " + strconv.Itoa(i), Circle: "Example circle",
			SaleDate: "2026-01-0" + strconv.Itoa(1+i%9), Links: links})
		reqs = append(reqs, downloads.WorkRequest{Code: code})
	}
	h.fake.SetResult(url("RJ01001005-1"), downloads.GetResult{ExitCode: 54, Problem: downloads.ProblemLinkUnavailable, Message: "not found"})
	res := h.create(reqs...)
	if len(res.Downloads) != 12 {
		t.Fatalf("queued %d", len(res.Downloads))
	}
	h.start()
	for _, s := range res.Downloads {
		want := downloads.StatusCompleted
		if s.WorkCode == "RJ01001005" {
			want = downloads.StatusFailed
		}
		h.waitStatus(s.ID, want)
	}
	h.waitIdle()
	if _, maxActive := h.fake.Active(); maxActive > 3 {
		t.Fatalf("max active = %d", maxActive)
	}
	for i := 1; i <= 12; i++ {
		code := "RJ0100" + strconv.Itoa(1000+i)
		dir := filepath.Join(h.dir, "Example circle", "2026", code+" Example title "+strconv.Itoa(i))
		for j := 0; j < 1+i%3; j++ {
			path := filepath.Join(dir, code+".part"+strconv.Itoa(j+1)+".rar")
			if code == "RJ01001005" && j == 1 {
				if _, err := os.Stat(path); err == nil {
					t.Fatal("a failed item left a file")
				}
				continue
			}
			if fileSize(t, path) != int64(100+j) {
				t.Fatalf("%s has the wrong size", path)
			}
		}
	}
	var downloaded int
	h.db.Read.QueryRow(`SELECT SUM(downloaded_link_count) FROM works`).Scan(&downloaded)
	if downloaded != 23 { // 1+2+3 per 3 works x 4, minus the failed link
		t.Fatalf("downloaded links = %d", downloaded)
	}
	page, err := h.q.List(context.Background(), downloads.ListParams{View: downloads.ViewHistory, Page: 1, PageSize: 50})
	if err != nil || page.Total != 12 {
		t.Fatalf("history = %+v, %v", page, err)
	}
	active, _ := h.q.List(context.Background(), downloads.ListParams{View: downloads.ViewActive, Page: 1, PageSize: 50})
	if active.Total != 0 {
		t.Fatalf("active = %+v", active)
	}
	st := h.status()
	if st.Running != 0 || st.Queued != 0 || st.PendingBytes != 0 || st.Paused {
		t.Fatalf("status = %+v", st)
	}
}

func TestList(t *testing.T) {
	h := newHarness(t)
	ids := seedQueue(h, 3, false)
	h.fake.Block(url("w9.zip"))
	ctx := context.Background()
	h.exec(`UPDATE downloads SET status = 'completed', finished_at = '2026-01-02T00:00:00Z' WHERE id = ?`, ids[0])
	h.exec(`UPDATE downloads SET status = 'failed', finished_at = '2026-01-03T00:00:00Z' WHERE id = ?`, ids[1])
	page, err := h.q.List(ctx, downloads.ListParams{View: downloads.ViewHistory, Page: 1, PageSize: 50})
	if err != nil || page.Total != 2 || page.Items[0].ID != ids[1] || page.Items[1].ID != ids[0] {
		t.Fatalf("history = %+v, %v", page, err)
	}
	page, _ = h.q.List(ctx, downloads.ListParams{View: downloads.ViewActive, Page: 1, PageSize: 50})
	if page.Total != 1 || page.Items[0].ID != ids[2] || page.Items[0].WorkCode != "RJ01000003" || page.Items[0].Counts.Queued != 1 {
		t.Fatalf("active = %+v", page)
	}
	page, _ = h.q.List(ctx, downloads.ListParams{View: downloads.ViewHistory, WorkCode: "rj01000001", Page: 1, PageSize: 50})
	if page.Total != 1 || page.Items[0].ID != ids[0] {
		t.Fatalf("by work = %+v", page)
	}
	page, _ = h.q.List(ctx, downloads.ListParams{View: downloads.ViewHistory, WorkCode: "RJ09999999", Page: 1, PageSize: 50})
	if page.Total != 0 || page.Items == nil {
		t.Fatalf("unknown work = %+v", page)
	}
	page, _ = h.q.List(ctx, downloads.ListParams{View: downloads.ViewHistory, Status: downloads.StatusFailed, Page: 1, PageSize: 50})
	if page.Total != 1 || page.Items[0].ID != ids[1] {
		t.Fatalf("failed history = %+v", page)
	}
	page, _ = h.q.List(ctx, downloads.ListParams{View: downloads.ViewHistory, Page: 2, PageSize: 1})
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != ids[0] {
		t.Fatalf("page 2 = %+v", page)
	}
	if _, err := h.q.Get(ctx, 999); err != downloads.ErrNotFound {
		t.Fatalf("get unknown = %v", err)
	}
}
