package importer

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// writeLargeWorkbook streams a workbook of n rows with 2 to 4 links each.
func writeLargeWorkbook(t testing.TB, n int) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	sw, err := f.NewStreamWriter(f.GetSheetName(0))
	if err != nil {
		t.Fatal(err)
	}
	header := make([]any, len(requiredHeaders))
	for i, h := range requiredHeaders {
		header[i] = h
	}
	if err := sw.SetRow("A1", header); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		code := fmt.Sprintf("RJ%08d", 1000000+i)
		r := testRow{
			Code:        code,
			Tags:        "Example tag A Example tag B",
			Links:       linksJSON(code, 2+i%3),
			SaleDate:    "2024-01-02",
			VoiceActors: fmt.Sprintf("Example voice %d  Example voice %d", i%500, (i+7)%500),
			Title:       "Example title " + code,
			Note:        "",
			WorkType:    "Voice",
			Circle:      fmt.Sprintf("Example circle %d", i%2000),
			ArchiveSize: fmt.Sprintf("%d.5 MB", 100+i%900),
			MP3Size:     "",
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := sw.SetRow(cell, r.cells(requiredHeaders)); err != nil {
			t.Fatal(err)
		}
	}
	if err := sw.Flush(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Example large workbook.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportPerformance100000Rows(t *testing.T) {
	if testing.Short() {
		t.Skip("performance test")
	}
	const rows = 100_000
	path := writeLargeWorkbook(t, rows)
	db := openTestDB(t)

	start := time.Now()
	res := mustImport(t, db, path, fullSync())
	first := time.Since(start)
	t.Logf("first import of %d rows (%d links): %s", rows, countRows(t, db, `SELECT COUNT(*) FROM download_links`), first)
	if res.Stats.Inserted != rows || res.Stats.Errors != 0 {
		t.Fatalf("stats = %+v", res.Stats)
	}
	if first > 60*time.Second {
		t.Fatalf("first import took %s", first)
	}

	start = time.Now()
	res, err := Run(context.Background(), db, path, fullSync(), nil)
	again := time.Since(start)
	t.Logf("re-import with no changes: %s", again)
	if err != nil || res.Stats.Unchanged != rows {
		t.Fatalf("re-import: %v %+v", err, res.Stats)
	}
	if again > 60*time.Second {
		t.Fatalf("re-import took %s", again)
	}
}
