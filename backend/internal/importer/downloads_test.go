package importer

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/yexca/dltree/backend/internal/store"
)

// downloadedURLs maps each link row's URL (active rows, or all with deleted)
// to its downloaded_at ("" when NULL).
func downloadedURLs(t *testing.T, db *store.DB, code string, deleted bool) map[string]string {
	t.Helper()
	q := `SELECT l.url, COALESCE(l.downloaded_at, '') FROM download_links l JOIN works w ON w.id = l.work_id
		WHERE w.code = ?`
	if !deleted {
		q += ` AND l.is_deleted = 0`
	}
	rows, err := db.Read.Query(q, code)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var u, at string
		rows.Scan(&u, &at)
		if prev, ok := out[u]; !ok || prev == "" {
			out[u] = at
		}
	}
	return out
}

func downloadedCount(t *testing.T, db *store.DB, code string) int {
	t.Helper()
	return countRows(t, db, `SELECT downloaded_link_count FROM works WHERE code = ?`, code)
}

func linkSet(urls ...string) string {
	s := `{"Document":[`
	for i, u := range urls {
		if i > 0 {
			s += ","
		}
		s += `{"FileNames":"Example ` + u + `.zip","MEGALinks":"https://mega.example/file/` + u + `","Size":100}`
	}
	return s + "]}"
}

func TestDownloadedMarksCarryOver(t *testing.T) {
	db := openTestDB(t)
	row := work("RJ01000001")
	row.Links = linkSet("a", "b")
	other := work("RJ01000002")
	other.Links = linkSet("a")
	mustImport(t, db, writeWorkbook(t, []testRow{row, other}), fullSync())

	// A completed download of link a (as internal/downloads records it).
	const at = "2026-02-01T00:00:00Z"
	if _, err := db.Write.Exec(`UPDATE download_links SET downloaded_at = ?
		WHERE url = 'https://mega.example/file/a' AND work_id = (SELECT id FROM works WHERE code = 'RJ01000001')`, at); err != nil {
		t.Fatal(err)
	}
	db.Write.Exec(`UPDATE works SET downloaded_link_count = 1 WHERE code = 'RJ01000001'`)

	// A rewritten link set keeps a; c is new. The other work is not touched.
	row.Links = linkSet("c", "a", "b")
	res := mustImport(t, db, writeWorkbook(t, []testRow{row, other}), fullSync())
	if res.Stats.LinkSetsChanged != 1 {
		t.Fatalf("stats = %+v", res.Stats)
	}
	want := map[string]string{"https://mega.example/file/a": at, "https://mega.example/file/b": "", "https://mega.example/file/c": ""}
	if got := downloadedURLs(t, db, "RJ01000001", false); !reflect.DeepEqual(got, want) {
		t.Fatalf("active links = %v", got)
	}
	if n := downloadedCount(t, db, "RJ01000001"); n != 1 {
		t.Fatalf("downloaded_link_count = %d", n)
	}
	if got := downloadedURLs(t, db, "RJ01000002", true); got["https://mega.example/file/a"] != "" {
		t.Fatalf("other work = %v", got)
	}

	// Dropping a recounts; bringing it back takes the mark from its newest
	// (now deleted) row.
	row.Links = linkSet("b", "c")
	mustImport(t, db, writeWorkbook(t, []testRow{row, other}), fullSync())
	if n := downloadedCount(t, db, "RJ01000001"); n != 0 {
		t.Fatalf("after dropping a: downloaded_link_count = %d", n)
	}
	row.Links = linkSet("a", "b", "c")
	mustImport(t, db, writeWorkbook(t, []testRow{row, other}), fullSync())
	if got := downloadedURLs(t, db, "RJ01000001", false)["https://mega.example/file/a"]; got != at {
		t.Fatalf("a after coming back = %q", got)
	}
	if n := downloadedCount(t, db, "RJ01000001"); n != 1 {
		t.Fatalf("after bringing a back: downloaded_link_count = %d", n)
	}
}

// The sync engine counts a work's .par2 links, and a downloaded .par2 link is
// not a downloaded link.
func TestPar2LinkCounts(t *testing.T) {
	db := openTestDB(t)
	files := func(names ...string) string {
		s := `{"Document":[`
		for i, n := range names {
			if i > 0 {
				s += ","
			}
			s += fmt.Sprintf(`{"FileNames":%q,"MEGALinks":"https://mega.example/file/%d","Size":100}`, n, i)
		}
		return s + "]}"
	}
	counts := func() [2]int {
		t.Helper()
		return [2]int{countRows(t, db, `SELECT par2_link_count FROM works WHERE code = 'RJ01000001'`),
			downloadedCount(t, db, "RJ01000001")}
	}
	row := work("RJ01000001")
	row.Links = files("Example.part1.rar", "Example.vol00+01.PAR2")
	mustImport(t, db, writeWorkbook(t, []testRow{row}), fullSync())
	if c := counts(); c != [2]int{1, 0} {
		t.Fatalf("after insert: par2, downloaded = %v", c)
	}

	db.Write.Exec(`UPDATE download_links SET downloaded_at = '2026-02-01T00:00:00Z'`)
	row.Links = files("Example.part1.rar", "Example.vol00+01.PAR2", "Example.par2.zip", "Example.vol01+02.par2")
	mustImport(t, db, writeWorkbook(t, []testRow{row}), fullSync())
	if c := counts(); c != [2]int{2, 1} {
		t.Fatalf("after a link set change: par2, downloaded = %v", c)
	}
}

func TestLegacyDownloadsMarkLinks(t *testing.T) {
	path := writeLegacyDB(t, legacyWorks, `
INSERT INTO downloads(work_id, requested_at, output_dir, selected_bytes, status) VALUES
 (1, '2024-03-01T10:00:00', '/legacy/out', 1, 'completed'),
 (1, '2024-03-05 12:00:00.123', '/legacy/out', 1, 'completed'),
 (1, '2024-04-01T00:00:00', '/legacy/out', 1, 'failed'),
 (1, 'not a time', '/legacy/out', 1, 'completed'),
 (2, '2024-03-01T00:00:00+09:00', '/legacy/out', 1, 'failed');`)
	db := openTestDB(t)
	opts := Options{SourceName: "dltree.sqlite3", Trigger: TriggerCLI, FullSync: true}
	mustImport(t, db, path, opts)

	got := downloadedURLs(t, db, "RJ01000001", false)
	for u, at := range got {
		if at != "2024-03-05T12:00:00Z" {
			t.Fatalf("link %s downloaded_at = %q", u, at)
		}
	}
	if len(got) != 3 || downloadedCount(t, db, "RJ01000001") != 3 {
		t.Fatalf("work 1 links = %v, count %d", got, downloadedCount(t, db, "RJ01000001"))
	}
	if n := downloadedCount(t, db, "RJ01000002"); n != 0 {
		t.Fatalf("work 2 downloaded_link_count = %d", n)
	}

	// A link that already has a mark keeps it on the next legacy import, and
	// the work does not count as updated.
	db.Write.Exec(`UPDATE download_links SET downloaded_at = '2026-01-01T00:00:00Z' WHERE url = 'https://mega.example/file/b'`)
	res := mustImport(t, db, path, opts)
	if res.Stats.Updated != 0 {
		t.Fatalf("stats = %+v", res.Stats)
	}
	if got := downloadedURLs(t, db, "RJ01000001", false)["https://mega.example/file/b"]; got != "2026-01-01T00:00:00Z" {
		t.Fatalf("existing mark = %q", got)
	}
}

func TestParseLegacyTime(t *testing.T) {
	cases := map[string]string{
		"2024-03-01T10:00:00":       "2024-03-01T10:00:00Z",
		"2024-03-01 10:00:00.5":     "2024-03-01T10:00:00Z",
		"2024-03-01T10:00:00+09:00": "2024-03-01T01:00:00Z",
		"2024-03-01":                "2024-03-01T00:00:00Z",
	}
	for in, want := range cases {
		got, ok := parseLegacyTime(in)
		if !ok || store.Timestamp(got) != want {
			t.Errorf("parseLegacyTime(%q) = %v, %v; want %s", in, got, ok, want)
		}
	}
	if _, ok := parseLegacyTime("yesterday"); ok {
		t.Error("parsed a bad time")
	}
}
