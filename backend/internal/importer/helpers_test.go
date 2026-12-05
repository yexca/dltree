package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/yexca/dltree/backend/internal/store"
)

// testRow is one workbook data row. Fields hold cell values; nil leaves the
// cell empty.
type testRow struct {
	Code, Tags, Links, SaleDate, VoiceActors, Title, Note, WorkType, Circle, ArchiveSize, MP3Size any
}

func (r testRow) cells(headers []string) []any {
	byName := map[string]any{
		colCode: r.Code, colTags: r.Tags, colLinks: r.Links, colSaleDate: r.SaleDate,
		colVoiceActors: r.VoiceActors, colTitle: r.Title, colNote: r.Note, colWorkType: r.WorkType,
		colCircle: r.Circle, colArchiveSize: r.ArchiveSize, colMP3Size: r.MP3Size,
	}
	out := make([]any, len(headers))
	for i, h := range headers {
		out[i] = byName[h]
	}
	return out
}

// work returns a complete synthetic row for code.
func work(code string) testRow {
	return testRow{
		Code:        code,
		Tags:        "Example tag",
		Links:       linksJSON(code, 2),
		SaleDate:    "2024-01-02",
		VoiceActors: "Example voice A  Example voice B",
		Title:       "Example title " + code,
		Note:        "",
		WorkType:    "Voice",
		Circle:      "Example circle",
		ArchiveSize: "",
		MP3Size:     "",
	}
}

func linksJSON(code string, n int) string {
	s := `{"Document":[`
	for i := range n {
		if i > 0 {
			s += ","
		}
		s += fmt.Sprintf(`{"FileNames":"%s part%d.zip","MEGALinks":"https://mega.example/file/%s-%d","Size":%d}`, code, i+1, code, i, 1000*(i+1))
	}
	return s + "]}"
}

// writeWorkbook writes rows under the standard headers (or headers when
// given) into a new .xlsx file and returns its path.
func writeWorkbook(t testing.TB, rows []testRow, headers ...string) string {
	t.Helper()
	if headers == nil {
		headers = requiredHeaders
	}
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	header := make([]any, len(headers))
	for i, h := range headers {
		header[i] = h
	}
	if err := f.SetSheetRow(sheet, "A1", &header); err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		cells := r.cells(headers)
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := f.SetSheetRow(sheet, cell, &cells); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "Example workbook.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func openTestDB(t testing.TB) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "dltree.db"), 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func fullSync() Options {
	return Options{SourceName: "Example workbook.xlsx", Trigger: TriggerWeb, FullSync: true}
}

// mustImport runs an import that must complete.
func mustImport(t testing.TB, db *store.DB, path string, opts Options) Result {
	t.Helper()
	res, err := Run(context.Background(), db, path, opts, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Status != "completed" {
		t.Fatalf("import failed: %s: %s", res.ErrorCode, res.Message)
	}
	return res
}

func mustFail(t testing.TB, db *store.DB, path string, opts Options, code string) Result {
	t.Helper()
	res, err := Run(context.Background(), db, path, opts, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Status != "failed" || res.ErrorCode != code {
		t.Fatalf("result = %+v, want failed %s", res, code)
	}
	assertImportRow(t, db, res.ImportID, "failed", code)
	return res
}

func assertImportRow(t testing.TB, db *store.DB, id int64, status, code string) {
	t.Helper()
	var gotStatus string
	var gotCode, finished sql.NullString
	var total int
	err := db.Read.QueryRow(`SELECT status, error_code, finished_at, total_rows FROM imports WHERE id = ?`, id).
		Scan(&gotStatus, &gotCode, &finished, &total)
	if err != nil {
		t.Fatal(err)
	}
	if gotStatus != status || gotCode.String != code || !finished.Valid {
		t.Fatalf("imports row %d = %s %q finished %v; want %s %q", id, gotStatus, gotCode.String, finished.Valid, status, code)
	}
	if status == "failed" && total != 0 {
		t.Fatalf("failed import kept total_rows %d", total)
	}
}

// storedWorkRow is the works row fields tests look at.
type storedWorkRow struct {
	ID              int64
	Title, Circle   sql.NullString
	VoiceActors     sql.NullString
	Tags, Note      sql.NullString
	SaleDate        sql.NullString
	ArchiveBytes    sql.NullInt64
	MP3Bytes        sql.NullInt64
	LinkCount       int64
	LinkBytes       int64
	SizeBytes       sql.NullInt64
	SourceRow       sql.NullInt64
	Deleted         bool
	FirstImport     int64
	LastImport      int64
	ChangedRevision int64
	UpdatedAt       string
}

func getWork(t testing.TB, db *store.DB, code string) storedWorkRow {
	t.Helper()
	var w storedWorkRow
	err := db.Read.QueryRow(`SELECT id, title, circle, voice_actors_raw, tags_raw, note, sale_date,
		archive_size_bytes, mp3_size_bytes, link_count, link_bytes, size_bytes, source_row, is_deleted,
		first_import_id, last_import_id, changed_revision, updated_at
		FROM works WHERE code = ?`, code).Scan(&w.ID, &w.Title, &w.Circle, &w.VoiceActors, &w.Tags, &w.Note,
		&w.SaleDate, &w.ArchiveBytes, &w.MP3Bytes, &w.LinkCount, &w.LinkBytes, &w.SizeBytes, &w.SourceRow,
		&w.Deleted, &w.FirstImport, &w.LastImport, &w.ChangedRevision, &w.UpdatedAt)
	if err != nil {
		t.Fatalf("work %s: %v", code, err)
	}
	return w
}

func countRows(t testing.TB, db *store.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Read.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func revision(t testing.TB, db *store.DB) int64 {
	t.Helper()
	var r int64
	if err := db.Read.QueryRow(`SELECT COALESCE(MAX(changed_revision), 0) FROM works`).Scan(&r); err != nil {
		t.Fatal(err)
	}
	return r
}

type importErrorRow struct {
	Row      sql.NullInt64
	Code     sql.NullString
	Type     string
	RawValue sql.NullString
}

func importErrors(t testing.TB, db *store.DB, id int64) []importErrorRow {
	t.Helper()
	rows, err := db.Read.Query(`SELECT row_number, work_code, error_type, raw_value FROM import_errors
		WHERE import_id = ? ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []importErrorRow
	for rows.Next() {
		var e importErrorRow
		if err := rows.Scan(&e.Row, &e.Code, &e.Type, &e.RawValue); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// setDimension rewrites the first worksheet's <dimension> the way Excel and
// openpyxl write it; excelize always leaves ref="A1".
func setDimension(t testing.TB, path, ref string) {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "xl/worksheets/sheet1.xml" {
			patched := bytes.Replace(data, []byte(`<dimension ref="A1">`), []byte(`<dimension ref="`+ref+`">`), 1)
			if bytes.Equal(patched, data) {
				t.Fatal("no dimension element to patch")
			}
			data = patched
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	zr.Close()
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
