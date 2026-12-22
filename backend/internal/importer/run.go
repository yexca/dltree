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
	"strings"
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

// importLock is the store lock an import holds from before its row exists
// until the row has its final status. The lock ends with the process that
// holds it, so whoever gets it knows that every row still running belongs to
// an import whose process is gone. A time limit could not tell: an import that
// is only slow, or on a suspended machine, would look dead too.
const importLock = "import-lock"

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

	unlock, ok, err := db.TryLock(ctx, importLock)
	if err != nil {
		return Result{}, fmt.Errorf("importer: %w", err)
	}
	if !ok {
		return Result{}, ErrImportRunning
	}
	defer unlock()
	if _, err := endInterrupted(ctx, db, opts.TempDir); err != nil {
		return Result{}, err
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

func countRunning(ctx context.Context, q querier) (int, error) {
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

// createImport inserts the running imports row.
func createImport(ctx context.Context, db *store.DB, kind SourceKind, opts Options, size int64, sum string) (int64, error) {
	res, err := db.Write.ExecContext(ctx, `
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
	tempDir   string // this import's own, deleted when it ends
}

func (r *importRun) execute(ctx context.Context) (res Result) {
	defer func() {
		if p := recover(); p != nil {
			res = r.fail(ctx, fmt.Errorf("panic: %v", p))
		}
	}()
	if err := r.makeTempDir(); err != nil {
		return r.fail(ctx, err)
	}
	defer os.RemoveAll(r.tempDir)
	r.progress(Progress{ImportID: r.id, Phase: PhaseReading})
	rows, err := newRowSpool(r.tempDir)
	if err != nil {
		return r.fail(ctx, err)
	}
	defer rows.Close()
	if err := r.read(ctx, rows); err != nil {
		return r.fail(ctx, err)
	}
	stats, err := r.apply(ctx, rows)
	if err != nil {
		return r.fail(ctx, err)
	}
	return Result{ImportID: r.id, Status: "completed", Stats: stats}
}

// read adds every row of the source, normalized, to rows. All of it happens
// before the write transaction, so a large workbook, which takes seconds to
// parse, keeps no other writer waiting.
func (r *importRun) read(ctx context.Context, rows *rowSpool) error {
	src, err := r.open(ctx)
	if err != nil {
		return err
	}
	defer src.Close()

	total := src.Total()
	report := func() {
		p := Progress{ImportID: r.id, Phase: PhaseReading, Done: rows.count}
		if total > 0 { // an unknown total stays 0 until the rows run out
			p.Total = max(total, rows.count)
		}
		r.progress(p)
	}
	for {
		row, ok, err := src.Next()
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		if err := rows.add(row); err != nil {
			return err
		}
		if rows.count%progressEvery == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			report()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.opts.FullSync && rows.count == 0 {
		return &importFailure{Code: codeEmptySource, Message: "the source has no data rows"}
	}
	total = rows.count
	report()
	return nil
}

func (r *importRun) open(ctx context.Context) (source, error) {
	if r.kind == KindLegacySQLite {
		return openLegacy(ctx, r.path)
	}
	return openWorkbook(ctx, r.path, r.tempDir)
}

// tempDirPrefix starts the name of every import's temporary directory.
const tempDirPrefix = "dltree-import-"

func (r *importRun) makeTempDir() error {
	if r.opts.TempDir != "" {
		if err := os.MkdirAll(r.opts.TempDir, 0o750); err != nil {
			return fmt.Errorf("create temporary directory: %w", err)
		}
	}
	dir, err := os.MkdirTemp(r.opts.TempDir, tempDirPrefix)
	if err != nil {
		return fmt.Errorf("create temporary directory: %w", err)
	}
	r.tempDir = dir
	return nil
}

// removeTempDirs deletes the temporary directories dead imports left in
// parent, best effort. The caller holds importLock, so no live import has one
// there. The system's own temporary directory (an empty parent) is left
// alone: imports into other databases use it too.
func removeTempDirs(parent string) {
	if parent == "" {
		return
	}
	entries, err := os.ReadDir(parent)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("look for leftover import files", "err", err)
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), tempDirPrefix) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(parent, e.Name())); err != nil {
			slog.Warn("delete leftover import files", "err", err)
			continue
		}
		slog.Info("deleted leftover import files", "dir", e.Name())
	}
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
		WHERE id = ? AND status = 'running'`, code, msg, store.Now(), r.id); werr != nil {
		slog.Error("record failed import", "import_id", r.id, "err", werr)
	}
	return Result{ImportID: r.id, Status: "failed", ErrorCode: code, Message: msg}
}

func recoverInterrupted(ctx context.Context, db *store.DB, tempDir string) (int, error) {
	unlock, ok, err := db.TryLock(ctx, importLock)
	if err != nil {
		return 0, fmt.Errorf("importer: %w", err)
	}
	if !ok {
		return 0, nil // the running import is alive
	}
	defer unlock()
	return endInterrupted(ctx, db, tempDir)
}

// endInterrupted deletes what dead imports left in tempDir and marks every
// running import failed. The caller holds importLock.
func endInterrupted(ctx context.Context, db *store.DB, tempDir string) (int, error) {
	removeTempDirs(tempDir)
	res, err := db.Write.ExecContext(ctx, `
		UPDATE imports SET status = 'failed', error_code = ?, message = ?, finished_at = ?
		WHERE status = 'running'`,
		codeInterrupted, "the import's process stopped before it finished", store.Now())
	if err != nil {
		return 0, fmt.Errorf("importer: recover interrupted imports: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("importer: recover interrupted imports: %w", err)
	}
	return int(n), nil
}
