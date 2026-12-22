package works

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/yexca/dltree/backend/internal/store"
)

// Overview holds the catalog counts and the index revision. The handler adds
// the last import and the Work Index access state.
type Overview struct {
	Works struct {
		Active  int `json:"active"`
		Removed int `json:"removed"`
	} `json:"works"`
	Links struct {
		Active      int64 `json:"active"`
		ActiveBytes int64 `json:"activeBytes"`
		// Par2 counts active links of active works that are .par2 files.
		Par2 int64 `json:"par2"`
		// Downloaded counts active links of active works that are not .par2
		// files and have downloadedAt set.
		Downloaded int64 `json:"downloaded"`
	} `json:"links"`
	Index IndexState `json:"index"`
}

// IndexState is the Work Index revision as the Work Index API reports it.
type IndexState struct {
	Revision   int64   `json:"revision"`
	EntryCount int     `json:"entryCount"`
	UpdatedAt  *string `json:"updatedAt"`
}

// GetOverview reads the counts in one read transaction. Links count the
// active links of active works, from the per-work totals the sync engine
// keeps. TOTAL adds the bytes as floats, exact up to 2^53, because SUM fails
// when the workbook's sizes overflow an integer; the cast stops at the largest
// int64.
func GetOverview(ctx context.Context, db *store.DB) (Overview, error) {
	var o Overview
	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return o, fmt.Errorf("works: overview: %w", err)
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(is_deleted = 0), 0),
		COALESCE(SUM(is_deleted = 1), 0),
		COALESCE(SUM(CASE WHEN is_deleted = 0 THEN link_count END), 0),
		CAST(TOTAL(CASE WHEN is_deleted = 0 THEN link_bytes END) AS INTEGER),
		COALESCE(SUM(CASE WHEN is_deleted = 0 THEN par2_link_count END), 0),
		COALESCE(SUM(CASE WHEN is_deleted = 0 THEN downloaded_link_count END), 0),
		COALESCE(MAX(changed_revision), 0)
		FROM works`).Scan(&o.Works.Active, &o.Works.Removed, &o.Links.Active, &o.Links.ActiveBytes,
		&o.Links.Par2, &o.Links.Downloaded, &o.Index.Revision)
	if err != nil {
		return o, fmt.Errorf("works: overview: %w", err)
	}
	o.Index.EntryCount = o.Works.Active
	if o.Index.Revision > 0 {
		var finished sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT finished_at FROM imports WHERE id = ?`, o.Index.Revision).Scan(&finished)
		if err != nil && err != sql.ErrNoRows {
			return o, fmt.Errorf("works: overview: %w", err)
		}
		o.Index.UpdatedAt = store.StringPtr(finished)
	}
	return o, nil
}
