package works

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/yexca/dltree/backend/internal/store"
)

// ImportStats are an import's counts.
type ImportStats struct {
	TotalRows       int `json:"totalRows"`
	Inserted        int `json:"inserted"`
	Updated         int `json:"updated"`
	Unchanged       int `json:"unchanged"`
	Restored        int `json:"restored"`
	Removed         int `json:"removed"`
	LinkSetsChanged int `json:"linkSetsChanged"`
	Errors          int `json:"errors"`
	IndexChanged    int `json:"indexChanged"`
}

// ImportSummary is one imports row.
type ImportSummary struct {
	ID                int64       `json:"id"`
	SourceKind        string      `json:"sourceKind"`
	SourceName        string      `json:"sourceName"`
	SourceSize        *int64      `json:"sourceSize"`
	Trigger           string      `json:"trigger"`
	FullSync          bool        `json:"fullSync"`
	AllowLargeRemoval bool        `json:"allowLargeRemoval"`
	Status            string      `json:"status"`
	ErrorCode         *string     `json:"errorCode"`
	Message           *string     `json:"message"`
	StartedAt         string      `json:"startedAt"`
	FinishedAt        *string     `json:"finishedAt"`
	Stats             ImportStats `json:"stats"`
}

const importCols = `SELECT id, source_kind, source_name, source_size, trigger, full_sync,
	allow_large_removal, status, error_code, message, started_at, finished_at,
	total_rows, inserted_works, updated_works, unchanged_works, restored_works,
	removed_works, link_sets_changed, error_count, index_changed FROM imports `

type rowScanner interface{ Scan(dest ...any) error }

func scanImport(r rowScanner) (ImportSummary, error) {
	var s ImportSummary
	var size sql.NullInt64
	var code, msg, finished sql.NullString
	err := r.Scan(&s.ID, &s.SourceKind, &s.SourceName, &size, &s.Trigger, &s.FullSync,
		&s.AllowLargeRemoval, &s.Status, &code, &msg, &s.StartedAt, &finished,
		&s.Stats.TotalRows, &s.Stats.Inserted, &s.Stats.Updated, &s.Stats.Unchanged, &s.Stats.Restored,
		&s.Stats.Removed, &s.Stats.LinkSetsChanged, &s.Stats.Errors, &s.Stats.IndexChanged)
	s.SourceSize, s.ErrorCode, s.Message, s.FinishedAt = store.Int64Ptr(size), store.StringPtr(code), store.StringPtr(msg), store.StringPtr(finished)
	return s, err
}

// ListImports returns a page of imports, newest first.
func ListImports(ctx context.Context, db *store.DB, page, pageSize int) (Page[ImportSummary], error) {
	out := Page[ImportSummary]{Items: []ImportSummary{}, Page: page, PageSize: pageSize}
	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, fmt.Errorf("works: list imports: %w", err)
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM imports`).Scan(&out.Total); err != nil {
		return out, fmt.Errorf("works: count imports: %w", err)
	}
	rows, err := tx.QueryContext(ctx, importCols+`ORDER BY id DESC LIMIT ? OFFSET ?`, pageSize, (page-1)*pageSize)
	if err != nil {
		return out, fmt.Errorf("works: list imports: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		s, err := scanImport(rows)
		if err != nil {
			return out, fmt.Errorf("works: list imports: %w", err)
		}
		out.Items = append(out.Items, s)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("works: list imports: %w", err)
	}
	return out, nil
}

// GetImport returns one import, or ErrNotFound.
func GetImport(ctx context.Context, db *store.DB, id int64) (ImportSummary, error) {
	s, err := scanImport(db.Read.QueryRowContext(ctx, importCols+`WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ImportSummary{}, ErrNotFound
	}
	if err != nil {
		return ImportSummary{}, fmt.Errorf("works: get import: %w", err)
	}
	return s, nil
}

// LastImport returns the newest import, or nil when there is none.
func LastImport(ctx context.Context, db *store.DB) (*ImportSummary, error) {
	s, err := scanImport(db.Read.QueryRowContext(ctx, importCols+`ORDER BY id DESC LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("works: last import: %w", err)
	}
	return &s, nil
}

// ImportRunning reports whether an imports row is running (for example a CLI
// import in another process).
func ImportRunning(ctx context.Context, db *store.DB) (bool, error) {
	var n int
	if err := db.Read.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM imports WHERE status = 'running'`).Scan(&n); err != nil {
		return false, fmt.Errorf("works: running imports: %w", err)
	}
	return n > 0, nil
}

// ImportError is one import_errors row.
type ImportError struct {
	ID        int64   `json:"id"`
	RowNumber *int64  `json:"rowNumber"`
	WorkCode  *string `json:"workCode"`
	ErrorType string  `json:"errorType"`
	Message   string  `json:"message"`
	RawValue  *string `json:"rawValue"`
}

// ImportErrorPage is a page of row errors with the count of each type.
type ImportErrorPage struct {
	Page[ImportError]
	Types []TypeCount `json:"types"`
}

// ListImportErrors returns a page of an import's row errors in row order,
// optionally only those of errorType. ErrNotFound when the import does not
// exist. Types always counts every error of the import.
func ListImportErrors(ctx context.Context, db *store.DB, importID int64, errorType string, page, pageSize int) (ImportErrorPage, error) {
	out := ImportErrorPage{Page: Page[ImportError]{Items: []ImportError{}, Page: page, PageSize: pageSize}, Types: []TypeCount{}}
	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, fmt.Errorf("works: import errors: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM imports WHERE id = ?`, importID).Scan(&exists); err != nil {
		return out, fmt.Errorf("works: import errors: %w", err)
	}
	if exists == 0 {
		return out, ErrNotFound
	}

	rows, err := tx.QueryContext(ctx, `SELECT error_type, COUNT(*) AS n FROM import_errors
		WHERE import_id = ? GROUP BY error_type ORDER BY n DESC, error_type`, importID)
	if err != nil {
		return out, fmt.Errorf("works: import error types: %w", err)
	}
	for rows.Next() {
		var t TypeCount
		if err := rows.Scan(&t.Value, &t.Count); err != nil {
			rows.Close()
			return out, fmt.Errorf("works: import error types: %w", err)
		}
		out.Types = append(out.Types, t)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return out, fmt.Errorf("works: import error types: %w", err)
	}

	filter, args := `WHERE import_id = ?`, []any{importID}
	if errorType != "" {
		filter += ` AND error_type = ?`
		args = append(args, errorType)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM import_errors `+filter, args...).Scan(&out.Total); err != nil {
		return out, fmt.Errorf("works: import errors: %w", err)
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err = tx.QueryContext(ctx, `SELECT id, row_number, work_code, error_type, message, raw_value
		FROM import_errors `+filter+` ORDER BY row_number IS NULL, row_number, id LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return out, fmt.Errorf("works: import errors: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanImportError(rows)
		if err != nil {
			return out, fmt.Errorf("works: import errors: %w", err)
		}
		out.Items = append(out.Items, e)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("works: import errors: %w", err)
	}
	return out, nil
}

func scanImportError(r rowScanner) (ImportError, error) {
	var e ImportError
	var row sql.NullInt64
	var code, raw sql.NullString
	err := r.Scan(&e.ID, &row, &code, &e.ErrorType, &e.Message, &raw)
	e.RowNumber, e.WorkCode, e.RawValue = store.Int64Ptr(row), store.StringPtr(code), store.StringPtr(raw)
	return e, err
}

// EachImportError calls fn for every row error of an import in row order.
// ErrNotFound when the import does not exist. It stops at fn's first error.
func EachImportError(ctx context.Context, db *store.DB, importID int64, fn func(ImportError) error) error {
	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("works: import errors: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM imports WHERE id = ?`, importID).Scan(&exists); err != nil {
		return fmt.Errorf("works: import errors: %w", err)
	}
	if exists == 0 {
		return ErrNotFound
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, row_number, work_code, error_type, message, raw_value
		FROM import_errors WHERE import_id = ? ORDER BY row_number IS NULL, row_number, id`, importID)
	if err != nil {
		return fmt.Errorf("works: import errors: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanImportError(rows)
		if err != nil {
			return fmt.Errorf("works: import errors: %w", err)
		}
		if err := fn(e); err != nil {
			return err
		}
	}
	return rows.Err()
}
