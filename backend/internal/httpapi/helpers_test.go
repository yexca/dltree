package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/auth"
	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/downloads/downloadstest"
	"github.com/yexca/dltree/backend/internal/httpapi"
	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/importer"
	"github.com/yexca/dltree/backend/internal/jobs"
	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/works/workstest"
)

// fakeImporter sniffs like the real importer (by magic bytes) and runs an
// import that reports one progress step and then waits for release.
type fakeImporter struct {
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	runs    []importer.Options
}

func (f *fakeImporter) DetectKind(path string) (importer.SourceKind, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	switch {
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		return importer.KindXLSX, nil
	case bytes.HasPrefix(b, []byte("SQLite format 3\x00")):
		return importer.KindLegacySQLite, nil
	}
	return "", importer.ErrUnsupportedFile
}

func (f *fakeImporter) Run(ctx context.Context, path string, opts importer.Options, progress func(importer.Progress)) (importer.Result, error) {
	f.mu.Lock()
	f.runs = append(f.runs, opts)
	f.mu.Unlock()
	if _, err := os.Stat(path); err != nil {
		return importer.Result{}, err
	}
	progress(importer.Progress{ImportID: 5, Phase: importer.PhaseApplying, Done: 500, Total: 1000})
	select {
	case <-f.release:
		return importer.Result{ImportID: 5, Status: "completed"}, nil
	case <-ctx.Done():
		return importer.Result{ImportID: 5, Status: "failed", ErrorCode: "canceled", Message: "The import was canceled."}, nil
	}
}

func (f *fakeImporter) finish() { f.once.Do(func() { close(f.release) }) }

type testServer struct {
	t        *testing.T
	h        http.Handler
	db       *store.DB
	imp      *fakeImporter
	jobs     *jobs.Manager
	sessions *auth.Sessions
	uploads  string
	megaHits int
	queue    *downloads.Queue
	mega     *downloadstest.Fake
	dlDir    string
	free     atomic.Int64
}

type option func(*httpapi.Options)

func withPassword(pw string) option {
	return func(o *httpapi.Options) { o.Sessions = auth.NewSessions(o.DB, pw) }
}

func newServer(t *testing.T, opts ...option) *testServer {
	t.Helper()
	ts := &testServer{t: t, db: workstest.OpenDB(t), imp: &fakeImporter{release: make(chan struct{})}, uploads: t.TempDir()}
	ts.jobs = jobs.NewManager(ts.imp)
	ts.mega = downloadstest.New()
	ts.dlDir = filepath.Join(t.TempDir(), "downloads")
	ts.free.Store(1 << 40)
	ts.queue = downloads.New(downloads.Options{DB: ts.db, MEGA: ts.mega, Dir: ts.dlDir, SampleInterval: 2 * time.Millisecond,
		DiskSpace: func(string) (int64, int64, error) { return ts.free.Load(), 2 << 40, nil }})
	if err := ts.queue.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ts.imp.finish()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ts.jobs.Shutdown(ctx)
		ts.queue.Shutdown(ctx)
	})
	o := httpapi.Options{
		DB:        ts.db,
		Jobs:      ts.jobs,
		Downloads: ts.queue,
		WorkIndex: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpx.WriteJSON(w, http.StatusOK, map[string]string{"fake": "workindex", "path": r.URL.Path})
		}),
		Mega: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ts.megaHits++
			if r.URL.Path == "/api/mega/panic" {
				panic("boom")
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]string{"fake": "mega", "path": r.URL.Path})
		}),
		UploadsDir:     ts.uploads,
		UploadMaxBytes: 1 << 20,
		Version:        "0.1.0-test",
	}
	o.Sessions = auth.NewSessions(ts.db, "")
	for _, fn := range opts {
		fn(&o)
	}
	ts.sessions = o.Sessions
	ts.h = httpapi.New(o)
	return ts
}

// localHost is the Host header of a browser on the server's own computer.
const localHost = "127.0.0.1:7648"

// request builds a request to localHost; mutating requests carry the CSRF
// header.
func request(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Host = localHost
	if method != http.MethodGet && method != http.MethodHead {
		r.Header.Set("X-DLTree-Request", "1")
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return r
}

func jsonBody(v any) io.Reader {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b)
}

func (ts *testServer) serve(r *http.Request, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	ts.h.ServeHTTP(w, r)
	return w
}

func (ts *testServer) do(method, target string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != nil {
		rd = jsonBody(body)
	}
	return ts.serve(request(method, target, rd), cookies...)
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	return v
}

type errorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func expectError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body %s", w.Code, status, w.Body.String())
	}
	if got := decode[errorResponse](t, w).Error.Code; got != code {
		t.Fatalf("error code = %q, want %q", got, code)
	}
}

func expectStatus(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body %s", w.Code, status, w.Body.String())
	}
}

// multipartUpload builds an upload request body.
func multipartUpload(t *testing.T, fileName string, content []byte, fields map[string]string) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	if content != nil {
		fw, err := mw.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(content)
	}
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func (ts *testServer) upload(fileName string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	body, ctype := multipartUpload(ts.t, fileName, content, fields)
	r := request(http.MethodPost, "/api/imports", body)
	r.Header.Set("Content-Type", ctype)
	return ts.serve(r)
}

func (ts *testServer) uploadsLeft() []string {
	entries, _ := os.ReadDir(ts.uploads)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition never held")
}

func sessionCookie(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	return nil
}

var xlsxBytes = []byte("PK\x03\x04 synthetic workbook")

func hasPrefix(s, p string) bool { return strings.HasPrefix(s, p) }

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
