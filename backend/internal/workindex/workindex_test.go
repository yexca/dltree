package workindex

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// seedExample mirrors the entries of Kikoto's fake index: mixed case, a code
// Kikoto skips, and a tombstone, at revision 3.
func seedExample(f *fixture) {
	f.addImport(1, "2026-01-01T00:00:00Z")
	f.addImport(2, "2026-01-02T00:00:00Z")
	f.addImport(3, "2026-01-03T00:00:00Z")
	f.addWork(work{code: "RJ01000001", title: "First", circle: "Example circle", size: int64(100), changed: 1})
	f.addWork(work{code: "rj01000002", title: "Second", circle: nil, size: nil, changed: 2})
	f.addWork(work{code: "RJ01000003", title: "Third", circle: "Example circle", size: int64(300), changed: 3})
	f.addWork(work{code: "d_000001", title: "Not a catalog code", changed: 3})
	f.addWork(work{code: "RJ01000009", title: "Gone", circle: "Example circle", size: int64(900), changed: 2, deleted: true})
}

func codes(entries []entry) string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Code
	}
	return strings.Join(out, ",")
}

func TestHealthReportsRevisionCountAndTime(t *testing.T) {
	f := newFixture(t, Options{ServerName: "DLTree"})
	r := f.get("/work-index/v1/health")
	if r.status != http.StatusOK || !strings.HasPrefix(r.header.Get("Content-Type"), "application/json") {
		t.Fatalf("empty health: %d %v %s", r.status, r.header, r.body)
	}
	if got := strings.TrimSpace(string(r.body)); got != `{"api":"work-index","version":1,"revision":0,"entryCount":0,"updatedAt":null,"serverName":"DLTree","fields":["voiceActors","saleDate","workType","listedRevision"]}` {
		t.Fatalf("empty health body = %s", got)
	}

	seedExample(f)
	h := decode[healthBody](t, f.get("/work-index/v1/health"))
	if h.Revision != 3 || h.EntryCount != 4 || h.UpdatedAt == nil || *h.UpdatedAt != "2026-01-03T00:00:00Z" {
		t.Fatalf("health = %+v", h)
	}

	g := newFixture(t, Options{})
	if got := decode[map[string]any](t, g.get("/work-index/v1/health")); got["serverName"] != nil {
		t.Fatalf("serverName without a configured name = %v", got["serverName"])
	}
}

func TestSnapshotPagesInByteOrderWithoutTombstones(t *testing.T) {
	f := newFixture(t, Options{})
	seedExample(f)

	// Two per page, as in Kikoto's fake server, so the listing spans pages.
	first := decode[pageBody](t, f.get(entriesURL(nil, "", 2)))
	if first.Revision != 3 || codes(first.Entries) != "RJ01000001,RJ01000003" || first.NextCursor == nil {
		t.Fatalf("first page = %+v", first)
	}
	revision, all, pages := f.listAll(nil, 2)
	if revision != 3 || pages != 2 || codes(all) != "RJ01000001,RJ01000003,d_000001,rj01000002" {
		t.Fatalf("snapshot rev %d pages %d codes %s", revision, pages, codes(all))
	}
	for _, e := range all {
		if e.Deleted {
			t.Fatalf("snapshot holds a tombstone: %+v", e)
		}
	}
	second := all[3]
	if second.Title == nil || *second.Title != "Second" || second.Circle != nil || second.SizeBytes != nil || second.ChangedRevision != 2 {
		t.Fatalf("entry with null fields = %+v", second)
	}
	if first.Entries[0].SizeBytes == nil || *first.Entries[0].SizeBytes != 100 || *first.Entries[0].Circle != "Example circle" {
		t.Fatalf("entry fields = %+v", first.Entries[0])
	}

	// The default limit is 1000: everything in one page.
	page := decode[pageBody](t, f.get("/work-index/v1/entries"))
	if len(page.Entries) != 4 || page.NextCursor != nil {
		t.Fatalf("default page = %+v", page)
	}
	// The last page says null explicitly.
	if !strings.Contains(string(f.get("/work-index/v1/entries").body), `"nextCursor":null`) {
		t.Fatal("last page does not send nextCursor: null")
	}
}

func TestChangesIncludeTombstonesWithNullFields(t *testing.T) {
	f := newFixture(t, Options{})
	seedExample(f)

	revision, all, _ := f.listAll(ptr(int64(1)), 2)
	if revision != 3 || codes(all) != "RJ01000003,RJ01000009,d_000001,rj01000002" {
		t.Fatalf("changes since 1: rev %d codes %s", revision, codes(all))
	}
	tomb := all[1]
	if !tomb.Deleted || tomb.Title != nil || tomb.Circle != nil || tomb.SizeBytes != nil || tomb.ChangedRevision != 2 {
		t.Fatalf("tombstone = %+v", tomb)
	}
	raw := string(f.get(entriesURL(ptr(int64(1)), "", 0)).body)
	if !strings.Contains(raw, `{"code":"RJ01000009","title":null,"circle":null,"sizeBytes":null,"voiceActors":[],"saleDate":null,"workType":null,"listedRevision":1,"changedRevision":2,"deleted":true}`) {
		t.Fatalf("tombstone on the wire: %s", raw)
	}

	_, all, _ = f.listAll(ptr(int64(0)), 1000)
	if len(all) != 5 {
		t.Fatalf("since 0 = %s", codes(all))
	}
	_, all, _ = f.listAll(ptr(int64(2)), 1000)
	if codes(all) != "RJ01000003,d_000001" {
		t.Fatalf("since 2 = %s", codes(all))
	}
}

func TestSinceAtAndAboveTheRevision(t *testing.T) {
	f := newFixture(t, Options{})
	// An empty list is at revision 0.
	page := decode[pageBody](t, f.get(entriesURL(ptr(int64(0)), "", 0)))
	if page.Revision != 0 || len(page.Entries) != 0 || page.NextCursor != nil {
		t.Fatalf("since 0 on an empty list = %+v", page)
	}
	if !strings.Contains(string(f.get("/work-index/v1/entries").body), `"entries":[]`) {
		t.Fatal("an empty page does not send entries: []")
	}

	seedExample(f)
	page = decode[pageBody](t, f.get(entriesURL(ptr(int64(3)), "", 0)))
	if page.Revision != 3 || len(page.Entries) != 0 || page.NextCursor != nil {
		t.Fatalf("since = revision: %+v", page)
	}
	wantError(t, f.get(entriesURL(ptr(int64(4)), "", 0)), http.StatusGone, "since_expired")
}

func TestRevisionChangeBetweenPagesIsConflict(t *testing.T) {
	f := newFixture(t, Options{})
	seedExample(f)

	for _, since := range []*int64{nil, ptr(int64(1))} {
		first := decode[pageBody](t, f.get(entriesURL(since, "", 2)))
		if first.NextCursor == nil {
			t.Fatal("first page has no cursor")
		}
		// The cursor still answers while nothing changed.
		if r := f.get(entriesURL(since, *first.NextCursor, 2)); r.status != http.StatusOK {
			t.Fatalf("unchanged list: %d %s", r.status, r.body)
		}
		// An import changes an entry between two pages.
		next := decode[healthBody](t, f.get("/work-index/v1/health")).Revision + 1
		f.addImport(next, "2026-02-01T00:00:00Z")
		f.exec(`UPDATE works SET title = 'Changed', changed_revision = ? WHERE code = 'RJ01000003'`, next)
		wantError(t, f.get(entriesURL(since, *first.NextCursor, 2)), http.StatusConflict, "revision_changed")
	}

	// Starting again lists at the new revision.
	revision, all, _ := f.listAll(nil, 2)
	if revision != 5 || len(all) != 4 {
		t.Fatalf("restarted listing: rev %d %s", revision, codes(all))
	}
}

func TestBadEntriesParameters(t *testing.T) {
	f := newFixture(t, Options{})
	seedExample(f)
	snapshotCursor := *decode[pageBody](t, f.get(entriesURL(nil, "", 1))).NextCursor
	changesCursor := *decode[pageBody](t, f.get(entriesURL(ptr(int64(1)), "", 1))).NextCursor

	for _, target := range []string{
		"/work-index/v1/entries?limit=0",
		"/work-index/v1/entries?limit=5001",
		"/work-index/v1/entries?limit=ten",
		"/work-index/v1/entries?limit=-1",
		"/work-index/v1/entries?since=-1",
		"/work-index/v1/entries?since=x",
		"/work-index/v1/entries?cursor=not-a-cursor",
		"/work-index/v1/entries?cursor=" + encodeCursorRaw(`{"r":3}`),
		"/work-index/v1/entries?cursor=" + encodeCursorRaw(`[1,2]`),
		// A cursor belongs to the listing it came from.
		entriesURL(ptr(int64(1)), snapshotCursor, 1),
		entriesURL(nil, changesCursor, 1),
		entriesURL(ptr(int64(2)), changesCursor, 1),
	} {
		wantError(t, f.get(target), http.StatusBadRequest, "invalid_request")
	}
	if r := f.get("/work-index/v1/entries?limit=5000"); r.status != http.StatusOK {
		t.Fatalf("limit=5000: %d", r.status)
	}
	if r := f.get("/work-index/v1/entries?limit=1"); r.status != http.StatusOK {
		t.Fatalf("limit=1: %d", r.status)
	}
}

func TestPageStopsEarlyOnSize(t *testing.T) {
	f := newFixture(t, Options{})
	f.addImport(1, "2026-01-01T00:00:00Z")
	big := strings.Repeat("x", 100<<10)
	const n = 60 // about 6 MiB in all
	for i := range n {
		f.addWork(work{code: fmt.Sprintf("RJ%08d", i), title: big, circle: "Example circle", size: int64(i), changed: 1})
	}

	r := f.get(entriesURL(nil, "", 1000))
	page := decode[pageBody](t, r)
	if len(r.body) > maxPageBytes {
		t.Fatalf("page body %d bytes, above %d", len(r.body), maxPageBytes)
	}
	if len(page.Entries) == 0 || len(page.Entries) >= n || page.NextCursor == nil {
		t.Fatalf("page held %d of %d entries, cursor %v", len(page.Entries), n, page.NextCursor)
	}
	_, all, pages := f.listAll(nil, 1000)
	if pages < 2 || len(all) != n {
		t.Fatalf("listing: %d pages, %d entries", pages, len(all))
	}
	for i, e := range all {
		if e.Code != fmt.Sprintf("RJ%08d", i) {
			t.Fatalf("entry %d = %s", i, e.Code)
		}
	}
}

func TestSnapshotOf10000EntriesPagesEveryCodeOnce(t *testing.T) {
	f := newFixture(t, Options{})
	f.addImport(1, "2026-01-01T00:00:00Z")
	f.addImport(2, "2026-01-02T00:00:00Z")
	tx, err := f.db.Write.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO works (code, title, circle, size_bytes, is_deleted,
			first_import_id, last_import_id, changed_revision, created_at, updated_at)
		VALUES (?, 'Example title', 'Example circle', 1000, ?, 1, ?, ?, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	const active = 10000
	for i := range active + 500 {
		// 500 tombstones interleaved; the snapshot must skip them.
		deleted, changed := 0, 1
		if i%21 == 20 {
			deleted, changed = 1, 2
		}
		if _, err := stmt.Exec(fmt.Sprintf("RJ%08d", 1000000+i), deleted, changed, changed); err != nil {
			t.Fatal(err)
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	revision, all, pages := f.listAll(nil, 1000)
	if revision != 2 || pages != 10 || len(all) != active {
		t.Fatalf("snapshot: rev %d, %d pages, %d entries", revision, pages, len(all))
	}
	seen := map[string]bool{}
	for i, e := range all {
		if seen[e.Code] || e.Deleted {
			t.Fatalf("entry %d %+v repeated or deleted", i, e)
		}
		if i > 0 && all[i-1].Code >= e.Code {
			t.Fatalf("out of order at %d: %s then %s", i, all[i-1].Code, e.Code)
		}
		seen[e.Code] = true
	}
	_, changes, _ := f.listAll(ptr(int64(1)), 1000)
	if len(changes) != 500 {
		t.Fatalf("changes since 1 = %d entries", len(changes))
	}
}

func TestLookup(t *testing.T) {
	f := newFixture(t, Options{})
	seedExample(f)
	// Two stored codes that differ only in case: the active one with the
	// highest changed_revision wins.
	f.addWork(work{code: "rj01000003", title: "Older spelling", changed: 1})
	f.addWork(work{code: "Rj01000003", title: "Removed spelling", changed: 3, deleted: true})

	r := f.do(http.MethodPost, "/work-index/v1/lookup", "", map[string]any{"codes": []string{
		"rj01000001", "RJ01000004", "RJ01000001", "rj01000003", "RJ01000009", "rJ01000004", "RJ01000002",
	}})
	if r.status != http.StatusOK {
		t.Fatalf("lookup: %d %s", r.status, r.body)
	}
	got := decode[lookupBody](t, r)
	if got.Revision != 3 || codes(got.Found) != "RJ01000001,RJ01000003,rj01000002" {
		t.Fatalf("found = %s (rev %d)", codes(got.Found), got.Revision)
	}
	if strings.Join(got.Missing, ",") != "RJ01000004,RJ01000009" {
		t.Fatalf("missing = %v", got.Missing)
	}
	if e := got.Found[1]; *e.Title != "Third" || e.ChangedRevision != 3 || e.Deleted || *e.SizeBytes != 300 {
		t.Fatalf("winning spelling = %+v", e)
	}

	// Exactly 200 codes, all missing, is fine; the empty body lists are [].
	many := make([]string, 200)
	for i := range many {
		many[i] = fmt.Sprintf("VJ%08d", i)
	}
	got = decode[lookupBody](t, f.do(http.MethodPost, "/work-index/v1/lookup", "", map[string]any{"codes": many}))
	if len(got.Missing) != 200 || got.Found == nil || len(got.Found) != 0 {
		t.Fatalf("200 codes: %d missing, found %v", len(got.Missing), got.Found)
	}
	if raw := string(f.do(http.MethodPost, "/work-index/v1/lookup", "", map[string]any{"codes": []string{"VJ00000001"}}).body); !strings.Contains(raw, `"found":[]`) {
		t.Fatalf("empty found on the wire: %s", raw)
	}
}

func TestLookupRejectsBadRequests(t *testing.T) {
	f := newFixture(t, Options{})
	seedExample(f)
	tooMany := make([]string, 201)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("RJ%08d", i)
	}
	for name, body := range map[string]any{
		"empty list":    `{"codes":[]}`,
		"missing codes": `{}`,
		"null codes":    `{"codes":null}`,
		"no body":       "",
		"too many":      map[string]any{"codes": tooMany},
		"not json":      `codes=RJ01000001`,
		"wrong type":    `{"codes":"RJ01000001"}`,
		"trailing":      `{"codes":["RJ01000001"]} {}`,
		"unknown field": `{"codes":["RJ01000001"],"extra":1}`,
		"too large":     `{"codes":["` + strings.Repeat("R", 70<<10) + `"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			wantError(t, f.do(http.MethodPost, "/work-index/v1/lookup", "", body), http.StatusBadRequest, "invalid_request")
		})
	}
}

func TestUnknownPathsAndMethodsAreNotFound(t *testing.T) {
	f := newFixture(t, Options{})
	for _, c := range []struct{ method, target string }{
		{http.MethodGet, "/work-index/v1/"},
		{http.MethodGet, "/work-index/v1/nope"},
		{http.MethodGet, "/work-index/v1/health/"},
		{http.MethodGet, "/work-index/v1/entries/x"},
		{http.MethodPost, "/work-index/v1/health"},
		{http.MethodPost, "/work-index/v1/entries"},
		{http.MethodGet, "/work-index/v1/lookup"},
		{http.MethodPut, "/work-index/v1/lookup"},
		{http.MethodDelete, "/work-index/v1/entries"},
	} {
		wantError(t, f.do(c.method, c.target, "", nil), http.StatusNotFound, "not_found")
	}
	if r := f.do(http.MethodHead, "/work-index/v1/health", "", nil); r.status != http.StatusOK {
		t.Fatalf("HEAD health = %d", r.status)
	}
}

func TestAuth(t *testing.T) {
	const uiToken = "dlt_exampleUiToken0000000000000000000000000000"
	const envToken = "example-environment-token"
	paths := []struct{ method, target string }{
		{http.MethodGet, "/work-index/v1/health"},
		{http.MethodGet, "/work-index/v1/entries"},
		{http.MethodPost, "/work-index/v1/lookup"},
		{http.MethodGet, "/work-index/v1/unknown"},
	}
	call := func(f *fixture, method, target, token string) response {
		var body any
		if method == http.MethodPost {
			body = map[string]any{"codes": []string{"RJ01000001"}}
		}
		return f.do(method, target, token, body)
	}
	wantUnauthorized := func(t *testing.T, r response) {
		t.Helper()
		wantError(t, r, http.StatusUnauthorized, "unauthorized")
		if got := r.header.Get("WWW-Authenticate"); got != `Bearer realm="work-index"` {
			t.Fatalf("WWW-Authenticate = %q", got)
		}
		if strings.Contains(string(r.body), "example") {
			t.Fatalf("401 body leaks the token: %s", r.body)
		}
	}

	t.Run("no token configured", func(t *testing.T) {
		f := newFixture(t, Options{})
		seedExample(f)
		for _, p := range paths[:3] {
			if r := call(f, p.method, p.target, ""); r.status != http.StatusOK {
				t.Fatalf("anonymous %s %s = %d", p.method, p.target, r.status)
			}
			if r := call(f, p.method, p.target, "anything"); r.status != http.StatusOK {
				t.Fatalf("token without configured tokens %s = %d", p.target, r.status)
			}
		}
	})

	t.Run("UI token", func(t *testing.T) {
		f := newFixture(t, Options{})
		seedExample(f)
		f.addToken(uiToken)
		for _, p := range paths {
			wantUnauthorized(t, call(f, p.method, p.target, ""))
			wantUnauthorized(t, call(f, p.method, p.target, "dlt_wrong"))
			wantUnauthorized(t, call(f, p.method, p.target, envToken))
		}
		for _, p := range paths[:3] {
			if r := call(f, p.method, p.target, uiToken); r.status != http.StatusOK {
				t.Fatalf("UI token %s = %d %s", p.target, r.status, r.body)
			}
		}
		wantError(t, call(f, http.MethodGet, "/work-index/v1/unknown", uiToken), http.StatusNotFound, "not_found")
		// Other spellings of the header.
		for _, header := range []string{"bearer " + uiToken, "Bearer  " + uiToken + " ", "BEARER " + uiToken} {
			if rec := f.doHeader(header); rec.status != http.StatusOK {
				t.Fatalf("Authorization %q = %d", header, rec.status)
			}
		}
		for _, header := range []string{"Basic " + uiToken, uiToken, "Bearer", "Bearer "} {
			wantUnauthorized(t, f.doHeader(header))
		}
	})

	t.Run("environment token", func(t *testing.T) {
		f := newFixture(t, Options{EnvToken: envToken})
		seedExample(f)
		for _, p := range paths[:3] {
			wantUnauthorized(t, call(f, p.method, p.target, ""))
			wantUnauthorized(t, call(f, p.method, p.target, uiToken))
			if r := call(f, p.method, p.target, envToken); r.status != http.StatusOK {
				t.Fatalf("env token %s = %d", p.target, r.status)
			}
		}
		// Both kinds work side by side.
		f.addToken(uiToken)
		for _, token := range []string{envToken, uiToken} {
			if r := call(f, http.MethodGet, "/work-index/v1/health", token); r.status != http.StatusOK {
				t.Fatalf("token %q with both configured = %d", token[:4], r.status)
			}
		}
	})
}

func TestTokenLastUsedIsWrittenOffTheRequestPathAtMostOnceAMinute(t *testing.T) {
	const uiToken = "dlt_exampleUiToken0000000000000000000000000000"
	f := newFixture(t, Options{})
	seedExample(f)
	id := f.addToken(uiToken)
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	f.h.now = func() time.Time { return clock }
	lastUsed := func() any {
		t.Helper()
		var v any
		if err := f.db.Read.QueryRow(`SELECT last_used_at FROM api_tokens WHERE id = ?`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	if r := f.do(http.MethodGet, "/work-index/v1/health", uiToken, nil); r.status != http.StatusOK {
		t.Fatal(r.status)
	}
	f.h.touches.Wait()
	if got := lastUsed(); got != "2026-03-01T12:00:00Z" {
		t.Fatalf("last_used_at = %v", got)
	}

	// Within a minute: no second write.
	f.exec(`UPDATE api_tokens SET last_used_at = NULL WHERE id = ?`, id)
	clock = clock.Add(59 * time.Second)
	f.do(http.MethodGet, "/work-index/v1/health", uiToken, nil)
	f.h.touches.Wait()
	if got := lastUsed(); got != nil {
		t.Fatalf("written again within a minute: %v", got)
	}
	clock = clock.Add(2 * time.Second)
	f.do(http.MethodGet, "/work-index/v1/health", uiToken, nil)
	f.h.touches.Wait()
	if got := lastUsed(); got != "2026-03-01T12:01:01Z" {
		t.Fatalf("last_used_at after a minute = %v", got)
	}

	// An import holds the writer: the request still answers at once, and the
	// write gives up after its timeout.
	clock = clock.Add(time.Hour)
	f.exec(`UPDATE api_tokens SET last_used_at = NULL WHERE id = ?`, id)
	held, err := f.db.Write.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r := f.do(http.MethodGet, "/work-index/v1/entries", uiToken, nil)
	if r.status != http.StatusOK || time.Since(start) > time.Second {
		t.Fatalf("request with the writer held: %d after %v", r.status, time.Since(start))
	}
	f.h.touches.Wait()
	if waited := time.Since(start); waited < touchTimeout || waited > touchTimeout+3*time.Second {
		t.Fatalf("touch gave up after %v", waited)
	}
	if err := held.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := lastUsed(); got != nil {
		t.Fatalf("last_used_at written while the writer was held: %v", got)
	}

	// The environment token has no row to touch.
	g := newFixture(t, Options{EnvToken: "example-environment-token"})
	if r := g.do(http.MethodGet, "/work-index/v1/health", "example-environment-token", nil); r.status != http.StatusOK {
		t.Fatal(r.status)
	}
	g.h.touches.Wait()
}

func TestDatabaseFailureIsUnavailable(t *testing.T) {
	f := newFixture(t, Options{})
	seedExample(f)
	f.db.Read.Close()
	r := f.get("/work-index/v1/health")
	wantError(t, r, http.StatusServiceUnavailable, "unavailable")
	if strings.Contains(string(r.body), "sql") || strings.Contains(string(r.body), "dltree.db") {
		t.Fatalf("error body leaks internals: %s", r.body)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := encodeCursor(42, -1, "RJ01000001")
	if strings.ContainsAny(c, "+/=") {
		t.Fatalf("cursor is not unpadded base64url: %s", c)
	}
	raw := decodeCursorJSON(t, c)
	if raw != `{"r":42,"s":-1,"a":"RJ01000001"}` {
		t.Fatalf("cursor payload = %s", raw)
	}
	r, s, a, ok := decodeCursor(c)
	if !ok || r != 42 || s != -1 || a != "RJ01000001" {
		t.Fatalf("decoded = %d %d %q %v", r, s, a, ok)
	}
	for _, bad := range []string{"", "!!", encodeCursorRaw(`{"r":-1,"s":-1,"a":""}`), encodeCursorRaw(`{"r":1,"s":-2,"a":""}`), encodeCursorRaw(`{"r":1,"s":1}`)} {
		if _, _, _, ok := decodeCursor(bad); ok {
			t.Fatalf("cursor %q decoded", bad)
		}
	}
}

// seedOptionalFields adds works that exercise each optional field at
// revision 4: import 3 listed the first, import 4 the others.
func seedOptionalFields(f *fixture) {
	f.addImport(1, "2026-01-01T00:00:00Z")
	f.addImport(2, "2026-01-02T00:00:00Z")
	f.addImport(3, "2026-01-03T00:00:00Z")
	f.addImport(4, "2026-01-04T00:00:00Z")
	// Names out of alphabetical order, and shared with the next work.
	f.addWork(work{code: "RJ01000001", title: "First", circle: "Example circle", size: int64(100), changed: 4,
		actors: []string{"Example voice B", "Example voice A", "Example voice C"}, saleDate: "2024-01-02", workType: "Voice", listed: 3})
	f.addWork(work{code: "RJ01000002", title: "Second", changed: 4, actors: []string{"Example voice A"}, listed: 4})
	// Stored sale_date text that is not a date is never sent.
	f.addWork(work{code: "RJ01000003", title: "Third", changed: 4, saleDate: "2024/01/02", workType: "Other", listed: 4})
	f.addWork(work{code: "RJ01000004", title: "Fourth", changed: 4, saleDate: "2024-02-30", listed: 4})
	f.addWork(work{code: "RJ01000005", title: "Fifth", changed: 4, saleDate: "2024-1-02", listed: 4})
	f.addWork(work{code: "RJ01000006", title: "Sixth", changed: 4, saleDate: "2024-01-02 10:00:00", listed: 4})
	// A tombstone keeps nothing but the types and its listing revision.
	f.addWork(work{code: "RJ01000009", title: "Gone", changed: 4, deleted: true,
		actors: []string{"Example voice A"}, saleDate: "2024-01-02", workType: "Voice", listed: 2})
}

func TestEntriesCarryTheOptionalFields(t *testing.T) {
	f := newFixture(t, Options{})
	seedOptionalFields(f)

	_, all, _ := f.listAll(nil, 1000)
	if codes(all) != "RJ01000001,RJ01000002,RJ01000003,RJ01000004,RJ01000005,RJ01000006" {
		t.Fatalf("snapshot = %s", codes(all))
	}
	byCode := map[string]entry{}
	for _, e := range all {
		byCode[e.Code] = e
	}

	first := byCode["RJ01000001"]
	if strings.Join(first.VoiceActors, "|") != "Example voice B|Example voice A|Example voice C" {
		t.Fatalf("voice actors are not in position order: %v", first.VoiceActors)
	}
	if first.SaleDate == nil || *first.SaleDate != "2024-01-02" || first.WorkType == nil || *first.WorkType != "Voice" || first.ListedRevision != 3 {
		t.Fatalf("first = %+v", first)
	}
	if got := byCode["RJ01000002"]; strings.Join(got.VoiceActors, "|") != "Example voice A" || got.SaleDate != nil || got.WorkType != nil || got.ListedRevision != 4 {
		t.Fatalf("shared actor, nothing else = %+v", got)
	}
	if got := byCode["RJ01000003"]; len(got.VoiceActors) != 0 || got.SaleDate != nil || got.WorkType == nil || *got.WorkType != "Other" {
		t.Fatalf("unparsed sale date = %+v", got)
	}
	for _, code := range []string{"RJ01000004", "RJ01000005", "RJ01000006"} {
		if byCode[code].SaleDate != nil {
			t.Fatalf("%s sale date sent as %q", code, *byCode[code].SaleDate)
		}
	}

	// On the wire: [] and null, never absent.
	raw := string(f.get(entriesURL(nil, "", 0)).body)
	for _, want := range []string{
		`{"code":"RJ01000001","title":"First","circle":"Example circle","sizeBytes":100,"voiceActors":["Example voice B","Example voice A","Example voice C"],"saleDate":"2024-01-02","workType":"Voice","listedRevision":3,"changedRevision":4,"deleted":false}`,
		`{"code":"RJ01000003","title":"Third","circle":null,"sizeBytes":null,"voiceActors":[],"saleDate":null,"workType":"Other","listedRevision":4,"changedRevision":4,"deleted":false}`,
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("entries body lacks %s\nbody: %s", want, raw)
		}
	}

	// A tombstone: [] and null for the fields, the listing revision kept.
	_, changes, _ := f.listAll(ptr(int64(3)), 1000)
	var tomb entry
	for _, e := range changes {
		if e.Deleted {
			tomb = e
		}
	}
	if tomb.Code != "RJ01000009" || tomb.VoiceActors == nil || len(tomb.VoiceActors) != 0 || tomb.SaleDate != nil || tomb.WorkType != nil || tomb.ListedRevision != 2 {
		t.Fatalf("tombstone = %+v", tomb)
	}
}

func TestLookupCarriesTheOptionalFields(t *testing.T) {
	f := newFixture(t, Options{})
	seedOptionalFields(f)

	r := f.do(http.MethodPost, "/work-index/v1/lookup", "", map[string]any{"codes": []string{"rj01000001", "RJ01000003", "RJ01000009"}})
	if r.status != http.StatusOK {
		t.Fatalf("lookup: %d %s", r.status, r.body)
	}
	for _, want := range []string{
		`{"code":"RJ01000001","title":"First","circle":"Example circle","sizeBytes":100,"voiceActors":["Example voice B","Example voice A","Example voice C"],"saleDate":"2024-01-02","workType":"Voice","listedRevision":3,"changedRevision":4,"deleted":false}`,
		`{"code":"RJ01000003","title":"Third","circle":null,"sizeBytes":null,"voiceActors":[],"saleDate":null,"workType":"Other","listedRevision":4,"changedRevision":4,"deleted":false}`,
	} {
		if !strings.Contains(string(r.body), want) {
			t.Fatalf("lookup body lacks %s\nbody: %s", want, r.body)
		}
	}
	if got := decode[lookupBody](t, r); strings.Join(got.Missing, ",") != "RJ01000009" {
		t.Fatalf("missing = %v", got.Missing)
	}
}

func TestHealthListsTheOptionalFields(t *testing.T) {
	f := newFixture(t, Options{})
	got := decode[healthBody](t, f.get("/work-index/v1/health"))
	if strings.Join(got.Fields, ",") != "voiceActors,saleDate,workType,listedRevision" || got.Version != 1 {
		t.Fatalf("health = %+v", got)
	}
}

func TestPageSizeCountsTheOptionalFields(t *testing.T) {
	f := newFixture(t, Options{})
	f.addImport(1, "2026-01-01T00:00:00Z")
	// Short titles; the bulk is a long voice actor list, which the page
	// estimate must count.
	var actors []string
	for i := range 40 {
		actors = append(actors, fmt.Sprintf("Example voice %03d %s", i, strings.Repeat("x", 2500)))
	}
	const n = 60 // about 6 MiB in all
	for i := range n {
		f.addWork(work{code: fmt.Sprintf("RJ%08d", i), title: "Example title", changed: 1, actors: actors})
	}

	r := f.get(entriesURL(nil, "", 1000))
	page := decode[pageBody](t, r)
	if len(r.body) > maxPageBytes {
		t.Fatalf("page body %d bytes, above %d", len(r.body), maxPageBytes)
	}
	if len(page.Entries) == 0 || len(page.Entries) >= n || page.NextCursor == nil {
		t.Fatalf("page held %d of %d entries, cursor %v", len(page.Entries), n, page.NextCursor)
	}
	if len(page.Entries[0].VoiceActors) != 40 {
		t.Fatalf("voice actors = %d", len(page.Entries[0].VoiceActors))
	}
	_, all, pages := f.listAll(nil, 1000)
	if pages < 2 || len(all) != n {
		t.Fatalf("listing: %d pages, %d entries", pages, len(all))
	}
}
