package workindex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/tokens"
)

// fixture is a handler over a fresh database. Rows are seeded directly.
type fixture struct {
	t  *testing.T
	db *store.DB
	h  *handler
}

func newFixture(t *testing.T, opts Options) *fixture {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "dltree.db"), 4)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	f := &fixture{t: t, db: db, h: newWorkIndex(db, opts)}
	t.Cleanup(func() {
		f.h.touches.Wait()
		db.Close()
	})
	return f
}

func (f *fixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Write.Exec(query, args...); err != nil {
		f.t.Fatalf("exec %q: %v", query, err)
	}
}

// addImport inserts a completed import with the given id.
func (f *fixture) addImport(id int64, finishedAt string) {
	f.t.Helper()
	f.exec(`INSERT INTO imports (id, source_kind, source_name, trigger, full_sync, status, started_at, finished_at, index_changed)
		VALUES (?, 'xlsx', 'example.xlsx', 'cli', 1, 'completed', ?, ?, 1)`, id, finishedAt, finishedAt)
}

type work struct {
	code    string
	title   any // string or nil
	circle  any
	size    any // int64 or nil
	changed int64
	deleted bool

	actors   []string // voice actor names in position order
	saleDate any      // stored text or nil
	workType any
	listed   int64 // first_import_id; 0 means import 1
}

// addWork inserts a work; its imports must exist (the listed one, import 1
// by default, and changed).
func (f *fixture) addWork(w work) {
	f.t.Helper()
	deleted := 0
	var deletedAt any
	if w.deleted {
		deleted, deletedAt = 1, "2026-01-01T00:00:00Z"
	}
	listed := w.listed
	if listed == 0 {
		listed = 1
	}
	res, err := f.db.Write.Exec(`INSERT INTO works (code, title, circle, size_bytes, sale_date, work_type, is_deleted, deleted_at,
			first_import_id, last_import_id, changed_revision, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		w.code, w.title, w.circle, w.size, w.saleDate, w.workType, deleted, deletedAt, listed, w.changed, w.changed)
	if err != nil {
		f.t.Fatalf("add work %s: %v", w.code, err)
	}
	id, _ := res.LastInsertId()
	for pos, name := range w.actors {
		// Names are shared between works, as in the importer.
		f.exec(`INSERT OR IGNORE INTO voice_actors (name) VALUES (?)`, name)
		f.exec(`INSERT INTO work_voice_actors (work_id, voice_actor_id, position)
			VALUES (?, (SELECT id FROM voice_actors WHERE name = ?), ?)`, id, name, pos)
	}
}

// addToken stores a UI token and returns its id.
func (f *fixture) addToken(token string) int64 {
	f.t.Helper()
	res, err := f.db.Write.Exec(`INSERT INTO api_tokens (name, token_hash, token_hint, created_at)
		VALUES ('Example token', ?, ?, '2026-01-01T00:00:00Z')`, tokens.Hash(token), tokens.Hint(token))
	if err != nil {
		f.t.Fatalf("add token: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (f *fixture) do(method, target, token string, body any) response {
	f.t.Helper()
	var reader *bytes.Reader
	switch b := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			f.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return response{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}

func (f *fixture) get(target string) response { return f.do(http.MethodGet, target, "", nil) }

func decode[T any](t *testing.T, r response) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(r.body, &v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	return v
}

// wantError checks the status and the shared error shape.
func wantError(t *testing.T, r response, status int, code string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d; body %s", r.status, status, r.body)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Fatalf("error body %s: %v", r.body, err)
	}
	if body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("error = %+v, want code %q", body.Error, code)
	}
}

func entriesURL(since *int64, cursor string, limit int) string {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", fmt.Sprint(limit))
	}
	if since != nil {
		q.Set("since", fmt.Sprint(*since))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	return "/work-index/v1/entries?" + q.Encode()
}

// listAll pages a listing to its end the way Kikoto's client does: every
// page at one revision, ending on a null or empty nextCursor.
func (f *fixture) listAll(since *int64, limit int) (int64, []entry, int) {
	f.t.Helper()
	var all []entry
	revision := int64(-1)
	cursor := ""
	for pages := 1; pages <= 5000; pages++ {
		r := f.get(entriesURL(since, cursor, limit))
		if r.status != http.StatusOK {
			f.t.Fatalf("page %d: status %d %s", pages, r.status, r.body)
		}
		page := decode[pageBody](f.t, r)
		if revision >= 0 && page.Revision != revision {
			f.t.Fatalf("page %d revision %d, listing at %d", pages, page.Revision, revision)
		}
		revision = page.Revision
		all = append(all, page.Entries...)
		if page.NextCursor == nil || *page.NextCursor == "" {
			return revision, all, pages
		}
		cursor = *page.NextCursor
	}
	f.t.Fatal("listing has more than 5000 pages")
	return 0, nil, 0
}

func ptr[T any](v T) *T { return &v }

// doHeader sends GET /health with a raw Authorization header.
func (f *fixture) doHeader(authorization string) response {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/work-index/v1/health", nil)
	req.Header.Set("Authorization", authorization)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return response{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}

func encodeCursorRaw(payload string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}

func decodeCursorJSON(t *testing.T, c string) string {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
