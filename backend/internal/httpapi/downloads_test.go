package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/downloads/downloadstest"
	"github.com/yexca/dltree/backend/internal/httpapi"
	"github.com/yexca/dltree/backend/internal/jobs"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

type summaryJSON struct {
	ID         int64
	WorkCode   string
	Folder     string
	Status     string
	TotalBytes int64
	Counts     downloads.Counts
}

type downloadJSON struct {
	summaryJSON
	Items []struct {
		ID        int64
		LinkID    int64
		FileName  string
		Status    string
		ErrorCode *string
	}
}

func seedDownloadWorks(t *testing.T, ts *testServer) {
	t.Helper()
	imp := workstest.AddImport(t, ts.db, workstest.Import{})
	workstest.AddWork(t, ts.db, workstest.Work{Code: "RJ01000001", Title: "Example title", Circle: "Example circle", ImportID: imp,
		Links: []workstest.Link{
			{Order: 0, FileName: "a.zip", URL: "https://mega.example/file/a", Size: 100},
			{Order: 1, FileName: "b.zip", URL: "https://mega.example/file/b", Size: 200},
		}})
	workstest.AddWork(t, ts.db, workstest.Work{Code: "RJ01000002", ImportID: imp,
		Links: []workstest.Link{{Order: 0, FileName: "c.zip", URL: "https://mega.example/file/c", Size: 300}}})
	workstest.AddWork(t, ts.db, workstest.Work{Code: "RJ01000003", ImportID: imp})
}

func (ts *testServer) linkID(name string) int64 {
	ts.t.Helper()
	var id int64
	if err := ts.db.Read.QueryRow(`SELECT id FROM download_links WHERE file_name = ?`, name).Scan(&id); err != nil {
		ts.t.Fatal(err)
	}
	return id
}

func (ts *testServer) queueDownload(code string) int64 {
	ts.t.Helper()
	w := ts.do(http.MethodPost, "/api/downloads", map[string]any{"works": []any{map[string]any{"code": code, "linkIds": nil}}})
	expectStatus(ts.t, w, http.StatusAccepted)
	res := decode[struct{ Downloads []summaryJSON }](ts.t, w)
	return res.Downloads[0].ID
}

func withUnavailableDownloads(o *httpapi.Options) {
	o.Downloads = downloads.New(downloads.Options{DB: o.DB, MEGA: downloadstest.New(), Dir: "",
		GetAvailable: func() error { return errors.New("missing") }})
}

func TestQueueRoutes(t *testing.T) {
	ts := newServer(t)
	w := ts.do(http.MethodGet, "/api/downloads/queue", nil)
	expectStatus(t, w, http.StatusOK)
	st := decode[map[string]any](t, w)
	want := []string{"available", "concurrency", "disk", "message", "pauseReason", "paused", "pendingBytes", "queued", "running"}
	if !reflect.DeepEqual(sortedKeys(st), want) || st["available"] != true || st["message"] != nil || st["pauseReason"] != nil {
		t.Fatalf("queue = %v", st)
	}
	disk := st["disk"].(map[string]any)
	if disk["freeBytes"] != float64(1<<40) || disk["minFreeBytes"] != float64(10240<<20) {
		t.Fatalf("disk = %v", disk)
	}

	w = ts.do(http.MethodPut, "/api/downloads/queue", map[string]any{"paused": true})
	expectStatus(t, w, http.StatusOK)
	if st := decode[map[string]any](t, w); st["paused"] != true || st["pauseReason"] != "manual" {
		t.Fatalf("paused = %v", st)
	}
	w = ts.do(http.MethodPut, "/api/downloads/queue", map[string]any{"paused": false})
	if st := decode[map[string]any](t, w); st["paused"] != false || st["pauseReason"] != nil {
		t.Fatalf("resumed = %v", st)
	}
	for _, body := range []any{map[string]any{}, map[string]any{"paused": "yes"}, map[string]any{"paused": true, "x": 1}} {
		expectError(t, ts.do(http.MethodPut, "/api/downloads/queue", body), http.StatusBadRequest, "invalid_request")
	}
	expectError(t, ts.serve(httptestRequest(http.MethodPut, "/api/downloads/queue", `{"paused":true}`, false)), http.StatusForbidden, "forbidden")

	un := newServer(t, withUnavailableDownloads)
	st = decode[map[string]any](t, un.do(http.MethodGet, "/api/downloads/queue", nil))
	if st["available"] != false || st["message"] == nil || st["disk"] != nil {
		t.Fatalf("unavailable queue = %v", st)
	}
	expectStatus(t, un.do(http.MethodPut, "/api/downloads/queue", map[string]any{"paused": true}), http.StatusOK)
	expectError(t, un.do(http.MethodPut, "/api/downloads/queue", map[string]any{"paused": false}), http.StatusServiceUnavailable, "downloads_unavailable")
}

func httptestRequest(method, target, body string, csrf bool) *http.Request {
	r := request(method, target, strings.NewReader(body))
	if !csrf {
		r.Header.Del("X-DLTree-Request")
	}
	return r
}

func TestCreateDownloadRoute(t *testing.T) {
	ts := newServer(t)
	seedDownloadWorks(t, ts)
	w := ts.do(http.MethodPost, "/api/downloads", map[string]any{"works": []any{
		map[string]any{"code": "RJ01000001", "linkIds": []int64{ts.linkID("b.zip")}},
		map[string]any{"code": "RJ01000003", "linkIds": nil},
		map[string]any{"code": "rj01000002", "linkIds": nil},
	}})
	expectStatus(t, w, http.StatusAccepted)
	res := decode[struct {
		Downloads []map[string]any
		Skipped   []downloads.Skipped
	}](t, w)
	if len(res.Downloads) != 2 || !reflect.DeepEqual(res.Skipped, []downloads.Skipped{{Code: "RJ01000003", Reason: "no_links"}}) {
		t.Fatalf("result = %+v", res)
	}
	d := res.Downloads[0]
	want := []string{"counts", "createdAt", "doneBytes", "errorCodes", "finishedAt", "folder", "id", "startedAt", "status", "totalBytes", "workCode", "workTitle"}
	if !reflect.DeepEqual(sortedKeys(d), want) || d["workCode"] != "RJ01000001" || d["totalBytes"] != 200.0 || d["status"] != "queued" ||
		d["workTitle"] != "Example title" || res.Downloads[1]["workCode"] != "RJ01000002" {
		t.Fatalf("download = %v", d)
	}

	errs := map[string]any{
		"unknown code":   map[string]any{"works": []any{map[string]any{"code": "RJ09999999", "linkIds": nil}}},
		"no works":       map[string]any{"works": []any{}},
		"missing works":  map[string]any{},
		"unknown field":  map[string]any{"works": []any{map[string]any{"code": "RJ01000001", "x": 1}}},
		"bad link":       map[string]any{"works": []any{map[string]any{"code": "RJ01000002", "linkIds": []int64{ts.linkID("a.zip")}}}},
		"code twice":     map[string]any{"works": []any{map[string]any{"code": "RJ01000003"}, map[string]any{"code": "RJ01000003"}}},
		"empty link ids": map[string]any{"works": []any{map[string]any{"code": "RJ01000001", "linkIds": []int64{}}}},
	}
	for name, body := range errs {
		w := ts.do(http.MethodPost, "/api/downloads", body)
		expectError(t, w, http.StatusBadRequest, "invalid_request")
		if name == "unknown code" && !strings.Contains(w.Body.String(), "RJ09999999") {
			t.Errorf("message does not name the code: %s", w.Body.String())
		}
	}

	ts.free.Store(10240<<20 + 99)
	w = ts.do(http.MethodPost, "/api/downloads", map[string]any{"works": []any{map[string]any{"code": "RJ01000001", "linkIds": nil}}})
	expectError(t, w, http.StatusInsufficientStorage, "insufficient_storage")
	if strings.Contains(w.Body.String(), ts.dlDir) {
		t.Fatalf("507 carries a path: %s", w.Body.String())
	}

	workstest.AddImport(t, ts.db, workstest.Import{Status: "running"})
	expectError(t, ts.do(http.MethodPost, "/api/downloads", map[string]any{"works": []any{map[string]any{"code": "RJ01000001"}}}),
		http.StatusConflict, "import_running")

	un := newServer(t, withUnavailableDownloads)
	seedDownloadWorks(t, un)
	expectError(t, un.do(http.MethodPost, "/api/downloads", map[string]any{"works": []any{map[string]any{"code": "RJ01000001"}}}),
		http.StatusServiceUnavailable, "downloads_unavailable")
}

func TestDownloadRoutes(t *testing.T) {
	ts := newServer(t)
	seedDownloadWorks(t, ts)
	a := ts.queueDownload("RJ01000001")
	b := ts.queueDownload("RJ01000002")
	path := func(id int64, suffix string) string { return "/api/downloads/" + itoa(id) + suffix }

	w := ts.do(http.MethodGet, path(a, ""), nil)
	expectStatus(t, w, http.StatusOK)
	d := decode[downloadJSON](t, w)
	if d.ID != a || len(d.Items) != 2 || d.Items[0].FileName != "a.zip" || d.Counts.Queued != 2 || d.Folder != "RJ01000001" {
		t.Fatalf("download = %+v", d)
	}
	item := decode[map[string]any](t, w)["items"].([]any)[0].(map[string]any)
	wantItem := []string{"attempts", "doneBytes", "errorCode", "exitCode", "fileName", "finishedAt", "id", "linkId", "message",
		"position", "sizeBytes", "startedAt", "status"}
	if !reflect.DeepEqual(sortedKeys(item), wantItem) {
		t.Fatalf("item keys = %v", sortedKeys(item))
	}
	expectError(t, ts.do(http.MethodGet, "/api/downloads/999", nil), http.StatusNotFound, "not_found")
	expectError(t, ts.do(http.MethodGet, "/api/downloads/abc", nil), http.StatusNotFound, "not_found")

	// Lists.
	page := decode[struct {
		Items []summaryJSON
		Total int
	}](t, ts.do(http.MethodGet, "/api/downloads", nil))
	if page.Total != 2 || page.Items[0].ID != a || page.Items[1].ID != b {
		t.Fatalf("active = %+v", page)
	}
	page = decode[struct {
		Items []summaryJSON
		Total int
	}](t, ts.do(http.MethodGet, "/api/downloads?view=active&work=rj01000002", nil))
	if page.Total != 1 || page.Items[0].ID != b {
		t.Fatalf("by work = %+v", page)
	}
	for _, query := range []string{"view=all", "view=history&status=queued", "status=failed", "view=unresolved&status=failed"} {
		expectError(t, ts.do(http.MethodGet, "/api/downloads?"+query, nil), http.StatusBadRequest, "invalid_request")
	}
	expectError(t, ts.do(http.MethodGet, "/api/downloads?pageSize=500", nil), http.StatusBadRequest, "invalid_request")

	// Cancel, then retry.
	w = ts.do(http.MethodPost, path(a, "/cancel"), nil)
	expectStatus(t, w, http.StatusOK)
	if d := decode[downloadJSON](t, w); d.Status != "canceled" || d.Counts.Canceled != 2 {
		t.Fatalf("canceled = %+v", d)
	}
	page = decode[struct {
		Items []summaryJSON
		Total int
	}](t, ts.do(http.MethodGet, "/api/downloads?view=history", nil))
	if page.Total != 1 || page.Items[0].ID != a {
		t.Fatalf("history = %+v", page)
	}
	for query, want := range map[string]int{"view=history&status=canceled": 1, "view=history&status=failed": 0, "view=unresolved": 0} {
		page = decode[struct {
			Items []summaryJSON
			Total int
		}](t, ts.do(http.MethodGet, "/api/downloads?"+query, nil))
		if page.Total != want {
			t.Fatalf("%s = %+v, want %d", query, page, want)
		}
	}
	w = ts.do(http.MethodPost, path(a, "/retry"), nil)
	expectStatus(t, w, http.StatusOK)
	if d := decode[downloadJSON](t, w); d.Status != "queued" || d.Counts.Queued != 2 {
		t.Fatalf("retried = %+v", d)
	}
	expectError(t, ts.do(http.MethodPost, "/api/downloads/999/cancel", nil), http.StatusNotFound, "not_found")
	expectError(t, ts.do(http.MethodPost, "/api/downloads/999/retry", nil), http.StatusNotFound, "not_found")
	expectError(t, ts.do(http.MethodGet, path(a, "/cancel"), nil), http.StatusNotFound, "not_found")

	ts.do(http.MethodPost, path(a, "/cancel"), nil)
	ts.free.Store(10240<<20 + 1)
	expectError(t, ts.do(http.MethodPost, path(a, "/retry"), nil), http.StatusInsufficientStorage, "insufficient_storage")
	ts.free.Store(1 << 40)

	// Queue writes during an import.
	workstest.AddImport(t, ts.db, workstest.Import{Status: "running"})
	for _, p := range []string{path(a, "/cancel"), path(a, "/retry")} {
		expectError(t, ts.do(http.MethodPost, p, nil), http.StatusConflict, "import_running")
	}
	expectError(t, ts.do(http.MethodPut, "/api/downloads/queue", map[string]any{"paused": true}), http.StatusConflict, "import_running")
	expectStatus(t, ts.do(http.MethodGet, "/api/downloads/queue", nil), http.StatusOK)

	// Unavailable: cancel still works, retry does not.
	un := newServer(t, withUnavailableDownloads)
	seedDownloadWorks(t, un)
	un.db.Write.Exec(`INSERT INTO downloads(work_id, folder, status, total_bytes, created_at) VALUES (1, 'x', 'queued', 100, '2026-01-01T00:00:00Z')`)
	un.db.Write.Exec(`INSERT INTO download_items(download_id, link_id, position, file_name, size_bytes, status) VALUES (1, 1, 0, 'a.zip', 100, 'queued')`)
	expectStatus(t, un.do(http.MethodPost, "/api/downloads/1/cancel", nil), http.StatusOK)
	expectError(t, un.do(http.MethodPost, "/api/downloads/1/retry", nil), http.StatusServiceUnavailable, "downloads_unavailable")
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestFolderPreviewRoute(t *testing.T) {
	ts := newServer(t)
	seedDownloadWorks(t, ts)
	get := func(q url.Values) map[string]string {
		w := ts.do(http.MethodGet, "/api/downloads/folder-preview?"+q.Encode(), nil)
		expectStatus(t, w, http.StatusOK)
		return decode[map[string]string](t, w)
	}
	if got := get(url.Values{"template": {"{circle}/{code}"}}); got["folder"] != "Example circle/RJ01000001" {
		t.Fatalf("example = %v", got)
	}
	if got := get(url.Values{"template": {"{circle}/{title}"}, "code": {"RJ01000002"}}); got["folder"] != "unknown/RJ01000002" {
		t.Fatalf("work = %v", got)
	}
	if got := get(url.Values{"code": {"RJ01000001"}}); got["folder"] != "RJ01000001" {
		t.Fatalf("stored = %v", got)
	}
	for _, bad := range []string{"", "/abs", "{nope}", "a//b"} {
		w := ts.do(http.MethodGet, "/api/downloads/folder-preview?"+url.Values{"template": {bad}}.Encode(), nil)
		expectError(t, w, http.StatusBadRequest, "invalid_request")
	}
}

func TestDownloadSettingsRoutes(t *testing.T) {
	ts := newServer(t)
	w := ts.do(http.MethodPut, "/api/settings", map[string]any{
		"download": map[string]any{"concurrency": 4, "folderTemplate": "{circle}/{code}", "minFreeMB": 0}})
	expectStatus(t, w, http.StatusOK)
	if w.Body.String() != `{"import":{"largeRemovalThresholdPercent":10},"download":{"concurrency":4,"folderTemplate":"{circle}/{code}","minFreeMB":0}}`+"\n" {
		t.Fatalf("saved = %s", w.Body.String())
	}
	// The queue applies the new concurrency at once.
	if st := decode[map[string]any](t, ts.do(http.MethodGet, "/api/downloads/queue", nil)); st["concurrency"] != 4.0 {
		t.Fatalf("queue concurrency = %v", st["concurrency"])
	}
	w = ts.do(http.MethodPut, "/api/settings", map[string]any{
		"import":   map[string]any{"largeRemovalThresholdPercent": 30},
		"download": map[string]any{"concurrency": 8, "folderTemplate": "{code}", "minFreeMB": 1048576}})
	expectStatus(t, w, http.StatusOK)

	for name, body := range map[string]any{
		"missing field":     map[string]any{"download": map[string]any{"concurrency": 2, "folderTemplate": "{code}"}},
		"concurrency 0":     map[string]any{"download": map[string]any{"concurrency": 0, "folderTemplate": "{code}", "minFreeMB": 1}},
		"concurrency 9":     map[string]any{"download": map[string]any{"concurrency": 9, "folderTemplate": "{code}", "minFreeMB": 1}},
		"min free too high": map[string]any{"download": map[string]any{"concurrency": 2, "folderTemplate": "{code}", "minFreeMB": 1048577}},
		"negative min free": map[string]any{"download": map[string]any{"concurrency": 2, "folderTemplate": "{code}", "minFreeMB": -1}},
		"bad template":      map[string]any{"download": map[string]any{"concurrency": 2, "folderTemplate": "../{code}", "minFreeMB": 1}},
		"unknown field":     map[string]any{"download": map[string]any{"concurrency": 2, "folderTemplate": "{code}", "minFreeMB": 1, "x": 1}},
		"valid import, bad download": map[string]any{"import": map[string]any{"largeRemovalThresholdPercent": 50},
			"download": map[string]any{"concurrency": 99, "folderTemplate": "{code}", "minFreeMB": 1}},
	} {
		w := ts.do(http.MethodPut, "/api/settings", body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, w.Code)
		}
	}
	// Nothing from a refused request was stored.
	imp, _ := jobs.LoadImportSettings(t.Context(), ts.db)
	dl, _ := downloads.LoadSettings(t.Context(), ts.db)
	if imp.LargeRemovalThresholdPercent != 30 || dl != (downloads.Settings{Concurrency: 8, FolderTemplate: "{code}", MinFreeMB: 1048576}) {
		t.Fatalf("stored = %+v %+v", imp, dl)
	}
}

func TestOverviewAndWorksDownloadFields(t *testing.T) {
	ts := newServer(t)
	seedDownloadWorks(t, ts)
	ts.db.Write.Exec(`UPDATE download_links SET downloaded_at = '2026-01-02T00:00:00Z' WHERE file_name = 'a.zip'`)
	ts.db.Write.Exec(`UPDATE works SET downloaded_link_count = 1 WHERE code = 'RJ01000001'`)
	ts.mega.SetFile("https://mega.example/file/c", downloadstest.File{Name: "c.zip", Size: 300, Partial: 120})
	ts.mega.Block("https://mega.example/file/c")
	id := ts.queueDownload("RJ01000002")
	ts.queue.Start()
	if !ts.mega.WaitFor(func() bool { return ts.queue.DoneBytes(id) == 120 || itemDone(ts) == 120 }) {
		t.Fatal("the item never ran")
	}

	o := decode[map[string]any](t, ts.do(http.MethodGet, "/api/overview", nil))
	links := o["links"].(map[string]any)
	dl := o["downloads"].(map[string]any)
	if links["downloaded"] != 1.0 || dl["running"] != 1.0 || dl["queued"] != 0.0 || dl["paused"] != false || dl["pauseReason"] != nil {
		t.Fatalf("overview links %v downloads %v", links, dl)
	}

	page := decode[map[string]any](t, ts.do(http.MethodGet, "/api/works?download=active", nil))
	items := page["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["code"] != "RJ01000002" || items[0].(map[string]any)["downloadActive"] != true {
		t.Fatalf("active works = %v", items)
	}
	page = decode[map[string]any](t, ts.do(http.MethodGet, "/api/works?download=partial", nil))
	if items := page["items"].([]any); len(items) != 1 || items[0].(map[string]any)["downloadedLinkCount"] != 1.0 {
		t.Fatalf("partial works = %v", items)
	}
	expectError(t, ts.do(http.MethodGet, "/api/works?download=queued", nil), http.StatusBadRequest, "invalid_request")

	work := decode[map[string]any](t, ts.do(http.MethodGet, "/api/works/RJ01000002", nil))
	l := work["links"].([]any)[0].(map[string]any)
	ad := l["activeDownload"].(map[string]any)
	if l["downloadedAt"] != nil || ad["status"] != "running" || ad["doneBytes"] != 120.0 || ad["downloadId"] != float64(id) {
		t.Fatalf("link = %v", l)
	}
	work = decode[map[string]any](t, ts.do(http.MethodGet, "/api/works/RJ01000001", nil))
	l = work["links"].([]any)[0].(map[string]any)
	if l["downloadedAt"] != "2026-01-02T00:00:00Z" || l["activeDownload"] != nil || work["downloadedLinkCount"] != 1.0 {
		t.Fatalf("downloaded work = %v", work)
	}

	ts.mega.Unblock("https://mega.example/file/c")
	if !ts.mega.WaitFor(func() bool {
		d, _ := ts.queue.Get(context.Background(), id)
		return d.Status == "completed"
	}) {
		t.Fatal("the item never completed")
	}
}

// itemDone is the progress of the only running item.
func itemDone(ts *testServer) int64 {
	var id int64
	ts.db.Read.QueryRow(`SELECT id FROM download_items WHERE status = 'running'`).Scan(&id)
	return ts.queue.DoneBytes(id)
}
