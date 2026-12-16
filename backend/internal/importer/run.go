package importer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/yexca/dltree/backend/internal/store"
)

// imports.error_code values.
const (
	codeUnreadableFile = "unreadable_file"
	codeMissingColumns = "missing_columns"
	codeEmptySource    = "empty_source"
	codeLargeRemoval   = "large_removal"
	codeCanceled       = "canceled"
	codeInterrupted    = "interrupted"
	codeInternal       = "internal"
)

// maxStoredErrors caps import_errors rows per import; later errors are only
// counted. A variable so tests can lower it.
var maxStoredErrors = 50_000

const (
	// progressEvery is how many rows pass between progress reports and
	// cancellation checks.
	progressEvery = 500

	thresholdSettingKey = "import.large_removal_threshold_percent"
	defaultThreshold    = 10
)

var (
	zipMagic    = []byte("PK\x03\x04")
	sqliteMagic = []byte("SQLite format 3\x00")
)

func detectKind(path string) (SourceKind, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("importer: open source: %w", err)
	}
	defer f.Close()
	head := make([]byte, len(sqliteMagic))
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("importer: read source: %w", err)
	}
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, zipMagic):
		return KindXLSX, nil
	case bytes.Equal(head, sqliteMagic):
		return KindLegacySQLite, nil
	}
	return "", ErrUnsupportedFile
}

// active holds the databases with an import running in this process, so a
// second Run fails at once instead of waiting for the writer connection.
var active sync.Map // *store.DB -> struct{}

func run(ctx context.Context, db *store.DB, path string, opts Options, progress func(Progress)) (Result, error) {
	if progress == nil {
		progress = func(Progress) {}
	}
	kind, err := detectKind(path)
	if err != nil {
		return Result{}, err
	}
	size, sum, err := hashFile(path)
	if err != nil {
		return Result{}, err
	}
	if opts.SourceName == "" {
		opts.SourceName = filepath.Base(path)
	}
	if opts.Trigger == "" {
		opts.Trigger = TriggerCLI
	}

	if _, busy := active.LoadOrStore(db, struct{}{}); busy {
		return Result{}, ErrImportRunning
	}
	defer active.Delete(db)

	// Another process may hold the writer for a long import; its running
	// row is visible to readers, so refuse without waiting on the writer.
	if running, err := countRunning(ctx, db.Read); err != nil {
		return Result{}, fmt.Errorf("importer: check running imports: %w", err)
	} else if running > 0 {
		return Result{}, ErrImportRunning
	}
	threshold, err := removalThreshold(ctx, db, opts)
	if err != nil {
		return Result{}, err
	}

	id, err := createImport(ctx, db, kind, opts, size, sum)
	if err != nil {
		return Result{}, err
	}
	r := &importRun{
		db:        db,
		id:        id,
		kind:      kind,
		path:      path,
		opts:      opts,
		threshold: threshold,
		progress:  progress,
	}
	progress(Progress{ImportID: id, Phase: PhaseReading})
	return r.execute(ctx), nil
}

func hashFile(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", fmt.Errorf("importer: open source: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", fmt.Errorf("importer: read source: %w", err)
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func countRunning(ctx context.Context, q queryer) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM imports WHERE status = 'running'`).Scan(&n)
	return n, err
}

// removalThreshold is the large-removal guard's percentage: the option when
// above 0, else the stored setting, else 10.
func removalThreshold(ctx context.Context, db *store.DB, opts Options) (int, error) {
	if opts.LargeRemovalThresholdPercent > 0 {
		return min(opts.LargeRemovalThresholdPercent, 100), nil
	}
	var value string
	err := db.Read.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, thresholdSettingKey).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultThreshold, nil
	}
	if err != nil {
		return 0, fmt.Errorf("importer: read settings: %w", err)
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 100 {
		return defaultThreshold, nil
	}
	return n, nil
}

// createImport inserts the running imports row in one short transaction.
func createImport(ctx context.Context, db *store.DB, kind SourceKind, opts Options, size int64, sum string) (int64, error) {
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("importer: begin: %w", err)
	}
	defer tx.Rollback()
	if running, err := countRunning(ctx, tx); err != nil {
		return 0, fmt.Errorf("importer: check running imports: %w", err)
	} else if running > 0 {
		return 0, ErrImportRunning
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO imports(source_kind, source_name, source_size, source_sha256, trigger,
		                    full_sync, allow_large_removal, status, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'running', ?)`,
		string(kind), opts.SourceName, size, sum, string(opts.Trigger),
		opts.FullSync, opts.AllowLargeRemoval, store.Now())
	if err != nil {
		return 0, fmt.Errorf("importer: create import: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("importer: create import: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("importer: create import: %w", err)
	}
	return id, nil
}

// importRun is one import after its row exists.
type importRun struct {
	db        *store.DB
	id        int64
	kind      SourceKind
	path      string
	opts      Options
	threshold int
	progress  func(Progress)
}

func (r *importRun) execute(ctx context.Context) (res Result) {
	defer func() {
		if p := recover(); p != nil {
			res = r.fail(ctx, fmt.Errorf("panic: %v", p))
		}
	}()
	src, err := r.open(ctx)
	if err != nil {
		return r.fail(ctx, err)
	}
	defer src.Close()
	stats, err := r.apply(ctx, src)
	if err != nil {
		return r.fail(ctx, err)
	}
	return Result{ImportID: r.id, Status: "completed", Stats: stats}
}

func (r *importRun) open(ctx context.Context) (source, error) {
	if r.kind == KindLegacySQLite {
		return openLegacy(ctx, r.path)
	}
	return openWorkbook(ctx, r.path)
}

// stampFinished sets finished_at again once the import has committed. The
// commit of a large import takes seconds (it writes the whole transaction to
// the WAL and checkpoints it), so the stamp written inside the transaction is
// early by that much. Best effort: if this write fails, that stamp stays.
func (r *importRun) stampFinished(ctx context.Context) {
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := r.db.Write.ExecContext(wctx,
		`UPDATE imports SET finished_at = ? WHERE id = ?`, store.Now(), r.id); err != nil {
		slog.Warn("record import finish time", "import_id", r.id, "err", err)
	}
}

// fail records the import as failed. The transaction is already rolled back.
func (r *importRun) fail(ctx context.Context, err error) Result {
	code, msg := codeInternal, "the import failed because of an internal error"
	if f, ok := asFailure(err); ok {
		code, msg = f.Code, f.Message
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		code, msg = codeCanceled, "the import was canceled"
	}
	if code == codeInternal || code == codeUnreadableFile {
		slog.Error("import failed", "import_id", r.id, "error_code", code, "err", err)
	}

	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	if _, werr := r.db.Write.ExecContext(wctx, `
		UPDATE imports SET status = 'failed', error_code = ?, message = ?, finished_at = ?
		WHERE id = ?`, code, msg, store.Now(), r.id); werr != nil {
		slog.Error("record failed import", "import_id", r.id, "err", werr)
	}
	return Result{ImportID: r.id, Status: "failed", ErrorCode: code, Message: msg}
}

func recoverInterrupted(ctx context.Context, db *store.DB) (int, error) {
	res, err := db.Write.ExecContext(ctx, `
		UPDATE imports SET status = 'failed', error_code = ?, message = ?, finished_at = ?
		WHERE status = 'running'`,
		codeInterrupted, "the server stopped before the import finished", store.Now())
	if err != nil {
		return 0, fmt.Errorf("importer: recover interrupted imports: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("importer: recover interrupted imports: %w", err)
	}
	return int(n), nil
}
