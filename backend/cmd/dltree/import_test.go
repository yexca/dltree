package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/yexca/dltree/backend/internal/store"
)

func writeCLIWorkbook(t *testing.T, codes ...string) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	header := []any{"DLsite_RJcode", "Links_mega", "DLsite_saledate", "DLsite_CV", "DLsite_title", "DLsite_Remark", "DLsite_Type", "DLsite_Club", "DLsite_TAG", "File_SourceSize", "File_MP3Size", "File_LRCSize"}
	f.SetSheetRow(sheet, "A1", &header)
	for i, code := range codes {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		row := []any{code, `{"Document":[{"FileNames":"Example.zip","MEGALinks":"https://mega.example/file/x","Size":10}]}`, "2024-01-02", "", "Example title", "", "", "Example circle", "", "", "", ""}
		f.SetSheetRow(sheet, cell, &row)
	}
	path := filepath.Join(t.TempDir(), "Example workbook.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func runImportCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), append([]string{"import"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestImportCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DLTREE_CONFIG_DIR", dir)
	t.Setenv("DLTREE_CACHE_DIR", dir)
	t.Setenv("DLTREE_DB_PATH", filepath.Join(dir, "dltree.db"))

	for _, args := range [][]string{nil, {"--bogus", "x.xlsx"}, {"a.xlsx", "b.xlsx"}} {
		if code, _, stderr := runImportCLI(t, args...); code != 2 || !strings.Contains(stderr, "Usage: dltree import") {
			t.Errorf("args %q: exit %d, stderr %q", args, code, stderr)
		}
	}
	if code, stdout, _ := runImportCLI(t, "-h"); code != 0 || !strings.Contains(stdout, "Usage") {
		t.Errorf("-h: exit %d", code)
	}

	two := writeCLIWorkbook(t, "RJ01000001", "RJ01000002")
	code, stdout, stderr := runImportCLI(t, two)
	if code != 0 || !strings.Contains(stdout, "import 1 completed") || !strings.Contains(stdout, "inserted:") ||
		!strings.Contains(stderr, "import 1: applying") {
		t.Fatalf("import: exit %d\nstdout %s\nstderr %s", code, stdout, stderr)
	}

	// Removing half the works trips the guard; flags after FILE are accepted.
	one := writeCLIWorkbook(t, "RJ01000001")
	code, stdout, _ = runImportCLI(t, one)
	if code != 1 || !strings.Contains(stdout, "import 2 failed: large_removal: would remove 1 of 2 works (50%)") {
		t.Fatalf("guard: exit %d\nstdout %s", code, stdout)
	}
	if code, stdout, _ = runImportCLI(t, one, "--no-full-sync"); code != 0 || !strings.Contains(stdout, "completed") {
		t.Fatalf("no full sync: exit %d\n%s", code, stdout)
	}
	if code, stdout, _ = runImportCLI(t, "--allow-large-removal", one); code != 0 || !strings.Contains(stdout, "removed:") {
		t.Fatalf("allow large removal: exit %d\n%s", code, stdout)
	}

	// A row a killed import left running does not stop the next one.
	db, err := store.Open(context.Background(), filepath.Join(dir, "dltree.db"), 1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Write.Exec(`INSERT INTO imports(source_kind, source_name, trigger, full_sync, status, started_at)
		VALUES ('xlsx', 'Example workbook.xlsx', 'cli', 1, 'running', '2026-01-01T00:00:00Z')`)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr = runImportCLI(t, one); code != 0 || !strings.Contains(stdout, "import 6 completed") {
		t.Fatalf("after a killed import: exit %d\n%s%s", code, stdout, stderr)
	}

	other := filepath.Join(dir, "notes.txt")
	os.WriteFile(other, []byte("hello"), 0o600)
	if code, _, stderr = runImportCLI(t, other); code != 1 || !strings.Contains(stderr, "neither") {
		t.Fatalf("unsupported: exit %d, %s", code, stderr)
	}
}
