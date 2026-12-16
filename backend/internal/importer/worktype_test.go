package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/migrations"
)

// workType reads the stored type of code, canonical and as the source wrote it.
func workType(t *testing.T, db *store.DB, code string) (canonical, raw string) {
	t.Helper()
	var c, r sql.NullString
	if err := db.Read.QueryRow(`SELECT work_type, work_type_raw FROM works WHERE code = ?`, code).Scan(&c, &r); err != nil {
		t.Fatal(err)
	}
	return c.String, r.String
}

func TestImportStoresOneSpellingPerWorkType(t *testing.T) {
	db := openTestDB(t)
	row := work("RJ01000001")
	steps := []struct {
		source, stored string
		moves          bool
	}{
		{"動画", "视频", true}, // the insert
		{"视频", "视频", false},
		{"動畫", "视频", false},
		{"音声漫画", "有声漫画", true},
		{"ボイコミ", "有声漫画", false},
		// A spelling the table does not know passes through.
		{"Example type", "Example type", true},
	}
	var last int64
	for _, s := range steps {
		row.WorkType = s.source
		res := mustImport(t, db, writeWorkbook(t, []testRow{row}), fullSync())
		if s.moves {
			last = res.ImportID
		}
		if got := getWork(t, db, "RJ01000001").ChangedRevision; got != last {
			t.Errorf("%s: changed_revision %d, want %d", s.source, got, last)
		}
		if stored, raw := workType(t, db, "RJ01000001"); stored != s.stored || raw != s.source {
			t.Errorf("%s: stored %q from %q, want %q", s.source, stored, raw, s.stored)
		}
	}
}

// openBeforeWorkTypes returns the path of a database at schema version 3,
// holding rows as given.
func openBeforeWorkTypes(t *testing.T, statements ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dltree.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("exec %q: %v", query, err)
		}
	}
	exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`)
	for i, name := range []string{"0001_init.sql", "0002_downloads.sql", "0003_par2.sql"} {
		script, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(script))
		if _, err := db.Exec(`INSERT INTO schema_migrations VALUES (?, ?, '2026-01-01T00:00:00Z')`, i+1, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range statements {
		exec(s)
	}
	return path
}

const oneImport = `INSERT INTO imports (id, source_kind, source_name, trigger, full_sync, status, started_at, finished_at)
	VALUES (1, 'xlsx', 'Example workbook.xlsx', 'cli', 1, 'completed', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`

func oldWork(code, workType string, deleted int) string {
	return `INSERT INTO works (code, work_type, is_deleted, first_import_id, last_import_id, changed_revision, created_at, updated_at)
		VALUES ('` + code + `', '` + workType + `', ` + itoa(deleted) + `, 1, 1, 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`
}

func TestUpgradeRewritesStoredWorkTypesAtANewRevision(t *testing.T) {
	path := openBeforeWorkTypes(t, oneImport,
		oldWork("RJ01000001", "動画", 0),
		oldWork("RJ01000002", "视频", 0),
		oldWork("RJ01000003", "目录", 0),
		oldWork("RJ01000004", "Example type", 0),
		oldWork("RJ01000005", "音声漫画", 1),
	)
	db, err := store.Open(context.Background(), path, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, want := range []struct {
		code, stored, raw string
		revision          int64
	}{
		{"RJ01000001", "视频", "動画", 2},
		{"RJ01000002", "视频", "视频", 1},
		{"RJ01000003", "桌游", "目录", 2},
		{"RJ01000004", "Example type", "Example type", 1},
		// A tombstone serves no work type, so it does not move.
		{"RJ01000005", "有声漫画", "音声漫画", 1},
	} {
		stored, raw := workType(t, db, want.code)
		if got := getWork(t, db, want.code).ChangedRevision; stored != want.stored || raw != want.raw || got != want.revision {
			t.Errorf("%s: %q from %q at %d, want %q from %q at %d", want.code, stored, raw, got, want.stored, want.raw, want.revision)
		}
	}
	var changed, updated int
	var finished string
	if err := db.Read.QueryRow(`SELECT index_changed, updated_works, finished_at FROM imports WHERE id = 2`).Scan(&changed, &updated, &finished); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ParseTimestamp(finished); err != nil || changed != 2 || updated != 2 {
		t.Fatalf("recorded rewrite: %d changed, %d updated, finished %q (%v)", changed, updated, finished, err)
	}
}

func TestUpgradeLeavesNoImportWhenNoWorkTypeChanges(t *testing.T) {
	for name, statements := range map[string][]string{
		"empty":     nil,
		"canonical": {oneImport, oldWork("RJ01000001", "视频", 0), oldWork("RJ01000002", "动画", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			db, err := store.Open(context.Background(), openBeforeWorkTypes(t, statements...), 2)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var imports, revision int
			if err := db.Read.QueryRow(`SELECT COUNT(*) FROM imports`).Scan(&imports); err != nil {
				t.Fatal(err)
			}
			if err := db.Read.QueryRow(`SELECT COALESCE(MAX(changed_revision), 0) FROM works`).Scan(&revision); err != nil {
				t.Fatal(err)
			}
			if want := min(len(statements), 1); imports != want || revision != want {
				t.Fatalf("%d imports, revision %d; want %d of each", imports, revision, want)
			}
		})
	}
}

func TestWorkTypeAliasesMapInOneStep(t *testing.T) {
	db := openTestDB(t)
	var chained int
	if err := db.Read.QueryRow(`SELECT COUNT(*) FROM work_type_aliases
		WHERE canonical IN (SELECT alias FROM work_type_aliases)`).Scan(&chained); err != nil {
		t.Fatal(err)
	}
	if chained != 0 {
		t.Fatalf("%d canonical values are themselves aliases", chained)
	}
}
