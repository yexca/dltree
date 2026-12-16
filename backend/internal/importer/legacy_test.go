package importer

import (
	"crypto/sha256"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeLegacyDB creates a DLTreeDownloader-SQLite database from the legacy
// schema and runs the given statements on it.
func writeLegacyDB(t *testing.T, statements ...string) string {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("testdata", "legacy_schema_v1.sql"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "dltree.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range append([]string{string(schema)}, statements...) {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("legacy setup: %v\n%s", err, s)
		}
	}
	return path
}

const legacyWorks = `
INSERT INTO works(id, work_code, title, tags_raw, sale_date, voice_actor_raw, note, work_type, circle_raw,
                  archive_size_raw, archive_size_bytes, mp3_size_raw, mp3_size_bytes, source_row_number,
                  first_imported_at, last_seen_at, updated_at, is_deleted)
VALUES
 (1, 'RJ01000001', 'Example title A', 'Example tag', '2024-01-02', 'Example voice A、Example voice B', NULL, 'Voice',
  'Example circle', '1.5 GB', 1, NULL, NULL, 2, 't', 't', 't', 0),
 (2, 'RJ01000002', 'Example title B', NULL, '2024/01/02', NULL, 'Example note', NULL,
  'Example circle', 'about 1GB', NULL, '2 MB', NULL, 3, 't', 't', 't', 0),
 (3, 'RJ01000003', 'Deleted work', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, 4, 't', 't', 't', 1),
 (5, '  ', 'No code', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, 6, 't', 't', 't', 0);
INSERT INTO download_links(id, work_id, link_group, file_name, mega_url, size_bytes, link_order, content_hash,
                           first_seen_at, last_seen_at, is_deleted)
VALUES
 (10, 1, 'C', 'Example part2.zip', 'https://mega.example/file/a2', 200, 1, 'h', 't', 't', 0),
 (11, 1, 'C', 'Example part1.zip', 'https://mega.example/file/a1', 100, 0, 'h', 't', 't', 0),
 (12, 1, 'C', 'Old part.zip', 'https://mega.example/file/old', 50, 0, 'h', 't', 't', 1),
 (13, 1, 'B', 'Example extra.zip', 'https://mega.example/file/b', 10, 0, 'h', 't', 't', 0),
 (14, 2, 'C', 'Example bad.zip', 'https://mega.example/file/bad', -5, 0, 'h', 't', 't', 0),
 (15, 3, 'C', 'Deleted.zip', 'https://mega.example/file/del', 5, 0, 'h', 't', 't', 0);
`

func TestLegacyImport(t *testing.T) {
	path := writeLegacyDB(t, legacyWorks)
	sumBefore := fileSum(t, path)
	db := openTestDB(t)
	opts := Options{SourceName: "dltree.sqlite3", Trigger: TriggerCLI, FullSync: true}
	res := mustImport(t, db, path, opts)

	if s := res.Stats; s.TotalRows != 3 || s.Inserted != 2 || s.Errors != 4 {
		t.Fatalf("stats = %+v", s)
	}
	var kind string
	db.Read.QueryRow(`SELECT source_kind FROM imports WHERE id = ?`, res.ImportID).Scan(&kind)
	if kind != "legacy_sqlite" {
		t.Fatalf("source_kind = %q", kind)
	}

	a := getWork(t, db, "RJ01000001")
	if a.Title.String != "Example title A" || a.SaleDate.String != "2024-01-02" || a.SourceRow.Int64 != 2 ||
		a.ArchiveBytes.Int64 != 1610612736 || a.LinkCount != 3 || a.LinkBytes != 310 {
		t.Fatalf("work A = %+v", a)
	}
	rows, err := db.Read.Query(`SELECT link_group, link_order, file_name, url FROM download_links
		WHERE work_id = ? AND is_deleted = 0 ORDER BY id`, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var g, name, url string
		var order int
		rows.Scan(&g, &order, &name, &url)
		got = append(got, g+itoa(order)+" "+name)
	}
	rows.Close()
	want := []string{"B0 Example extra.zip", "C0 Example part1.zip", "C1 Example part2.zip"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("links = %q", got)
	}

	b := getWork(t, db, "RJ01000002")
	if b.SaleDate.String != "2024/01/02" || b.ArchiveBytes.Valid || b.MP3Bytes.Int64 != 2<<20 || b.LinkCount != 0 {
		t.Fatalf("work B = %+v", b)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM works WHERE code = 'RJ01000003'`); n != 0 {
		t.Fatal("deleted legacy work imported")
	}

	errs := importErrors(t, db, res.ImportID)
	type e struct {
		row int64
		typ string
	}
	var summary []e
	for _, x := range errs {
		summary = append(summary, e{x.Row.Int64, x.Type})
	}
	wantErrs := []e{{2, "invalid_sale_date_format"}, {2, "invalid_size"}, {2, "invalid_mega_link_item"}, {5, "missing_work_code"}}
	if !reflect.DeepEqual(summary, wantErrs) {
		t.Fatalf("errors = %v", summary)
	}
	for _, x := range errs {
		if strings.Contains(x.RawValue.String, "mega.example") {
			t.Fatalf("legacy import error leaked URL: %q", x.RawValue.String)
		}
	}
	if fileSum(t, path) != sumBefore {
		t.Fatal("legacy database was modified")
	}

	// A second legacy import with the same data changes nothing.
	again := mustImport(t, db, path, opts)
	if again.Stats.Unchanged != 2 || again.Stats.IndexChanged != 0 || again.Stats.LinkSetsChanged != 0 {
		t.Fatalf("again = %+v", again.Stats)
	}
}

func TestLegacyWrongSchemaVersion(t *testing.T) {
	path := writeLegacyDB(t, `UPDATE schema_meta SET value = '2' WHERE key = 'schema_version'`)
	db := openTestDB(t)
	mustFail(t, db, path, fullSync(), "unreadable_file")
}

func TestLegacyNotADLTreeDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "other.db")
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(`CREATE TABLE notes(id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	other.Close()
	db := openTestDB(t)
	mustFail(t, db, path, fullSync(), "unreadable_file")
}

func TestLegacyRejectsViews(t *testing.T) {
	path := filepath.Join(t.TempDir(), "view.db")
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE schema_meta(key TEXT PRIMARY KEY, value TEXT)`,
		`INSERT INTO schema_meta VALUES ('schema_version', '1')`,
		`CREATE VIEW works AS SELECT 1 AS id, 'RJ01000001' AS work_code, 0 AS is_deleted`,
		`CREATE TABLE download_links(id INTEGER PRIMARY KEY)`,
	} {
		if _, err := other.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	other.Close()
	db := openTestDB(t)
	mustFail(t, db, path, fullSync(), "unreadable_file")
}

func TestLegacyEmptyIsEmptySource(t *testing.T) {
	db := openTestDB(t)
	mustFail(t, db, writeLegacyDB(t), fullSync(), "empty_source")
}

func fileSum(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}
