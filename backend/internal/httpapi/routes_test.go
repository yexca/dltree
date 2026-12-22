package httpapi_test

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/yexca/dltree/backend/internal/auth"
	"github.com/yexca/dltree/backend/internal/httpapi"
	"github.com/yexca/dltree/backend/internal/jobs"
	"github.com/yexca/dltree/backend/internal/works"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

func seedWorks(t *testing.T, ts *testServer) (imp1, imp2 int64) {
	t.Helper()
	imp1 = workstest.AddImport(t, ts.db, workstest.Import{Errors: 2})
	imp2 = workstest.AddImport(t, ts.db, workstest.Import{StartedAt: "2026-01-02T00:00:00Z", FinishedAt: "2026-01-02T00:01:00Z"})
	workstest.AddWork(t, ts.db, workstest.Work{Code: "RJ01000001", Title: "Example title", Circle: "Example circle",
		VoiceActors: []string{"Example VA 1", "Example VA 2"}, Type: "Voice", SaleDate: "2026-01-01",
		SizeBytes: workstest.Size(123), ImportID: imp1, ChangedRevision: imp2,
		Links: []workstest.Link{{Order: 0, FileName: "RJ01000001.zip", URL: "https://mega.example/file/abc", Size: 120}}})
	workstest.AddWork(t, ts.db, workstest.Work{Code: "RJ01000002", Title: "Second", Type: "Game", ImportID: imp1})
	workstest.AddWork(t, ts.db, workstest.Work{Code: "d_example 1", Title: "Odd code", ImportID: imp1})
	workstest.AddWork(t, ts.db, workstest.Work{Code: "RJ01000009", Title: "Gone", Type: "Voice", Deleted: true, ImportID: imp1})
	workstest.AddImportError(t, ts.db, imp1, 12, "RJ01000001", "invalid_size", "Archive size could not be parsed.", "about 1GB")
	workstest.AddImportError(t, ts.db, imp1, 14, "", "missing_work_code", "Work code is empty.", `=cmd, "quoted"`)
	return imp1, imp2
}

func TestOverviewRoute(t *testing.T) {
	ts := newServer(t, func(o *httpapi.Options) { o.EnvIndexToken = false })
	empty := decode[map[string]any](t, ts.do(http.MethodGet, "/api/overview", nil))
	if empty["lastImport"] != nil {
		t.Fatalf("empty overview = %v", empty)
	}
	wi := empty["workIndex"].(map[string]any)
	if wi["tokenRequired"] != false || wi["tokenCount"] != 0.0 || wi["envToken"] != false {
		t.Fatalf("workIndex = %v", wi)
	}
	idx := empty["index"].(map[string]any)
	if idx["revision"] != 0.0 || idx["updatedAt"] != nil {
		t.Fatalf("empty index = %v", idx)
	}

	_, imp2 := seedWorks(t, ts)
	ts.do(http.MethodPost, "/api/tokens", map[string]string{"name": "Kikoto"})
	w := ts.do(http.MethodGet, "/api/overview", nil)
	expectStatus(t, w, http.StatusOK)
	var got struct {
		Works struct{ Active, Removed int }
		Links struct {
			Active      int
			ActiveBytes int64
		}
		Index struct {
			Revision   int64
			EntryCount int
			UpdatedAt  *string
		}
		LastImport *works.ImportSummary
		WorkIndex  struct {
			TokenRequired bool
			TokenCount    int
			EnvToken      bool
		}
	}
	if err := jsonUnmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Works.Active != 3 || got.Works.Removed != 1 || got.Links.Active != 1 || got.Links.ActiveBytes != 120 {
		t.Fatalf("counts = %+v", got)
	}
	if got.Index.Revision != imp2 || got.Index.EntryCount != 3 || got.Index.UpdatedAt == nil || *got.Index.UpdatedAt != "2026-01-02T00:01:00Z" {
		t.Fatalf("index = %+v", got.Index)
	}
	if got.LastImport == nil || got.LastImport.ID != imp2 || got.LastImport.Stats.TotalRows != 0 {
		t.Fatalf("lastImport = %+v", got.LastImport)
	}
	if !got.WorkIndex.TokenRequired || got.WorkIndex.TokenCount != 1 || got.WorkIndex.EnvToken {
		t.Fatalf("workIndex = %+v", got.WorkIndex)
	}

	env := newServer(t, func(o *httpapi.Options) { o.EnvIndexToken = true })
	wi = decode[map[string]any](t, env.do(http.MethodGet, "/api/overview", nil))["workIndex"].(map[string]any)
	if wi["tokenRequired"] != true || wi["envToken"] != true {
		t.Fatalf("env workIndex = %v", wi)
	}
}

func TestWorksRoutes(t *testing.T) {
	ts := newServer(t)
	seedWorks(t, ts)

	w := ts.do(http.MethodGet, "/api/works", nil)
	expectStatus(t, w, http.StatusOK)
	page := decode[works.Page[map[string]any]](t, w)
	if page.Total != 3 || page.Page != 1 || page.PageSize != 50 || len(page.Items) != 3 {
		t.Fatalf("page = %+v", page)
	}
	first := page.Items[0]
	wantKeys := []string{"circle", "code", "deleted", "downloadActive", "downloadedLinkCount", "linkBytes", "linkCount", "par2LinkCount", "saleDate", "sizeBytes", "title", "updatedAt", "voiceActors", "workType"}
	if keys := sortedKeys(first); !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("item keys = %v", keys)
	}
	if first["code"] != "RJ01000001" || !reflect.DeepEqual(first["voiceActors"], []any{"Example VA 1", "Example VA 2"}) {
		t.Fatalf("first = %v", first)
	}
	if page.Items[1]["saleDate"] != nil || page.Items[1]["circle"] != nil {
		t.Fatalf("absent values must be null: %v", page.Items[1])
	}

	list := func(q string) []string {
		t.Helper()
		w := ts.do(http.MethodGet, "/api/works?"+q, nil)
		expectStatus(t, w, http.StatusOK)
		var out []string
		for _, it := range decode[works.Page[map[string]any]](t, w).Items {
			out = append(out, it["code"].(string))
		}
		return out
	}
	checks := map[string][]string{
		"status=removed":                {"RJ01000009"},
		"status=all&sort=title":         {"RJ01000001", "RJ01000009", "d_example 1", "RJ01000002"},
		"sort=title&order=desc":         {"RJ01000002", "d_example 1", "RJ01000001"},
		"q=example":                     {"RJ01000001", "d_example 1"},
		"type=Voice":                    {"RJ01000001"},
		"circle=Example+circle":         {"RJ01000001"},
		"voiceActor=Example+VA+2":       {"RJ01000001"},
		"pageSize=1&page=2":             {"RJ01000002"},
		"sort=updated":                  {"RJ01000001", "RJ01000002", "d_example 1"},
		"sort=updated&order=asc":        {"RJ01000001", "RJ01000002", "d_example 1"},
		"sort=size&order=desc&q=RJ0100": {"RJ01000001", "RJ01000002"},
	}
	for q, want := range checks {
		if got := list(q); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", q, got, want)
		}
	}
	for _, q := range []string{"status=gone", "sort=rating", "order=up", "page=0", "page=x", "pageSize=0", "pageSize=201"} {
		expectError(t, ts.do(http.MethodGet, "/api/works?"+q, nil), http.StatusBadRequest, "invalid_request")
	}

	types := decode[map[string][]works.TypeCount](t, ts.do(http.MethodGet, "/api/works/types", nil))
	if !reflect.DeepEqual(types["items"], []works.TypeCount{{Value: "Game", Count: 1}, {Value: "Voice", Count: 1}}) {
		t.Fatalf("types = %v", types)
	}
	types = decode[map[string][]works.TypeCount](t, ts.do(http.MethodGet, "/api/works/types?status=all", nil))
	if types["items"][0] != (works.TypeCount{Value: "Voice", Count: 2}) {
		t.Fatalf("all types = %v", types)
	}
	expectError(t, ts.do(http.MethodGet, "/api/works/types?status=x", nil), http.StatusBadRequest, "invalid_request")

	w = ts.do(http.MethodGet, "/api/works/rj01000001", nil)
	expectStatus(t, w, http.StatusOK)
	d := decode[works.Detail](t, w)
	if d.Code != "RJ01000001" || len(d.Links) != 1 || d.Links[0].URL != "https://mega.example/file/abc" || d.ChangedRevision != 2 {
		t.Fatalf("detail = %+v", d)
	}
	raw := decode[map[string]any](t, w)
	if _, ok := raw["note"]; !ok || raw["note"] != nil || raw["mp3Size"].(map[string]any)["raw"] != nil {
		t.Fatalf("absent detail fields must be null: %v", raw)
	}
	w = ts.do(http.MethodGet, "/api/works/d_example%201", nil)
	expectStatus(t, w, http.StatusOK)
	if decode[works.Detail](t, w).Code != "d_example 1" {
		t.Fatal("URL-encoded code not decoded")
	}
	expectStatus(t, ts.do(http.MethodGet, "/api/works/RJ01000009", nil), http.StatusOK)
	expectError(t, ts.do(http.MethodGet, "/api/works/RJ09999999", nil), http.StatusNotFound, "not_found")
}

func TestImportRoutes(t *testing.T) {
	ts := newServer(t)
	imp1, imp2 := seedWorks(t, ts)

	page := decode[works.Page[works.ImportSummary]](t, ts.do(http.MethodGet, "/api/imports", nil))
	if page.Total != 2 || page.Items[0].ID != imp2 || page.Items[1].ID != imp1 {
		t.Fatalf("imports = %+v", page)
	}
	page = decode[works.Page[works.ImportSummary]](t, ts.do(http.MethodGet, "/api/imports?page=2&pageSize=1", nil))
	if len(page.Items) != 1 || page.Items[0].ID != imp1 {
		t.Fatalf("page 2 = %+v", page)
	}
	expectError(t, ts.do(http.MethodGet, "/api/imports?pageSize=500", nil), http.StatusBadRequest, "invalid_request")

	w := ts.do(http.MethodGet, fmt.Sprintf("/api/imports/%d", imp1), nil)
	expectStatus(t, w, http.StatusOK)
	sum := decode[map[string]any](t, w)
	wantKeys := []string{"allowLargeRemoval", "errorCode", "finishedAt", "fullSync", "id", "message", "sourceKind", "sourceName", "sourceSize", "startedAt", "stats", "status", "trigger"}
	if keys := sortedKeys(sum); !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("summary keys = %v", keys)
	}
	if sum["stats"].(map[string]any)["errors"] != 2.0 {
		t.Fatalf("stats = %v", sum["stats"])
	}
	expectError(t, ts.do(http.MethodGet, "/api/imports/99", nil), http.StatusNotFound, "not_found")
	expectError(t, ts.do(http.MethodGet, "/api/imports/abc", nil), http.StatusNotFound, "not_found")

	w = ts.do(http.MethodGet, fmt.Sprintf("/api/imports/%d/errors", imp1), nil)
	expectStatus(t, w, http.StatusOK)
	errs := decode[works.ImportErrorPage](t, w)
	if errs.Total != 2 || *errs.Items[0].RowNumber != 12 || len(errs.Types) != 2 || errs.Items[1].WorkCode != nil {
		t.Fatalf("errors = %+v", errs)
	}
	errs = decode[works.ImportErrorPage](t, ts.do(http.MethodGet, fmt.Sprintf("/api/imports/%d/errors?type=missing_work_code", imp1), nil))
	if errs.Total != 1 || errs.Items[0].ErrorType != "missing_work_code" {
		t.Fatalf("filtered = %+v", errs)
	}
	expectError(t, ts.do(http.MethodGet, "/api/imports/99/errors", nil), http.StatusNotFound, "not_found")

	w = ts.do(http.MethodGet, fmt.Sprintf("/api/imports/%d/errors.csv", imp1), nil)
	expectStatus(t, w, http.StatusOK)
	if w.Header().Get("Content-Type") != "text/csv; charset=utf-8" ||
		w.Header().Get("Content-Disposition") != fmt.Sprintf(`attachment; filename="import-%d-errors.csv"`, imp1) {
		t.Fatalf("csv headers = %v", w.Header())
	}
	want := "\xef\xbb\xbfrow_number,work_code,error_type,message,raw_value\n" +
		"12,RJ01000001,invalid_size,Archive size could not be parsed.,about 1GB\n" +
		"14,,missing_work_code,Work code is empty.,\"'=cmd, \"\"quoted\"\"\"\n"
	if w.Body.String() != want {
		t.Fatalf("csv = %q", w.Body.String())
	}
	expectError(t, ts.do(http.MethodGet, "/api/imports/99/errors.csv", nil), http.StatusNotFound, "not_found")
}

// Workbook text that a spreadsheet app would run as a formula is exported as text.
func TestImportErrorsCSVFormulas(t *testing.T) {
	ts := newServer(t)
	imp := workstest.AddImport(t, ts.db, workstest.Import{})
	values := []string{"=1+1", "+1", "-1", "@SUM(A1)", "\t=1", "\r=1", "1=1", "a-b"}
	for i, v := range values {
		workstest.AddImportError(t, ts.db, imp, int64(i+1), v, "invalid_size", "Archive size could not be parsed.", v)
	}
	w := ts.do(http.MethodGet, fmt.Sprintf("/api/imports/%d/errors.csv", imp), nil)
	expectStatus(t, w, http.StatusOK)
	rows, err := csv.NewReader(w.Body).ReadAll()
	if err != nil || len(rows) != len(values)+1 {
		t.Fatalf("csv = %q, %v", rows, err)
	}
	for i, v := range values {
		want := v
		if i < 6 {
			want = "'" + v
		}
		if row := rows[i+1]; row[1] != want || row[4] != want {
			t.Errorf("cells of %q = %q, %q; want %q", v, row[1], row[4], want)
		}
	}
}

func TestUploadStartsJobAndDeletesFile(t *testing.T) {
	ts := newServer(t)
	w := ts.upload(`C:\Users\someone\Example workbook 1.xlsx`, xlsxBytes, map[string]string{"fullSync": "false", "allowLargeRemoval": "true"})
	expectStatus(t, w, http.StatusAccepted)
	job := decode[map[string]jobs.Job](t, w)["job"]
	if job.Kind != "import" || job.SourceName != "Example workbook 1.xlsx" || (job.Status != jobs.StatusQueued && job.Status != jobs.StatusRunning) {
		t.Fatalf("job = %+v", job)
	}
	rawJob := decode[map[string]map[string]any](t, w)["job"]
	wantKeys := []string{"createdAt", "error", "finishedAt", "id", "importId", "kind", "progress", "sourceName", "startedAt", "status"}
	if keys := sortedKeys(rawJob); !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("job keys = %v", keys)
	}

	getJob := func() jobs.Job {
		w := ts.do(http.MethodGet, "/api/jobs/"+job.ID, nil)
		expectStatus(t, w, http.StatusOK)
		return decode[jobs.Job](t, w)
	}
	waitUntil(t, func() bool { return getJob().ImportID != nil })
	j := getJob()
	if j.Status != jobs.StatusRunning || *j.ImportID != 5 || j.Progress == nil || j.Progress.Phase != "applying" || *j.Progress.Total != 1000 {
		t.Fatalf("running job = %+v", j)
	}
	ts.imp.mu.Lock()
	opts := ts.imp.runs[0]
	ts.imp.mu.Unlock()
	if opts.FullSync || !opts.AllowLargeRemoval || opts.Trigger != "web" || opts.SourceName != "Example workbook 1.xlsx" {
		t.Fatalf("import options = %+v", opts)
	}
	if len(ts.uploadsLeft()) != 1 {
		t.Fatalf("upload not on disk while running: %v", ts.uploadsLeft())
	}

	active := decode[map[string][]jobs.Job](t, ts.do(http.MethodGet, "/api/jobs?active=true", nil))["items"]
	if len(active) != 1 || active[0].ID != job.ID {
		t.Fatalf("active jobs = %+v", active)
	}
	expectError(t, ts.upload("again.xlsx", xlsxBytes, nil), http.StatusConflict, "import_running")

	ts.imp.finish()
	waitUntil(t, func() bool { return getJob().Status == jobs.StatusCompleted })
	if left := ts.uploadsLeft(); len(left) != 0 {
		t.Fatalf("upload left after the job: %v", left)
	}
	if active := decode[map[string][]jobs.Job](t, ts.do(http.MethodGet, "/api/jobs?active=1", nil))["items"]; len(active) != 0 {
		t.Fatalf("active after finish = %+v", active)
	}
	if all := decode[map[string][]jobs.Job](t, ts.do(http.MethodGet, "/api/jobs", nil))["items"]; len(all) != 1 {
		t.Fatalf("all jobs = %+v", all)
	}
	expectError(t, ts.do(http.MethodGet, "/api/jobs?active=maybe", nil), http.StatusBadRequest, "invalid_request")
	expectError(t, ts.do(http.MethodGet, "/api/jobs/0000000000000000", nil), http.StatusNotFound, "not_found")
}

func TestUploadDefaultsAndLegacyFile(t *testing.T) {
	ts := newServer(t)
	w := ts.upload("old-dltree.sqlite3", []byte("SQLite format 3\x00 synthetic"), nil)
	expectStatus(t, w, http.StatusAccepted)
	waitUntil(t, func() bool { ts.imp.mu.Lock(); defer ts.imp.mu.Unlock(); return len(ts.imp.runs) == 1 })
	if opts := ts.imp.runs[0]; !opts.FullSync || opts.AllowLargeRemoval {
		t.Fatalf("defaults = %+v", opts)
	}
}

func TestUploadErrors(t *testing.T) {
	ts := newServer(t, func(o *httpapi.Options) { o.UploadMaxBytes = 1024 })

	expectError(t, ts.upload("notes.xlsx", []byte("just text, not a workbook"), nil), http.StatusUnsupportedMediaType, "unsupported_file")
	expectError(t, ts.upload("empty.xlsx", []byte{}, nil), http.StatusUnsupportedMediaType, "unsupported_file")
	expectError(t, ts.upload("big.xlsx", append(append([]byte{}, xlsxBytes...), bytes.Repeat([]byte("x"), 2048)...), nil),
		http.StatusRequestEntityTooLarge, "payload_too_large")
	expectError(t, ts.upload("", nil, map[string]string{"fullSync": "true"}), http.StatusBadRequest, "invalid_request")
	expectError(t, ts.upload("a.xlsx", xlsxBytes, map[string]string{"fullSync": "yes please"}), http.StatusBadRequest, "invalid_request")

	r := request(http.MethodPost, "/api/imports", strings.NewReader(`{"file":"x"}`))
	expectError(t, ts.serve(r), http.StatusBadRequest, "invalid_request")

	body, ctype := multipartUpload(t, "a.xlsx", xlsxBytes, nil)
	r = request(http.MethodPost, "/api/imports", body)
	r.Header.Set("Content-Type", ctype)
	r.ContentLength = 10 << 20
	expectError(t, ts.serve(r), http.StatusRequestEntityTooLarge, "payload_too_large")

	if left := ts.uploadsLeft(); len(left) != 0 {
		t.Fatalf("refused uploads left on disk: %v", left)
	}
	if len(ts.imp.runs) != 0 {
		t.Fatal("an import ran for a refused upload")
	}

	// An import row left running (a CLI import) refuses before reading the body.
	workstest.AddImport(t, ts.db, workstest.Import{Status: "running"})
	expectError(t, ts.upload("a.xlsx", xlsxBytes, nil), http.StatusConflict, "import_running")
	if left := ts.uploadsLeft(); len(left) != 0 {
		t.Fatalf("uploads left: %v", left)
	}
}

func TestSettingsRoutes(t *testing.T) {
	ts := newServer(t)
	w := ts.do(http.MethodGet, "/api/settings", nil)
	expectStatus(t, w, http.StatusOK)
	if w.Body.String() != `{"import":{"largeRemovalThresholdPercent":10},"download":{"concurrency":2,"folderTemplate":"{code}","minFreeMB":10240}}`+"\n" {
		t.Fatalf("default settings = %s", w.Body.String())
	}
	w = ts.do(http.MethodPut, "/api/settings", map[string]any{"import": map[string]any{"largeRemovalThresholdPercent": 25}})
	expectStatus(t, w, http.StatusOK)
	if w.Body.String() != `{"import":{"largeRemovalThresholdPercent":25},"download":{"concurrency":2,"folderTemplate":"{code}","minFreeMB":10240}}`+"\n" {
		t.Fatalf("saved settings = %s", w.Body.String())
	}
	if s, _ := jobs.LoadImportSettings(t.Context(), ts.db); s.LargeRemovalThresholdPercent != 25 {
		t.Fatalf("stored = %+v", s)
	}
	for _, body := range []any{
		map[string]any{"import": map[string]any{"largeRemovalThresholdPercent": 0}},
		map[string]any{"import": map[string]any{"largeRemovalThresholdPercent": 101}},
		map[string]any{"import": map[string]any{"largeRemovalThresholdPercent": "20"}},
		map[string]any{"import": map[string]any{"other": 1}},
		map[string]any{},
	} {
		expectError(t, ts.do(http.MethodPut, "/api/settings", body), http.StatusBadRequest, "invalid_request")
	}
}

func TestTokenRoutes(t *testing.T) {
	ts := newServer(t, func(o *httpapi.Options) { o.EnvIndexToken = true })
	got := decode[map[string]any](t, ts.do(http.MethodGet, "/api/tokens", nil))
	if !reflect.DeepEqual(got["items"], []any{}) || got["envToken"] != true {
		t.Fatalf("empty list = %v", got)
	}

	w := ts.do(http.MethodPost, "/api/tokens", map[string]string{"name": "  Kikoto  "})
	expectStatus(t, w, http.StatusCreated)
	var created struct {
		Token string
		Item  auth.APIToken
	}
	if err := jsonUnmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !hasPrefix(created.Token, "dlt_") || len(created.Token) != 47 || created.Item.Name != "Kikoto" ||
		created.Item.Hint != created.Token[len(created.Token)-4:] || created.Item.LastUsedAt != nil {
		t.Fatalf("created = %+v", created)
	}

	w = ts.do(http.MethodGet, "/api/tokens", nil)
	if strings.Contains(w.Body.String(), created.Token) {
		t.Fatal("list shows the token")
	}
	var list struct{ Items []auth.APIToken }
	jsonUnmarshal(w.Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0] != created.Item {
		t.Fatalf("list = %+v", list)
	}
	raw := decode[map[string]any](t, w)["items"].([]any)[0].(map[string]any)
	if keys := sortedKeys(raw); !reflect.DeepEqual(keys, []string{"createdAt", "hint", "id", "lastUsedAt", "name"}) {
		t.Fatalf("token keys = %v", keys)
	}

	for _, name := range []string{"", "   ", strings.Repeat("x", 65)} {
		expectError(t, ts.do(http.MethodPost, "/api/tokens", map[string]string{"name": name}), http.StatusBadRequest, "invalid_request")
	}
	expectStatus(t, ts.do(http.MethodPost, "/api/tokens", map[string]string{"name": strings.Repeat("名", 64)}), http.StatusCreated)

	expectStatus(t, ts.do(http.MethodDelete, fmt.Sprintf("/api/tokens/%d", created.Item.ID), nil), http.StatusNoContent)
	expectError(t, ts.do(http.MethodDelete, fmt.Sprintf("/api/tokens/%d", created.Item.ID), nil), http.StatusNotFound, "not_found")
	expectError(t, ts.do(http.MethodDelete, "/api/tokens/abc", nil), http.StatusNotFound, "not_found")
	if n, _ := auth.CountAPITokens(t.Context(), ts.db); n != 1 {
		t.Fatalf("tokens left = %d", n)
	}
}
