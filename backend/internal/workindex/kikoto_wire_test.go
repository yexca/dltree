package workindex

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The types below copy the shapes Kikoto's client decodes. They live here,
// not imported, so the test shows this handler's wire format fits that client
// as written.

type kikotoHealth struct {
	Revision   int64      `json:"revision"`
	EntryCount int64      `json:"entryCount"`
	UpdatedAt  *time.Time `json:"updatedAt"`
	ServerName string     `json:"serverName"`
	Fields     []string   `json:"fields"`
}

// kikotoEntry decodes the optional fields as Kikoto's client does: a missing
// or null voiceActors is no actors, and the pointers keep null apart from a
// value.
type kikotoEntry struct {
	Code            string   `json:"code"`
	Title           *string  `json:"title"`
	Circle          *string  `json:"circle"`
	SizeBytes       *int64   `json:"sizeBytes"`
	VoiceActors     []string `json:"voiceActors"`
	SaleDate        *string  `json:"saleDate"`
	WorkType        *string  `json:"workType"`
	ListedRevision  *int64   `json:"listedRevision"`
	ChangedRevision int64    `json:"changedRevision"`
	Deleted         bool     `json:"deleted"`
}

type kikotoPage struct {
	Revision   int64         `json:"revision"`
	Entries    []kikotoEntry `json:"entries"`
	NextCursor *string       `json:"nextCursor"`
}

type kikotoLookupResult struct {
	Revision int64         `json:"revision"`
	Found    []kikotoEntry `json:"found"`
	Missing  []string      `json:"missing"`
}

type kikotoAPIError struct {
	Status int
	Code   string
}

// kikotoClient sends requests the way Kikoto's client does: the contract
// prefix below the base URL, Accept: application/json, an optional bearer
// token, limit=1000, no redirects, and an 8 MiB body bound.
type kikotoClient struct {
	t     *testing.T
	base  string
	token string
	http  *http.Client
}

func (c *kikotoClient) do(method, apiPath string, query url.Values, payload any, target any) *kikotoAPIError {
	c.t.Helper()
	endpoint := c.base + "/work-index/v1" + apiPath
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var body io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		c.t.Fatalf("%s %s redirected", method, apiPath)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if len(raw) > 8<<20 {
		c.t.Fatalf("%s %s body above 8 MiB", method, apiPath)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &failure); err != nil {
			c.t.Fatalf("error body outside the contract: %s", raw)
		}
		return &kikotoAPIError{Status: resp.StatusCode, Code: failure.Error.Code}
	}
	if err := json.Unmarshal(raw, target); err != nil {
		c.t.Fatalf("decode %s: %v", raw, err)
	}
	return nil
}

func (c *kikotoClient) health() (kikotoHealth, *kikotoAPIError) {
	var body struct {
		API     string `json:"api"`
		Version int    `json:"version"`
		kikotoHealth
	}
	if apiErr := c.do(http.MethodGet, "/health", nil, nil, &body); apiErr != nil {
		return kikotoHealth{}, apiErr
	}
	if body.API != "work-index" || body.Version != 1 || body.Revision < 0 {
		c.t.Fatalf("health refused by Kikoto's checks: %+v", body)
	}
	return body.kikotoHealth, nil
}

func (c *kikotoClient) entries(since *int64, cursor string) (kikotoPage, *kikotoAPIError) {
	query := url.Values{"limit": {"1000"}}
	if since != nil {
		query.Set("since", strconv.FormatInt(*since, 10))
	}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	var page kikotoPage
	return page, c.do(http.MethodGet, "/entries", query, nil, &page)
}

// readListing pages the way Kikoto's client reads a listing: until a null or
// empty nextCursor, refusing a revision that moves between pages.
func (c *kikotoClient) readListing(since *int64, beforePage func(int)) (int64, []kikotoEntry, *kikotoAPIError) {
	revision := int64(-1)
	var all []kikotoEntry
	cursor := ""
	for page := range 5000 {
		if beforePage != nil {
			beforePage(page)
		}
		current, apiErr := c.entries(since, cursor)
		if apiErr != nil {
			return 0, nil, apiErr
		}
		if revision >= 0 && current.Revision != revision {
			c.t.Fatalf("revision moved from %d to %d without a 409", revision, current.Revision)
		}
		revision = current.Revision
		all = append(all, current.Entries...)
		if current.NextCursor == nil || *current.NextCursor == "" {
			return revision, all, nil
		}
		cursor = *current.NextCursor
	}
	c.t.Fatal("more than 5000 pages")
	return 0, nil, nil
}

func TestKikotoClientShapes(t *testing.T) {
	const token = "dlt_exampleUiToken0000000000000000000000000000"
	f := newFixture(t, Options{ServerName: "DLTree"})
	seedExample(f)
	f.addImport(4, "2026-01-04T00:00:00Z")
	for i := range 2500 {
		f.addWork(work{code: "RJ02" + strconv.Itoa(100000+i), title: "Example title", circle: "Example circle", size: int64(i), changed: 4})
	}
	f.addToken(token)
	// Optional fields on one active work, and the tombstone made below.
	f.addWork(work{code: "RJ03000001", title: "Example title", changed: 4, actors: []string{"Example voice B", "Example voice A"},
		saleDate: "2025-12-31", workType: "Voice", listed: 4})

	server := httptest.NewServer(f.h)
	t.Cleanup(server.Close)
	noRedirects := *server.Client()
	noRedirects.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := &kikotoClient{t: t, base: server.URL, token: token, http: &noRedirects}

	// A missing token is unauthorized, which Kikoto reads from error.code.
	anon := &kikotoClient{t: t, base: server.URL, http: &noRedirects}
	if _, apiErr := anon.health(); apiErr == nil || apiErr.Status != http.StatusUnauthorized || apiErr.Code != "unauthorized" {
		t.Fatalf("anonymous health = %+v", apiErr)
	}

	health, apiErr := c.health()
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	if health.Revision != 4 || health.EntryCount != 2505 || health.ServerName != "DLTree" ||
		health.UpdatedAt == nil || !health.UpdatedAt.Equal(time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("health = %+v", health)
	}
	// Kikoto reads which optional fields the server sends from fields.
	if strings.Join(health.Fields, ",") != "voiceActors,saleDate,workType,listedRevision" {
		t.Fatalf("health fields = %v", health.Fields)
	}

	// Snapshot: three pages of 1000.
	pages := 0
	revision, all, apiErr := c.readListing(nil, func(int) { pages++ })
	if apiErr != nil || revision != 4 || len(all) != 2505 || pages != 3 {
		t.Fatalf("snapshot: %v rev %d, %d entries, %d pages", apiErr, revision, len(all), pages)
	}
	// Every entry carries listedRevision; voiceActors decodes to a list.
	for _, e := range all {
		if e.ListedRevision == nil || e.VoiceActors == nil {
			t.Fatalf("entry without the optional fields: %+v", e)
		}
	}
	checkOptional := func(e kikotoEntry) {
		t.Helper()
		if strings.Join(e.VoiceActors, "|") != "Example voice B|Example voice A" || e.SaleDate == nil || *e.SaleDate != "2025-12-31" ||
			e.WorkType == nil || *e.WorkType != "Voice" || e.ListedRevision == nil || *e.ListedRevision != 4 {
			t.Fatalf("optional fields = %+v", e)
		}
	}
	for _, e := range all {
		if e.Code == "RJ03000001" {
			checkOptional(e)
		}
	}

	// Changes since Kikoto's stored revision, tombstones included.
	_, changes, apiErr := c.readListing(ptr(int64(1)), nil)
	if apiErr != nil || len(changes) != 2505 {
		t.Fatalf("changes: %v, %d entries", apiErr, len(changes))
	}

	// A revision that moves mid-listing is a 409 Kikoto restarts on.
	_, _, apiErr = c.readListing(nil, func(page int) {
		if page == 1 {
			f.addImport(5, "2026-01-05T00:00:00Z")
			f.exec(`UPDATE works SET is_deleted = 1, changed_revision = 5 WHERE code = 'RJ01000001'`)
		}
	})
	if apiErr == nil || apiErr.Status != http.StatusConflict || apiErr.Code != "revision_changed" {
		t.Fatalf("moved revision = %+v", apiErr)
	}
	revision, all, apiErr = c.readListing(nil, nil)
	if apiErr != nil || revision != 5 || len(all) != 2504 {
		t.Fatalf("restarted snapshot: %v rev %d, %d entries", apiErr, revision, len(all))
	}
	// A tombstone keeps the field types: voiceActors is a list, the rest null
	// or an integer.
	_, deltas, apiErr := c.readListing(ptr(int64(4)), nil)
	if apiErr != nil || len(deltas) != 1 || !deltas[0].Deleted || deltas[0].Code != "RJ01000001" {
		t.Fatalf("changes since 4: %v %+v", apiErr, deltas)
	}
	if e := deltas[0]; e.VoiceActors == nil || len(e.VoiceActors) != 0 || e.SaleDate != nil || e.WorkType != nil || e.ListedRevision == nil {
		t.Fatalf("tombstone optional fields = %+v", e)
	}

	// A since above the revision is 410, and Kikoto takes a snapshot.
	if _, apiErr := c.entries(ptr(int64(6)), ""); apiErr == nil || apiErr.Status != http.StatusGone || apiErr.Code != "since_expired" {
		t.Fatalf("since above revision = %+v", apiErr)
	}

	var result kikotoLookupResult
	if apiErr := c.do(http.MethodPost, "/lookup", nil, map[string][]string{"codes": {"RJ01000001", "rj01000003", "RJ02100000", "RJ03000001"}}, &result); apiErr != nil {
		t.Fatal(apiErr)
	}
	if result.Revision != 5 || len(result.Found) != 3 || result.Found[0].Code != "RJ01000003" ||
		result.Found[1].Code != "RJ02100000" || result.Found[2].Code != "RJ03000001" ||
		len(result.Missing) != 1 || result.Missing[0] != "RJ01000001" {
		t.Fatalf("lookup = %+v", result)
	}
	checkOptional(result.Found[2])
}
