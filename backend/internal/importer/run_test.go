package importer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestDetectKind(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if k, err := DetectKind(writeWorkbook(t, nil)); err != nil || k != KindXLSX {
		t.Errorf("workbook: %v %v", k, err)
	}
	if k, err := DetectKind(write("legacy.db", []byte("SQLite format 3\x00rest"))); err != nil || k != KindLegacySQLite {
		t.Errorf("sqlite: %v %v", k, err)
	}
	for _, data := range [][]byte{nil, []byte("PK"), []byte("hello, world"), []byte("SQLite format 2\x00")} {
		if _, err := DetectKind(write("other", data)); !errors.Is(err, ErrUnsupportedFile) {
			t.Errorf("%q: err = %v", data, err)
		}
	}
}

func TestUnsupportedFileRecordsNothing(t *testing.T) {
	db := openTestDB(t)
	p := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(p, []byte("not a workbook"), 0o600)
	if _, err := Run(context.Background(), db, p, fullSync(), nil); !errors.Is(err, ErrUnsupportedFile) {
		t.Fatalf("err = %v", err)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM imports`); n != 0 {
		t.Fatalf("%d imports rows", n)
	}
}

func TestImportStoresNormalizedWork(t *testing.T) {
	db := openTestDB(t)
	row := testRow{
		Code:        "  RJ01000001 ",
		Tags:        " Example tag A Example tag B ",
		Links:       `{"Document":[{"FileNames":"Example part1.zip","MEGALinks":"https://mega.example/file/a","Size":1000},{"FileNames":"Example part2.zip","MEGALinks":"https://mega.example/file/b","Size":"2000"}]}`,
		SaleDate:    "2024-01-02 10:00:00",
		VoiceActors: "Example voice A、Example voice B  Example voice A",
		Title:       " Example title ",
		Note:        "NULL",
		WorkType:    "Voice",
		Circle:      "Example circle, Second circle",
		ArchiveSize: "1.5 GB",
		MP3Size:     "800 MB",
	}
	path := writeWorkbook(t, []testRow{row})
	res := mustImport(t, db, path, fullSync())

	w := getWork(t, db, "RJ01000001")
	if w.Title.String != "Example title" || w.Circle.String != "Example circle, Second circle" ||
		w.Tags.String != "Example tag A Example tag B" || w.Note.Valid || w.SaleDate.String != "2024-01-02" {
		t.Fatalf("work = %+v", w)
	}
	if w.ArchiveBytes.Int64 != 1610612736 || w.MP3Bytes.Int64 != 800<<20 || w.SizeBytes.Int64 != 1610612736 {
		t.Fatalf("sizes = %+v", w)
	}
	if w.LinkCount != 2 || w.LinkBytes != 3000 || w.SourceRow.Int64 != 2 {
		t.Fatalf("links = %+v", w)
	}
	if w.FirstImport != res.ImportID || w.LastImport != res.ImportID || w.ChangedRevision != res.ImportID {
		t.Fatalf("import ids = %+v", w)
	}

	rows, err := db.Read.Query(`SELECT va.name, wva.position FROM work_voice_actors wva
		JOIN voice_actors va ON va.id = wva.voice_actor_id WHERE wva.work_id = ? ORDER BY wva.position`, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var name string
		var pos int
		rows.Scan(&name, &pos)
		names = append(names, name)
	}
	rows.Close()
	if want := []string{"Example voice A", "Example voice B"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("voice actors = %q", names)
	}

	var imp struct {
		kind, name, sha string
		size            int64
		trigger         string
	}
	db.Read.QueryRow(`SELECT source_kind, source_name, source_sha256, source_size, trigger FROM imports WHERE id = ?`,
		res.ImportID).Scan(&imp.kind, &imp.name, &imp.sha, &imp.size, &imp.trigger)
	st, _ := os.Stat(path)
	if imp.kind != "xlsx" || imp.name != "Example workbook.xlsx" || len(imp.sha) != 64 || imp.size != st.Size() || imp.trigger != "web" {
		t.Fatalf("imports row = %+v", imp)
	}
}

func TestSizeFallsBackToMP3ThenLinks(t *testing.T) {
	db := openTestDB(t)
	a := work("RJ01000001")
	a.ArchiveSize, a.MP3Size = "0 B", "2 KB"
	b := work("RJ01000002")
	b.ArchiveSize, b.MP3Size = "", "bad size"
	c := work("RJ01000003")
	c.Links = ""
	mustImport(t, db, writeWorkbook(t, []testRow{a, b, c}), fullSync())
	if w := getWork(t, db, "RJ01000001"); w.SizeBytes.Int64 != 2048 {
		t.Errorf("mp3 fallback = %+v", w.SizeBytes)
	}
	if w := getWork(t, db, "RJ01000002"); w.SizeBytes.Int64 != 3000 || w.MP3Bytes.Valid {
		t.Errorf("link fallback = %+v", w)
	}
	if w := getWork(t, db, "RJ01000003"); w.SizeBytes.Valid || w.LinkCount != 0 {
		t.Errorf("no size = %+v", w)
	}
}

func TestDateCellsAreReadAsDates(t *testing.T) {
	db := openTestDB(t)
	f := excelize.NewFile()
	sheet := f.GetSheetName(0)
	header := make([]any, len(requiredHeaders))
	for i, h := range requiredHeaders {
		header[i] = h
	}
	f.SetSheetRow(sheet, "A1", &header)
	dateCol := 0
	for i, h := range requiredHeaders {
		if h == colSaleDate {
			dateCol = i + 1
		}
	}
	codeCell := func(row int) string { c, _ := excelize.CoordinatesToCellName(1, row); return c }
	dateCell := func(row int) string { c, _ := excelize.CoordinatesToCellName(dateCol, row); return c }
	f.SetCellValue(sheet, codeCell(2), "RJ01000001")
	f.SetCellValue(sheet, dateCell(2), time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC))
	f.SetCellValue(sheet, codeCell(3), "RJ01000002")
	f.SetCellValue(sheet, dateCell(3), time.Date(2023, 12, 31, 18, 30, 0, 0, time.UTC))
	style, _ := f.NewStyle(&excelize.Style{NumFmt: 22}) // m/d/yy h:mm
	f.SetCellStyle(sheet, dateCell(3), dateCell(3), style)
	f.SetCellValue(sheet, codeCell(4), "RJ01000003")
	f.SetCellValue(sheet, dateCell(4), 45293)
	path := filepath.Join(t.TempDir(), "dates.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	res := mustImport(t, db, path, fullSync())
	for code, want := range map[string]string{"RJ01000001": "2024-01-02", "RJ01000002": "2023-12-31", "RJ01000003": "2024-01-02"} {
		if got := getWork(t, db, code).SaleDate.String; got != want {
			t.Errorf("%s sale date = %q, want %q", code, got, want)
		}
	}
	if res.Stats.Errors != 0 {
		t.Errorf("errors = %d", res.Stats.Errors)
	}
}

func TestRowErrors(t *testing.T) {
	db := openTestDB(t)
	missing := work("")
	missing.Code = "  "
	badDate := work("RJ01000002")
	badDate.SaleDate = "2024年1月2日"
	badSize := work("RJ01000003")
	badSize.ArchiveSize, badSize.MP3Size = "about 1GB", "1 PB"
	badJSON := work("RJ01000004")
	badJSON.Links = "{not json"
	badGroup := work("RJ01000005")
	badGroup.Links = `{"C":{"FileNames":"x"},"D":[{"FileNames":"Example.zip","MEGALinks":"https://mega.example/file/d","Size":5}]}`
	badItem := work("RJ01000006")
	badItem.Links = `{"Document":[{"FileNames":"Example.zip","Size":5},{"FileNames":"Example.zip","MEGALinks":"https://mega.example/file/e","Size":5}]}`
	long := work("RJ01000007")
	long.ArchiveSize = strings.Repeat("x", 3000)
	rows := []testRow{work("RJ01000001"), missing, badDate, badSize, badJSON, badGroup, badItem, long, {}, work("RJ01000001")}
	res := mustImport(t, db, writeWorkbook(t, rows), fullSync())

	got := importErrors(t, db, res.ImportID)
	type e struct {
		row  int64
		code string
		typ  string
	}
	var summary []e
	for _, g := range got {
		summary = append(summary, e{g.Row.Int64, g.Code.String, g.Type})
	}
	want := []e{
		{3, "", "missing_work_code"},
		{4, "RJ01000002", "invalid_sale_date_format"},
		{5, "RJ01000003", "invalid_size"},
		{5, "RJ01000003", "invalid_size"},
		{6, "RJ01000004", "invalid_mega_json"},
		{7, "RJ01000005", "invalid_mega_group"},
		{8, "RJ01000006", "invalid_mega_link_item"},
		{9, "RJ01000007", "invalid_size"},
		{11, "RJ01000001", "duplicate_work_code"},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("errors =\n%v\nwant\n%v", summary, want)
	}
	if got[0].Code.Valid {
		t.Error("missing code error has a work code")
	}
	if n := len([]rune(got[7].RawValue.String)); n != 2000 {
		t.Errorf("raw value kept %d characters", n)
	}
	if got[1].RawValue.String != "2024年1月2日" {
		t.Errorf("date raw value = %q", got[1].RawValue.String)
	}
	// The empty row 10 is not counted; the missing code and duplicate rows are.
	if res.Stats.TotalRows != 9 || res.Stats.Inserted != 7 || res.Stats.Errors != 9 {
		t.Fatalf("stats = %+v", res.Stats)
	}
	if w := getWork(t, db, "RJ01000002"); w.SaleDate.String != "2024年1月2日" {
		t.Errorf("invalid sale date stored as %q", w.SaleDate.String)
	}
	if w := getWork(t, db, "RJ01000005"); w.LinkCount != 1 || w.LinkBytes != 5 {
		t.Errorf("valid group kept = %+v", w)
	}
	if w := getWork(t, db, "RJ01000006"); w.LinkCount != 1 {
		t.Errorf("valid item kept = %+v", w)
	}
	var order int
	db.Read.QueryRow(`SELECT link_order FROM download_links WHERE work_id = ?`, getWork(t, db, "RJ01000006").ID).Scan(&order)
	if order != 1 {
		t.Errorf("link_order = %d; skipped items must still count", order)
	}
	if w := getWork(t, db, "RJ01000001"); w.SourceRow.Int64 != 2 {
		t.Errorf("duplicate row overwrote the first: %+v", w)
	}
}

func TestInvalidJSONKeepsStoredLinks(t *testing.T) {
	db := openTestDB(t)
	mustImport(t, db, writeWorkbook(t, []testRow{work("RJ01000001")}), fullSync())
	before := getWork(t, db, "RJ01000001")
	bad := work("RJ01000001")
	bad.Links = "[]"
	res := mustImport(t, db, writeWorkbook(t, []testRow{bad}), fullSync())
	after := getWork(t, db, "RJ01000001")
	if after.LinkCount != before.LinkCount || after.LinkBytes != before.LinkBytes ||
		countRows(t, db, `SELECT COUNT(*) FROM download_links WHERE is_deleted = 0`) != 2 {
		t.Fatalf("links changed: %+v", after)
	}
	if res.Stats.Unchanged != 1 || res.Stats.LinkSetsChanged != 0 || res.Stats.Errors != 1 {
		t.Fatalf("stats = %+v", res.Stats)
	}
}

func TestEmptyCellClearsLinks(t *testing.T) {
	db := openTestDB(t)
	mustImport(t, db, writeWorkbook(t, []testRow{work("RJ01000001")}), fullSync())
	none := work("RJ01000001")
	none.Links = nil
	res := mustImport(t, db, writeWorkbook(t, []testRow{none}), fullSync())
	if w := getWork(t, db, "RJ01000001"); w.LinkCount != 0 || w.LinkBytes != 0 || w.SizeBytes.Valid {
		t.Fatalf("work = %+v", w)
	}
	if res.Stats.LinkSetsChanged != 1 || res.Stats.Updated != 1 {
		t.Fatalf("stats = %+v", res.Stats)
	}
}

func TestMissingColumns(t *testing.T) {
	db := openTestDB(t)
	headers := []string{"Extra", colCode, colTitle, colLinks, colSaleDate, colVoiceActors, colNote, colWorkType, colArchiveSize}
	res := mustFail(t, db, writeWorkbook(t, []testRow{work("RJ01000001")}, headers...), fullSync(), "missing_columns")
	if res.Message != "missing required columns: DLsite_Club, DLsite_TAG, File_MP3Size" {
		t.Fatalf("message = %q", res.Message)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM works`); n != 0 {
		t.Fatalf("%d works", n)
	}
}

func TestHeadersInAnyOrderWithExtras(t *testing.T) {
	db := openTestDB(t)
	headers := append([]string{" Extra "}, requiredHeaders...)
	for i, j := 0, len(headers)-1; i < j; i, j = i+1, j-1 {
		headers[i], headers[j] = headers[j], headers[i]
	}
	headers[0] = " " + headers[0] + " "
	path := writeWorkbook(t, nil, headers...)
	// Rewrite with trimmed lookups: cells() matches exact names, so write rows by hand.
	f, _ := excelize.OpenFile(path)
	sheet := f.GetSheetName(0)
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		switch strings.TrimSpace(h) {
		case colCode:
			f.SetCellValue(sheet, cell, "RJ01000001")
		case colTitle:
			f.SetCellValue(sheet, cell, "Example title")
		case "Extra":
			f.SetCellValue(sheet, cell, "ignored")
		}
	}
	f.Save()
	f.Close()
	mustImport(t, db, path, fullSync())
	if w := getWork(t, db, "RJ01000001"); w.Title.String != "Example title" {
		t.Fatalf("work = %+v", w)
	}
}

func TestUnreadableWorkbook(t *testing.T) {
	db := openTestDB(t)
	p := filepath.Join(t.TempDir(), "broken.xlsx")
	os.WriteFile(p, []byte("PK\x03\x04 this is not a zip archive"), 0o600)
	res := mustFail(t, db, p, fullSync(), "unreadable_file")
	if strings.Contains(res.Message, p) || strings.Contains(res.Message, t.TempDir()) {
		t.Fatalf("message leaks a path: %q", res.Message)
	}
}

func TestEmptySource(t *testing.T) {
	db := openTestDB(t)
	mustImport(t, db, writeWorkbook(t, []testRow{work("RJ01000001")}), fullSync())
	empty := writeWorkbook(t, []testRow{{}, {Title: "  "}})
	res := mustFail(t, db, empty, fullSync(), "empty_source")
	if res.Message == "" {
		t.Error("no message")
	}
	if w := getWork(t, db, "RJ01000001"); w.Deleted {
		t.Fatal("empty source removed works")
	}
	opts := fullSync()
	opts.FullSync = false
	res = mustImport(t, db, empty, opts)
	if res.Stats != (Stats{}) {
		t.Fatalf("stats = %+v", res.Stats)
	}
}

func TestBuckets(t *testing.T) {
	db := openTestDB(t)
	a, b, c, d := work("RJ01000001"), work("RJ01000002"), work("RJ01000003"), work("RJ01000004")
	first := mustImport(t, db, writeWorkbook(t, []testRow{a, b, c, d}), fullSync())
	if s := first.Stats; s.Inserted != 4 || s.LinkSetsChanged != 4 || s.IndexChanged != 4 || s.TotalRows != 4 {
		t.Fatalf("first = %+v", s)
	}

	// b's note changes, c moves rows (not a change), d is dropped, e is new.
	b.Note = "Example note"
	e := work("RJ01000005")
	allow := fullSync()
	allow.AllowLargeRemoval = true
	second := mustImport(t, db, writeWorkbook(t, []testRow{e, c, a, b}), allow)
	want := Stats{TotalRows: 4, Inserted: 1, Updated: 1, Unchanged: 2, Removed: 1, LinkSetsChanged: 1, IndexChanged: 2}
	if second.Stats != want {
		t.Fatalf("second = %+v\nwant %+v", second.Stats, want)
	}
	if w := getWork(t, db, "RJ01000003"); w.SourceRow.Int64 != 3 || w.LastImport != second.ImportID || w.ChangedRevision != first.ImportID {
		t.Fatalf("moved row = %+v", w)
	}
	if w := getWork(t, db, "RJ01000004"); !w.Deleted || w.ChangedRevision != second.ImportID || w.LastImport != first.ImportID {
		t.Fatalf("removed = %+v", w)
	}

	// d comes back.
	third := mustImport(t, db, writeWorkbook(t, []testRow{a, b, c, d, e}), fullSync())
	want = Stats{TotalRows: 5, Unchanged: 4, Restored: 1, IndexChanged: 1}
	if third.Stats != want {
		t.Fatalf("third = %+v\nwant %+v", third.Stats, want)
	}
	if w := getWork(t, db, "RJ01000004"); w.Deleted || w.ChangedRevision != third.ImportID || w.FirstImport != first.ImportID {
		t.Fatalf("restored = %+v", w)
	}
	var deletedAt *string
	db.Read.QueryRow(`SELECT deleted_at FROM works WHERE code = 'RJ01000004'`).Scan(&deletedAt)
	if deletedAt != nil {
		t.Fatal("deleted_at kept after restore")
	}

	var stored [4]int
	db.Read.QueryRow(`SELECT inserted_works, updated_works, unchanged_works, restored_works FROM imports WHERE id = ?`,
		third.ImportID).Scan(&stored[0], &stored[1], &stored[2], &stored[3])
	if stored != [4]int{0, 0, 4, 1} {
		t.Fatalf("stored counts = %v", stored)
	}
}

func TestLinkSetChangeKeepsHistory(t *testing.T) {
	db := openTestDB(t)
	first := mustImport(t, db, writeWorkbook(t, []testRow{work("RJ01000001")}), fullSync())
	w1 := getWork(t, db, "RJ01000001")
	if w1.LinkCount != 2 || w1.LinkBytes != 3000 || w1.SizeBytes.Int64 != 3000 {
		t.Fatalf("first = %+v", w1)
	}

	changed := work("RJ01000001")
	changed.Links = linksJSON("RJ01000001", 3)
	second := mustImport(t, db, writeWorkbook(t, []testRow{changed}), fullSync())
	if s := second.Stats; s.Updated != 1 || s.LinkSetsChanged != 1 || s.IndexChanged != 1 {
		t.Fatalf("stats = %+v", s)
	}
	w2 := getWork(t, db, "RJ01000001")
	if w2.LinkCount != 3 || w2.LinkBytes != 6000 || w2.SizeBytes.Int64 != 6000 || w2.ChangedRevision != second.ImportID {
		t.Fatalf("second = %+v", w2)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM download_links WHERE is_deleted = 1 AND deleted_import_id = ? AND deleted_at IS NOT NULL AND first_import_id = ?`,
		second.ImportID, first.ImportID); n != 2 {
		t.Fatalf("%d history rows", n)
	}
	if n := countRows(t, db, `SELECT COUNT(DISTINCT set_hash) FROM download_links WHERE is_deleted = 0`); n != 1 {
		t.Fatalf("%d active set hashes", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM download_links WHERE is_deleted = 0 AND first_import_id = ?`, second.ImportID); n != 3 {
		t.Fatalf("%d new rows", n)
	}

	// The same set again is not a change.
	third := mustImport(t, db, writeWorkbook(t, []testRow{changed}), fullSync())
	if third.Stats.Unchanged != 1 || third.Stats.LinkSetsChanged != 0 {
		t.Fatalf("third = %+v", third.Stats)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM download_links`); n != 5 {
		t.Fatalf("%d link rows", n)
	}
}

func TestLargeRemovalGuard(t *testing.T) {
	db := openTestDB(t)
	var rows []testRow
	for i := range 20 {
		rows = append(rows, work(codeN(i)))
	}
	mustImport(t, db, writeWorkbook(t, rows), fullSync())
	before := revision(t, db)

	// 2 of 20 is 10%: allowed at the default threshold.
	mustImport(t, db, writeWorkbook(t, rows[:18]), fullSync())
	if n := countRows(t, db, `SELECT COUNT(*) FROM works WHERE is_deleted = 0`); n != 18 {
		t.Fatalf("%d active", n)
	}

	// 3 of 18 is above 10%.
	smaller := writeWorkbook(t, rows[:15])
	res := mustFail(t, db, smaller, fullSync(), "large_removal")
	if res.Message != "would remove 3 of 18 works (16%)" {
		t.Fatalf("message = %q", res.Message)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM works WHERE is_deleted = 0 AND last_import_id = ?`, res.ImportID); n != 0 {
		t.Fatal("guard did not roll back row updates")
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM import_errors WHERE import_id = ?`, res.ImportID); n != 0 {
		t.Fatal("guard kept row errors")
	}
	if revision(t, db) <= before {
		t.Fatal("expected the earlier removal to move the revision")
	}
	afterGuard := revision(t, db)

	// The stored setting raises the threshold.
	db.Write.Exec(`INSERT INTO settings(key, value, updated_at) VALUES (?, '20', '2026-01-01T00:00:00Z')`, thresholdSettingKey)
	opts := fullSync()
	opts.LargeRemovalThresholdPercent = 5 // the option wins over the setting
	mustFail(t, db, smaller, opts, "large_removal")
	if revision(t, db) != afterGuard {
		t.Fatal("failed import moved the revision")
	}
	ok := mustImport(t, db, smaller, fullSync())
	if ok.Stats.Removed != 3 {
		t.Fatalf("stats = %+v", ok.Stats)
	}

	// AllowLargeRemoval passes the guard.
	opts = fullSync()
	opts.AllowLargeRemoval = true
	res = mustImport(t, db, writeWorkbook(t, rows[:1]), opts)
	if res.Stats.Removed != 14 {
		t.Fatalf("stats = %+v", res.Stats)
	}
	var allow bool
	db.Read.QueryRow(`SELECT allow_large_removal FROM imports WHERE id = ?`, res.ImportID).Scan(&allow)
	if !allow {
		t.Fatal("allow_large_removal not stored")
	}
}

func TestNoFullSyncKeepsUnlistedWorks(t *testing.T) {
	db := openTestDB(t)
	mustImport(t, db, writeWorkbook(t, []testRow{work("RJ01000001"), work("RJ01000002")}), fullSync())
	opts := fullSync()
	opts.FullSync = false
	res := mustImport(t, db, writeWorkbook(t, []testRow{work("RJ01000001")}), opts)
	if res.Stats.Removed != 0 || getWork(t, db, "RJ01000002").Deleted {
		t.Fatalf("stats = %+v", res.Stats)
	}
}

func codeN(i int) string { return "RJ0100" + strings.Repeat("0", 4-len(itoa(i))) + itoa(i) }

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

func TestChangedRevisionRules(t *testing.T) {
	db := openTestDB(t)
	base := work("RJ01000001")
	first := mustImport(t, db, writeWorkbook(t, []testRow{base}), fullSync())

	steps := []struct {
		name   string
		edit   func(*testRow)
		moves  bool
		bucket string
	}{
		{"tags", func(r *testRow) { r.Tags = "Other tag" }, false, "updated"},
		{"note", func(r *testRow) { r.Note = "Example note" }, false, "updated"},
		{"same size", func(r *testRow) { r.ArchiveSize = "3000 B" }, false, "updated"},
		{"nothing", func(*testRow) {}, false, "unchanged"},
		{"voice actors", func(r *testRow) { r.VoiceActors = "Example voice C" }, true, "updated"},
		{"same voice actors, written differently", func(r *testRow) { r.VoiceActors = "Example voice C /" }, false, "updated"},
		{"sale date", func(r *testRow) { r.SaleDate = "2024-02-03" }, true, "updated"},
		{"work type", func(r *testRow) { r.WorkType = "Other" }, true, "updated"},
		{"nothing after the three", func(*testRow) {}, false, "unchanged"},
		{"title", func(r *testRow) { r.Title = "Other title" }, true, "updated"},
		{"circle", func(r *testRow) { r.Circle = "Other circle" }, true, "updated"},
		{"size", func(r *testRow) { r.ArchiveSize = "2 GB" }, true, "updated"},
		{"links changing size", func(r *testRow) { r.ArchiveSize = ""; r.Links = linksJSON("RJ01000001", 1) }, true, "updated"},
	}
	row := base
	last := first.ImportID
	for _, s := range steps {
		s.edit(&row)
		res := mustImport(t, db, writeWorkbook(t, []testRow{row}), fullSync())
		w := getWork(t, db, "RJ01000001")
		if s.moves {
			if w.ChangedRevision != res.ImportID || res.Stats.IndexChanged != 1 {
				t.Errorf("%s: changed_revision %d, index changed %d; want %d", s.name, w.ChangedRevision, res.Stats.IndexChanged, res.ImportID)
			}
			last = res.ImportID
		} else if w.ChangedRevision != last || res.Stats.IndexChanged != 0 {
			t.Errorf("%s: changed_revision moved to %d (index changed %d)", s.name, w.ChangedRevision, res.Stats.IndexChanged)
		}
		gotBucket := "unchanged"
		if res.Stats.Updated == 1 {
			gotBucket = "updated"
		}
		if gotBucket != s.bucket {
			t.Errorf("%s: bucket %s, want %s (%+v)", s.name, gotBucket, s.bucket, res.Stats)
		}
		if revision(t, db) != last {
			t.Errorf("%s: revision %d, want %d", s.name, revision(t, db), last)
		}
	}
}

func TestRevisionUnchangedWithoutIndexChange(t *testing.T) {
	db := openTestDB(t)
	path := writeWorkbook(t, []testRow{work("RJ01000001"), work("RJ01000002")})
	first := mustImport(t, db, path, fullSync())
	updatedAt := getWork(t, db, "RJ01000001").UpdatedAt
	for range 2 {
		res := mustImport(t, db, path, fullSync())
		if res.Stats.IndexChanged != 0 || res.Stats.Unchanged != 2 {
			t.Fatalf("stats = %+v", res.Stats)
		}
	}
	if r := revision(t, db); r != first.ImportID {
		t.Fatalf("revision = %d, want %d", r, first.ImportID)
	}
	if got := getWork(t, db, "RJ01000001").UpdatedAt; got != updatedAt {
		t.Fatalf("updated_at moved: %s -> %s", updatedAt, got)
	}
}

func TestVoiceActorsRewrittenOnlyOnChange(t *testing.T) {
	db := openTestDB(t)
	row := work("RJ01000001")
	mustImport(t, db, writeWorkbook(t, []testRow{row}), fullSync())
	row.VoiceActors = "Example voice C，Example voice A"
	mustImport(t, db, writeWorkbook(t, []testRow{row}), fullSync())
	rows, _ := db.Read.Query(`SELECT va.name FROM work_voice_actors wva JOIN voice_actors va ON va.id = wva.voice_actor_id
		ORDER BY wva.position`)
	var names []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	rows.Close()
	if want := []string{"Example voice C", "Example voice A"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %q", names)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM voice_actors`); n != 3 {
		t.Fatalf("%d voice actors", n)
	}
}

// progressOf runs an import of path that must complete and returns the Done
// and Total of its reports in each phase.
func progressOf(t *testing.T, path string) map[Phase][][2]int {
	t.Helper()
	got := map[Phase][][2]int{}
	var ids []int64
	res, err := Run(context.Background(), openTestDB(t), path, fullSync(), func(p Progress) {
		got[p.Phase] = append(got[p.Phase], [2]int{p.Done, p.Total})
		ids = append(ids, p.ImportID)
	})
	if err != nil || res.Status != "completed" {
		t.Fatalf("run: %v %+v", err, res)
	}
	for _, id := range ids {
		if id != res.ImportID {
			t.Fatalf("report for import %d, want %d", id, res.ImportID)
		}
	}
	return got
}

func TestProgress(t *testing.T) {
	path := writeLargeWorkbook(t, 1200) // excelize writes no usable <dimension>
	want := map[Phase][][2]int{
		// The first report comes before the file is open.
		PhaseReading:   {{0, 0}, {500, 0}, {1000, 0}, {1200, 1200}},
		PhaseApplying:  {{0, 1200}, {500, 1200}, {1000, 1200}, {1200, 1200}},
		PhaseRemoving:  {{0, 0}},
		PhaseFinishing: {{0, 0}},
	}
	if got := progressOf(t, path); !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown total: %v, want %v", got, want)
	}
	setDimension(t, path, "A1:K1201")
	want[PhaseReading] = [][2]int{{0, 0}, {500, 1200}, {1000, 1200}, {1200, 1200}}
	if got := progressOf(t, path); !reflect.DeepEqual(got, want) {
		t.Fatalf("known total: %v, want %v", got, want)
	}
}

func TestCancel(t *testing.T) {
	path := writeLargeWorkbook(t, 1200)
	for _, phase := range []Phase{PhaseReading, PhaseApplying} {
		t.Run(string(phase), func(t *testing.T) {
			db := openTestDB(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var last Progress
			res, err := Run(ctx, db, path, fullSync(), func(p Progress) {
				last = p
				if p.Phase == phase && p.Done == 500 {
					cancel()
				}
			})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if res.Status != "failed" || res.ErrorCode != "canceled" {
				t.Fatalf("result = %+v", res)
			}
			if last.Phase != phase || last.Done != 500 {
				t.Fatalf("went on to %+v", last)
			}
			assertImportRow(t, db, res.ImportID, "failed", "canceled")
			if n := countRows(t, db, `SELECT COUNT(*) FROM works`); n != 0 {
				t.Fatalf("canceled import kept %d works", n)
			}
			// The lock is released: the next import runs.
			mustImport(t, db, path, fullSync())
		})
	}
}

// Reading a large workbook takes seconds, and other writers must not wait for
// it.
func TestReadingLeavesTheWriterFree(t *testing.T) {
	db := openTestDB(t)
	writes := 0
	res, err := Run(context.Background(), db, writeLargeWorkbook(t, 1200), fullSync(), func(p Progress) {
		if p.Phase != PhaseReading || p.Done == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := db.Write.ExecContext(ctx, `INSERT INTO settings(key, value, updated_at) VALUES (?, '', '')`, itoa(p.Done)); err != nil {
			t.Errorf("write after %d rows: %v", p.Done, err)
		}
		writes++
	})
	if err != nil || res.Status != "completed" {
		t.Fatalf("run: %v %+v", err, res)
	}
	if writes != 3 {
		t.Fatalf("%d writes while reading, want 3", writes)
	}
}

func TestRowSpoolKeepsRows(t *testing.T) {
	text := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
	full := normalizeRow(7, rawFields{
		Code: "RJ01000001", Tags: "Example tag", Links: linksJSON("RJ01000001", 3), SaleDate: "not a date",
		VoiceActors: "Name A", Title: "Example title", Note: "Example note", WorkType: "Voice",
		Circle: "Example circle", ArchiveSize: "1.5 GB", MP3Size: "bad",
	}, true, false)
	full.SourceRow = sql.NullInt64{Int64: 7, Valid: true}
	full.DownloadedAt = text("2026-01-01T00:00:00Z")
	full.Fields.WorkTypeRaw = text("")
	want := []sourceRow{
		full,
		normalizeRow(8, rawFields{Title: "no code"}, true, false),
		normalizeRow(9, rawFields{Code: "RJ01000002", Links: "not JSON"}, true, false),
		normalizeRow(10, rawFields{Code: "RJ01000003"}, true, false),
	}

	spool, err := newRowSpool(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	for _, row := range want {
		if err := spool.add(row); err != nil {
			t.Fatal(err)
		}
	}
	var got []sourceRow
	if err := spool.each(func(row sourceRow) error { got = append(got, row); return nil }); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows changed:\n%+v\nwant\n%+v", got, want)
	}
}

func TestWorksheetLastRow(t *testing.T) {
	path := writeLargeWorkbook(t, 30)
	// excelize leaves <dimension ref="A1">: the total is unknown.
	if got := worksheetLastRow(path); got != 1 {
		t.Errorf("excelize workbook: last row %d, want 1", got)
	}
	setDimension(t, path, "A1:K31")
	if got := worksheetLastRow(path); got != 31 {
		t.Errorf("patched workbook: last row %d, want 31", got)
	}
	for ref, want := range map[string]int{"A1:K75001": 75001, "$A$1:$K$9": 9, "B7": 7, "": 0, "A1:K": 0} {
		if got := lastRowOfRef(ref); got != want {
			t.Errorf("lastRowOfRef(%q) = %d, want %d", ref, got, want)
		}
	}
}

func TestConcurrentRunGetsErrImportRunning(t *testing.T) {
	db := openTestDB(t)
	path := writeWorkbook(t, []testRow{work("RJ01000001")})
	var inner error
	called := false
	res, err := Run(context.Background(), db, path, fullSync(), func(p Progress) {
		if p.Phase == PhaseApplying && !called {
			called = true
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, inner = Run(context.Background(), db, path, fullSync(), nil)
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("second Run waited for the first")
				<-done
			}
		}
	})
	if err != nil || res.Status != "completed" {
		t.Fatalf("first run: %v %+v", err, res)
	}
	if !errors.Is(inner, ErrImportRunning) {
		t.Fatalf("second run err = %v", inner)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM imports`); n != 1 {
		t.Fatalf("%d imports rows", n)
	}
}

// A read that fails partway must fail the import: taking it for a complete
// one would, for example, rewrite the link set of every work not yet read.
func TestLoadReportsAReadThatStopsPartway(t *testing.T) {
	db := openTestDB(t)
	mustImport(t, db, writeWorkbook(t, []testRow{work("RJ01000001"), work("RJ01000002")}), fullSync())

	for _, table := range []string{"works", "download_links", "work_type_aliases", "voice_actors"} {
		t.Run(table, func(t *testing.T) {
			tx, err := db.Write.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			// A temporary view hides the table. Its second row overflows abs.
			if _, err := tx.Exec(`CREATE TEMP VIEW ` + table + ` AS
				SELECT * FROM (SELECT *, row_number() OVER () AS n FROM main.` + table + `)
				WHERE abs(-9223372036854775808 + n - 2)`); err != nil {
				t.Fatal(err)
			}
			s := &syncer{ctx: context.Background(), tx: tx}
			if err := s.load(); err == nil || !strings.Contains(err.Error(), "integer overflow") {
				t.Fatalf("load = %v, want the read error", err)
			}
		})
	}
}

func TestErrorCap(t *testing.T) {
	old := maxStoredErrors
	maxStoredErrors = 3
	t.Cleanup(func() { maxStoredErrors = old })

	db := openTestDB(t)
	var rows []testRow
	for i := range 5 {
		r := work(codeN(i))
		r.ArchiveSize = "bad"
		rows = append(rows, r)
	}
	res := mustImport(t, db, writeWorkbook(t, rows), fullSync())
	if res.Stats.Errors != 5 || len(importErrors(t, db, res.ImportID)) != 3 {
		t.Fatalf("errors = %d stored %d", res.Stats.Errors, len(importErrors(t, db, res.ImportID)))
	}
	var stored int
	db.Read.QueryRow(`SELECT error_count FROM imports WHERE id = ?`, res.ImportID).Scan(&stored)
	if stored != 5 {
		t.Fatalf("error_count = %d", stored)
	}
}
