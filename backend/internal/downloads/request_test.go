package downloads_test

import (
	"context"
	"math"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

func countRows(t *testing.T, h *harness, table string) int {
	t.Helper()
	var n int
	if err := h.db.Read.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCreateSelectionAndSkips(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Title: "Example title", Circle: "Example circle",
		VoiceActors: []string{"Example VA 1", "Example VA 2"},
		Links: []workstest.Link{link(1, "b.zip", 200), link(0, "a.zip", 100), link(2, "c.zip", 300),
			{Order: 3, FileName: "old.zip", URL: url("old.zip"), Size: 5, Deleted: true}}})
	h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "d.zip", 10)}})
	h.addWork(workstest.Work{Code: "RJ01000003"})
	h.addWork(workstest.Work{Code: "RJ01000004", Deleted: true, Links: []workstest.Link{link(0, "e.zip", 10)}})
	// c.zip is already downloaded.
	h.exec(`UPDATE download_links SET downloaded_at = '2026-01-01T00:00:00Z' WHERE file_name = 'c.zip'`)
	h.setSetting(downloads.KeyFolderTemplate, "{circle}/{code} {voice_actor}")

	res := h.create(
		downloads.WorkRequest{Code: "rj01000001"}, // case-insensitive match
		downloads.WorkRequest{Code: "RJ01000003"},
		downloads.WorkRequest{Code: "RJ01000004"}, // removed works are allowed
	)
	if len(res.Downloads) != 2 || !reflect.DeepEqual(res.Skipped, []downloads.Skipped{{Code: "RJ01000003", Reason: downloads.SkipNoLinks}}) {
		t.Fatalf("result = %+v", res)
	}
	d := h.get(res.Downloads[0].ID)
	if d.WorkCode != "RJ01000001" || d.Folder != "Example circle/RJ01000001 Example VA 1" || d.Status != downloads.StatusQueued ||
		d.TotalBytes != 300 || d.Counts.Total != 2 || d.Counts.Queued != 2 {
		t.Fatalf("download = %+v", d.Summary)
	}
	// Default selection: active, not downloaded, in link order.
	if len(d.Items) != 2 || d.Items[0].FileName != "a.zip" || d.Items[1].FileName != "b.zip" ||
		d.Items[0].Position != 0 || d.Items[1].Position != 1 || d.Items[0].SizeBytes != 100 || d.Items[0].Attempts != 0 {
		t.Fatalf("items = %+v", d.Items)
	}
	if res.Downloads[1].WorkCode != "RJ01000004" || res.Downloads[1].Folder != "unknown/RJ01000004 unknown" {
		t.Fatalf("removed work download = %+v", res.Downloads[1])
	}

	// Queued links are left out; with nothing left the reason says so.
	res = h.create(downloads.WorkRequest{Code: "RJ01000001"})
	if len(res.Downloads) != 0 || res.Skipped[0].Reason != downloads.SkipAlreadyQueued {
		t.Fatalf("again = %+v", res)
	}
	// A chosen list may re-download a downloaded link, and leaves out queued ones.
	res = h.create(downloads.WorkRequest{Code: "RJ01000001", LinkIDs: []int64{h.linkID("RJ01000001", "c.zip"), h.linkID("RJ01000001", "a.zip")}})
	if len(res.Downloads) != 1 || res.Downloads[0].Counts.Total != 1 || res.Downloads[0].TotalBytes != 300 {
		t.Fatalf("chosen = %+v", res)
	}
	res = h.create(downloads.WorkRequest{Code: "RJ01000001", LinkIDs: []int64{h.linkID("RJ01000001", "a.zip")}})
	if len(res.Downloads) != 0 || res.Skipped[0].Reason != downloads.SkipAlreadyQueued {
		t.Fatalf("chosen queued = %+v", res)
	}

	// Everything downloaded: already_downloaded.
	h.exec(`UPDATE download_links SET downloaded_at = '2026-01-01T00:00:00Z' WHERE file_name = 'd.zip'`)
	res = h.create(downloads.WorkRequest{Code: "RJ01000002"})
	if len(res.Downloads) != 0 || !reflect.DeepEqual(res.Skipped, []downloads.Skipped{{Code: "RJ01000002", Reason: downloads.SkipAlreadyDownloaded}}) {
		t.Fatalf("downloaded = %+v", res)
	}
}

func TestCreateLeavesOutPar2(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.part1.rar", 100),
		link(1, "a.vol00+01.PAR2", 10), link(2, "a.par2.zip", 20), link(3, "a.vol01+02.par2", 10)}})
	h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "b.par2", 10)}})

	// The default selection leaves out .par2 files, in any case; a work with
	// nothing else has no links to take.
	res := h.create(downloads.WorkRequest{Code: "RJ01000001"}, downloads.WorkRequest{Code: "RJ01000002"})
	if len(res.Downloads) != 1 || !reflect.DeepEqual(res.Skipped, []downloads.Skipped{{Code: "RJ01000002", Reason: downloads.SkipNoLinks}}) {
		t.Fatalf("result = %+v", res)
	}
	d := h.get(res.Downloads[0].ID)
	if len(d.Items) != 2 || d.Items[0].FileName != "a.part1.rar" || d.Items[1].FileName != "a.par2.zip" || d.TotalBytes != 120 {
		t.Fatalf("items = %+v", d.Items)
	}

	// With the other files downloaded, the work counts as downloaded.
	h.exec(`UPDATE download_items SET status = 'completed'`)
	h.exec(`UPDATE download_links SET downloaded_at = '2026-01-01T00:00:00Z' WHERE file_name IN ('a.part1.rar', 'a.par2.zip')`)
	res = h.create(downloads.WorkRequest{Code: "RJ01000001"})
	if len(res.Downloads) != 0 || !reflect.DeepEqual(res.Skipped, []downloads.Skipped{{Code: "RJ01000001", Reason: downloads.SkipAlreadyDownloaded}}) {
		t.Fatalf("downloaded = %+v", res)
	}

	// Naming a .par2 file takes it.
	res = h.create(downloads.WorkRequest{Code: "RJ01000002", LinkIDs: []int64{h.linkID("RJ01000002", "b.par2")}})
	if len(res.Downloads) != 1 || res.Downloads[0].Counts.Total != 1 {
		t.Fatalf("chosen = %+v", res)
	}
}

func TestCreateRefusesAtomically(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 100)}})
	h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "b.zip", 100),
		{Order: 1, FileName: "gone.zip", URL: url("gone.zip"), Size: 1, Deleted: true}}})
	var goneID int64
	h.db.Read.QueryRow(`SELECT id FROM download_links WHERE file_name = 'gone.zip'`).Scan(&goneID)
	ok := downloads.WorkRequest{Code: "RJ01000001"}
	many := make([]downloads.WorkRequest, downloads.MaxRequestWorks+1)
	for i := range many {
		many[i] = ok
	}
	cases := map[string][]downloads.WorkRequest{
		"no works":                 nil,
		"too many works":           many,
		"unknown code":             {ok, {Code: "RJ09999999"}},
		"code twice":               {ok, {Code: "rj01000001"}},
		"empty code":               {ok, {Code: " "}},
		"empty link list":          {ok, {Code: "RJ01000002", LinkIDs: []int64{}}},
		"link of another work":     {ok, {Code: "RJ01000002", LinkIDs: []int64{h.linkID("RJ01000001", "a.zip")}}},
		"inactive link":            {ok, {Code: "RJ01000002", LinkIDs: []int64{goneID}}},
		"link that does not exist": {ok, {Code: "RJ01000002", LinkIDs: []int64{999}}},
	}
	for name, reqs := range cases {
		_, err := h.q.Create(context.Background(), reqs)
		expectHTTPError(t, err, http.StatusBadRequest, "invalid_request")
		if name == "unknown code" && !strings.Contains(err.Error(), "RJ09999999") {
			t.Errorf("unknown code message = %v", err)
		}
	}
	if n := countRows(t, h, "downloads"); n != 0 {
		t.Fatalf("%d downloads queued by refused requests", n)
	}
	if n := countRows(t, h, "download_items"); n != 0 {
		t.Fatalf("%d items queued by refused requests", n)
	}
}

func TestCreateSpaceCheck(t *testing.T) {
	h := newHarness(t)
	const mb = int64(1) << 20
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.bin", 300*mb)}})
	h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "b.bin", 200*mb), link(1, "c.bin", 100*mb)}})
	h.setSetting(downloads.KeyMinFreeMB, "1000")
	min := 1000 * mb

	// free - pending - new < minFree refuses; equal passes.
	h.free.Store(min + 300*mb - 1)
	_, err := h.q.Create(context.Background(), []downloads.WorkRequest{{Code: "RJ01000001"}})
	expectHTTPError(t, err, http.StatusInsufficientStorage, "insufficient_storage")
	msg := err.Error()
	for _, want := range []string{"1.3 GB free", "0 B pending", "300.0 MB requested", "1000.0 MB must stay free"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, h.dir) {
		t.Errorf("message carries a path: %q", msg)
	}
	h.free.Store(min + 300*mb)
	h.createOne("RJ01000001")

	// The queued 300 MB now count as pending, for the whole request.
	h.free.Store(min + 300*mb + 300*mb - 1)
	_, err = h.q.Create(context.Background(), []downloads.WorkRequest{{Code: "RJ01000002"}})
	expectHTTPError(t, err, http.StatusInsufficientStorage, "insufficient_storage")
	if !strings.Contains(err.Error(), "300.0 MB pending") {
		t.Errorf("message = %v", err)
	}
	h.free.Store(min + 600*mb)
	h.createOne("RJ01000002")

	st := h.status()
	if st.PendingBytes != 600*mb || st.Queued != 3 || st.Disk == nil || st.Disk.MinFreeBytes != min || st.Disk.FreeBytes != min+600*mb {
		t.Fatalf("status = %+v disk %+v", st, st.Disk)
	}
}

// Link sizes come from the workbook unchecked, so their sum may not fit. The
// space check still refuses while such items are queued.
func TestPendingBytesHugeSizes(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.bin", 1), link(1, "b.bin", 1)}})
	h.addWork(workstest.Work{Code: "RJ01000002", Links: []workstest.Link{link(0, "c.bin", 1)}})
	h.createOne("RJ01000001")
	h.exec(`UPDATE download_items SET size_bytes = ?`, int64(math.MaxInt64))
	if st := h.status(); st.PendingBytes != math.MaxInt64 || st.Queued != 2 {
		t.Fatalf("status = %+v", st)
	}
	_, err := h.q.Create(context.Background(), []downloads.WorkRequest{{Code: "RJ01000002"}})
	expectHTTPError(t, err, http.StatusInsufficientStorage, "insufficient_storage")
}

func TestUnavailable(t *testing.T) {
	quoted := t.TempDir() + `/with"quote`
	h := newHarness(t, func(o *downloads.Options) { o.Dir = quoted })
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 1)}})
	ok, msg := h.q.Availability()
	if ok || strings.Contains(msg, "with") || !strings.Contains(msg, "quote") {
		t.Fatalf("availability = %v %q", ok, msg)
	}
	_, err := h.q.Create(context.Background(), []downloads.WorkRequest{{Code: "RJ01000001"}})
	expectHTTPError(t, err, http.StatusServiceUnavailable, "downloads_unavailable")
	st := h.status()
	if st.Available || st.Message == nil {
		t.Fatalf("status = %+v", st)
	}
	// Pausing still works; resuming does not.
	if _, err := h.q.SetPaused(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	_, err = h.q.SetPaused(context.Background(), false)
	expectHTTPError(t, err, http.StatusServiceUnavailable, "downloads_unavailable")

	missing := newHarness(t, func(o *downloads.Options) {
		o.GetAvailable = func() error { return context.Canceled }
	})
	if ok, msg := missing.q.Availability(); ok || !strings.Contains(msg, "mega-get") {
		t.Fatalf("mega-get missing = %v %q", ok, msg)
	}
	unsupported := newHarness(t, func(o *downloads.Options) {
		o.GetAvailable = func() error { return downloads.UnavailableError("Not on this platform.") }
	})
	if ok, msg := unsupported.q.Availability(); ok || msg != "Not on this platform." {
		t.Fatalf("platform unsupported = %v %q", ok, msg)
	}
}

func TestFolderPreview(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000005", Title: "Work title", Circle: "Work circle", VoiceActors: []string{"VA"}})
	ctx := context.Background()
	tmpl := "{circle}/{code}"
	got, err := h.q.FolderPreview(ctx, &tmpl, "")
	if err != nil || got != "Example circle/RJ01000001" {
		t.Fatalf("example preview = %q, %v", got, err)
	}
	got, _ = h.q.FolderPreview(ctx, &tmpl, "rj01000005")
	if got != "Work circle/RJ01000005" {
		t.Fatalf("work preview = %q", got)
	}
	got, _ = h.q.FolderPreview(ctx, &tmpl, "RJ09999999")
	if got != "Example circle/RJ01000001" {
		t.Fatalf("unknown work preview = %q", got)
	}
	got, _ = h.q.FolderPreview(ctx, nil, "RJ01000005")
	if got != "RJ01000005" {
		t.Fatalf("stored template preview = %q", got)
	}
	bad := "../{code}"
	_, err = h.q.FolderPreview(ctx, &bad, "")
	expectHTTPError(t, err, http.StatusBadRequest, "invalid_request")
}

func TestRetrySkipsAlreadyQueuedLinks(t *testing.T) {
	h := newHarness(t)
	h.addWork(workstest.Work{Code: "RJ01000001", Links: []workstest.Link{link(0, "a.zip", 100), link(1, "b.zip", 200)}})
	ctx := context.Background()

	first := h.create(downloads.WorkRequest{Code: "RJ01000001"}).Downloads[0]
	if _, err := h.q.Cancel(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	// Queue a.zip in a second download, then retry the first download:
	// only b.zip should be re-queued, never a duplicate active item for a.zip.
	second := h.create(downloads.WorkRequest{Code: "RJ01000001", LinkIDs: []int64{h.linkID("RJ01000001", "a.zip")}}).Downloads[0]
	if second.Counts.Queued != 1 {
		t.Fatalf("second = %+v", second)
	}
	retried, err := h.q.Retry(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.Counts.Queued != 1 || retried.Counts.Canceled != 1 {
		t.Fatalf("retried counts = %+v, want 1 queued + 1 canceled", retried.Counts)
	}
}
