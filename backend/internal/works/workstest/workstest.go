// Package workstest seeds a test database with imports, works, voice actors,
// links, and row errors through plain SQL, so the server's tests do not depend
// on the importer. Fixtures are synthetic.
package workstest

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yexca/dltree/backend/internal/store"
)

// OpenDB opens a migrated database in a temporary directory.
func OpenDB(t testing.TB) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "dltree.db"), 2)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// Import is an imports row.
type Import struct {
	SourceName string // default "Example.xlsx"
	Status     string // default "completed"
	ErrorCode  string
	Message    string
	StartedAt  string // default 2026-01-01T00:00:00Z
	FinishedAt string // default StartedAt when not running
	Inserted   int
	Errors     int
}

// AddImport inserts an imports row and returns its id.
func AddImport(t testing.TB, db *store.DB, im Import) int64 {
	t.Helper()
	if im.SourceName == "" {
		im.SourceName = "Example.xlsx"
	}
	if im.Status == "" {
		im.Status = "completed"
	}
	if im.StartedAt == "" {
		im.StartedAt = "2026-01-01T00:00:00Z"
	}
	if im.FinishedAt == "" && im.Status != "running" {
		im.FinishedAt = im.StartedAt
	}
	res, err := db.Write.Exec(`INSERT INTO imports(source_kind, source_name, source_size, trigger, full_sync,
		allow_large_removal, status, error_code, message, started_at, finished_at, inserted_works, error_count)
		VALUES ('xlsx', ?, 1000, 'web', 1, 0, ?, ?, ?, ?, ?, ?, ?)`,
		im.SourceName, im.Status, null(im.ErrorCode), null(im.Message), im.StartedAt, null(im.FinishedAt),
		im.Inserted, im.Errors)
	if err != nil {
		t.Fatalf("add import: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

// Link is a download_links row.
type Link struct {
	Group    string // default "C"
	Order    int
	FileName string
	URL      string
	Size     int64
	Deleted  bool
}

// Work is a works row. Empty strings are stored as NULL.
type Work struct {
	Code            string
	Title           string
	Circle          string
	VoiceActors     []string
	Tags            string
	Type            string
	SaleDate        string
	Note            string
	ArchiveSizeRaw  string
	SizeBytes       *int64
	Deleted         bool
	ImportID        int64 // first, last, and changed revision unless set below
	ChangedRevision int64
	UpdatedAt       string // default 2026-01-01T00:00:00Z
	Links           []Link
}

// Size returns a pointer for Work.SizeBytes.
func Size(n int64) *int64 { return &n }

// AddWork inserts a work with its voice actors and links and returns its id.
func AddWork(t testing.TB, db *store.DB, w Work) int64 {
	t.Helper()
	tx, err := db.Write.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback()
	id := InsertWork(t, tx, w)
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return id
}

// InsertWork inserts a work inside tx; bulk seeding uses it.
func InsertWork(t testing.TB, tx *sql.Tx, w Work) int64 {
	t.Helper()
	if w.ImportID == 0 {
		w.ImportID = 1
	}
	if w.ChangedRevision == 0 {
		w.ChangedRevision = w.ImportID
	}
	if w.UpdatedAt == "" {
		w.UpdatedAt = "2026-01-01T00:00:00Z"
	}
	var linkCount, linkBytes int64
	for _, l := range w.Links {
		if !l.Deleted {
			linkCount++
			linkBytes += l.Size
		}
	}
	var deletedAt any
	if w.Deleted {
		deletedAt = w.UpdatedAt
	}
	var size any
	if w.SizeBytes != nil {
		size = *w.SizeBytes
	}
	vaRaw := ""
	for i, v := range w.VoiceActors {
		if i > 0 {
			vaRaw += "  "
		}
		vaRaw += v
	}
	res, err := tx.Exec(`INSERT INTO works(code, title, circle, voice_actors_raw, tags_raw, sale_date, work_type, note,
		archive_size_raw, archive_size_bytes, link_count, link_bytes, size_bytes, is_deleted, deleted_at,
		first_import_id, last_import_id, changed_revision, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.Code, null(w.Title), null(w.Circle), null(vaRaw), null(w.Tags), null(w.SaleDate), null(w.Type), null(w.Note),
		null(w.ArchiveSizeRaw), size, linkCount, linkBytes, size, w.Deleted, deletedAt,
		w.ImportID, w.ImportID, w.ChangedRevision, "2026-01-01T00:00:00Z", w.UpdatedAt)
	if err != nil {
		t.Fatalf("add work %s: %v", w.Code, err)
	}
	id, _ := res.LastInsertId()
	for i, name := range w.VoiceActors {
		if _, err := tx.Exec(`INSERT INTO voice_actors(name) VALUES (?) ON CONFLICT(name) DO NOTHING`, name); err != nil {
			t.Fatalf("add voice actor: %v", err)
		}
		if _, err := tx.Exec(`INSERT INTO work_voice_actors(work_id, voice_actor_id, position)
			SELECT ?, id, ? FROM voice_actors WHERE name = ?`, id, i, name); err != nil {
			t.Fatalf("link voice actor: %v", err)
		}
	}
	for _, l := range w.Links {
		if l.Group == "" {
			l.Group = "C"
		}
		var delImport, delAt any
		if l.Deleted {
			delImport, delAt = w.ImportID, w.UpdatedAt
		}
		if _, err := tx.Exec(`INSERT INTO download_links(work_id, link_group, link_order, file_name, url, size_bytes,
			set_hash, first_import_id, is_deleted, deleted_import_id, deleted_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 'hash', ?, ?, ?, ?, '2026-01-01T00:00:00Z')`,
			id, l.Group, l.Order, l.FileName, l.URL, l.Size, w.ImportID, l.Deleted, delImport, delAt); err != nil {
			t.Fatalf("add link: %v", err)
		}
	}
	if _, err := tx.Exec(`UPDATE works SET par2_link_count = (SELECT COUNT(*) FROM download_links
		WHERE work_id = ?1 AND is_deleted = 0 AND is_par2) WHERE id = ?1`, id); err != nil {
		t.Fatalf("count par2 links: %v", err)
	}
	return id
}

// AddImportError inserts a row error.
func AddImportError(t testing.TB, db *store.DB, importID int64, row int64, code, errType, message, raw string) {
	t.Helper()
	if _, err := db.Write.Exec(`INSERT INTO import_errors(import_id, row_number, work_code, error_type, message, raw_value, created_at)
		VALUES (?, ?, ?, ?, ?, ?, '2026-01-01T00:00:00Z')`, importID, row, null(code), errType, message, null(raw)); err != nil {
		t.Fatalf("add import error: %v", err)
	}
}

func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}
