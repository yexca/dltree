package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/yexca/dltree/backend/internal/store"
)

// ThresholdKey is the settings key of the large-removal threshold.
const ThresholdKey = "import.large_removal_threshold_percent"

// DefaultThresholdPercent applies when the setting is absent or invalid.
const DefaultThresholdPercent = 10

// ImportSettings are the administrator's import settings.
type ImportSettings struct {
	LargeRemovalThresholdPercent int `json:"largeRemovalThresholdPercent"`
}

// ValidThreshold reports whether p is an allowed threshold (1 to 100).
func ValidThreshold(p int) bool { return p >= 1 && p <= 100 }

// LoadImportSettings reads the import settings, with defaults for absent or
// invalid values.
func LoadImportSettings(ctx context.Context, db *store.DB) (ImportSettings, error) {
	s := ImportSettings{LargeRemovalThresholdPercent: DefaultThresholdPercent}
	var v string
	err := db.Read.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, ThresholdKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("jobs: read settings: %w", err)
	}
	if n, err := strconv.Atoi(v); err == nil && ValidThreshold(n) {
		s.LargeRemovalThresholdPercent = n
	}
	return s, nil
}

// SaveImportSettings stores s. The caller validates it.
func SaveImportSettings(ctx context.Context, db *store.DB, s ImportSettings) error {
	return SaveSettings(ctx, db, s.Rows())
}

// Rows returns the import settings as stored key/value pairs.
func (s ImportSettings) Rows() map[string]string {
	return map[string]string{ThresholdKey: strconv.Itoa(s.LargeRemovalThresholdPercent)}
}

// SaveSettings stores settings rows (key -> value) in one transaction, so a
// PUT /api/settings that names several sections stores all or nothing. The
// caller validates the values.
func SaveSettings(ctx context.Context, db *store.DB, rows map[string]string) error {
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("jobs: save settings: %w", err)
	}
	defer tx.Rollback()
	now := store.Now()
	for k, v := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			k, v, now); err != nil {
			return fmt.Errorf("jobs: save settings: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("jobs: save settings: %w", err)
	}
	return nil
}
