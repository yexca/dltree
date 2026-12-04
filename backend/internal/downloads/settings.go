package downloads

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/yexca/dltree/backend/internal/store"
)

// Settings keys (docs/design/data-model.md#settings).
const (
	KeyConcurrency    = "download.concurrency"
	KeyFolderTemplate = "download.folder_template"
	KeyMinFreeMB      = "download.min_free_mb"
	KeyPaused         = "download.paused"
	KeyPauseReason    = "download.pause_reason"
)

// Defaults and limits.
const (
	DefaultConcurrency    = 2
	DefaultFolderTemplate = "{code}"
	DefaultMinFreeMB      = 10240
	MaxConcurrency        = 8
	MaxMinFreeMB          = 1048576
)

// PauseReason says why the queue is paused.
type PauseReason string

const (
	PauseNone          PauseReason = ""
	PauseManual        PauseReason = "manual"
	PauseDiskSpace     PauseReason = "disk_space"
	PauseMegaQuota     PauseReason = "mega_quota"
	PauseMegaUnavail   PauseReason = "mega_unavailable"
	PauseMegaSignedOut PauseReason = "mega_signed_out"
)

func validPauseReason(r PauseReason) bool {
	switch r {
	case PauseManual, PauseDiskSpace, PauseMegaQuota, PauseMegaUnavail, PauseMegaSignedOut:
		return true
	}
	return false
}

// Settings are the administrator's download settings.
type Settings struct {
	Concurrency    int    `json:"concurrency"`
	FolderTemplate string `json:"folderTemplate"`
	MinFreeMB      int64  `json:"minFreeMB"`
}

// ValidConcurrency reports whether n is an allowed concurrency (1 to 8).
func ValidConcurrency(n int) bool { return n >= 1 && n <= MaxConcurrency }

// ValidMinFreeMB reports whether n is an allowed minimum (0 to 1048576).
func ValidMinFreeMB(n int64) bool { return n >= 0 && n <= MaxMinFreeMB }

// Validate checks every field and returns a readable problem.
func (s Settings) Validate() error {
	if !ValidConcurrency(s.Concurrency) {
		return fmt.Errorf("concurrency must be between 1 and %d", MaxConcurrency)
	}
	if err := ValidateTemplate(s.FolderTemplate); err != nil {
		return err
	}
	if !ValidMinFreeMB(s.MinFreeMB) {
		return fmt.Errorf("minFreeMB must be between 0 and %d", MaxMinFreeMB)
	}
	return nil
}

// Rows returns the settings as stored key/value pairs.
func (s Settings) Rows() map[string]string {
	return map[string]string{
		KeyConcurrency:    strconv.Itoa(s.Concurrency),
		KeyFolderTemplate: s.FolderTemplate,
		KeyMinFreeMB:      strconv.FormatInt(s.MinFreeMB, 10),
	}
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// storedSettings is every download.* setting, with defaults for absent or
// invalid values.
type storedSettings struct {
	Settings
	Paused      bool
	PauseReason PauseReason
}

func loadSettings(ctx context.Context, q queryer) (storedSettings, error) {
	s := storedSettings{Settings: Settings{
		Concurrency:    DefaultConcurrency,
		FolderTemplate: DefaultFolderTemplate,
		MinFreeMB:      DefaultMinFreeMB,
	}}
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN (?, ?, ?, ?, ?)`,
		KeyConcurrency, KeyFolderTemplate, KeyMinFreeMB, KeyPaused, KeyPauseReason)
	if err != nil {
		return s, fmt.Errorf("downloads: read settings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return s, fmt.Errorf("downloads: read settings: %w", err)
		}
		switch k {
		case KeyConcurrency:
			if n, err := strconv.Atoi(v); err == nil && ValidConcurrency(n) {
				s.Concurrency = n
			}
		case KeyFolderTemplate:
			if ValidateTemplate(v) == nil {
				s.FolderTemplate = v
			}
		case KeyMinFreeMB:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && ValidMinFreeMB(n) {
				s.MinFreeMB = n
			}
		case KeyPaused:
			s.Paused = v == "1"
		case KeyPauseReason:
			s.PauseReason = PauseReason(v)
		}
	}
	if err := rows.Err(); err != nil {
		return s, fmt.Errorf("downloads: read settings: %w", err)
	}
	if !s.Paused {
		s.PauseReason = PauseNone
	} else if !validPauseReason(s.PauseReason) {
		s.PauseReason = PauseManual
	}
	return s, nil
}

// LoadSettings reads the download settings, with defaults for absent or
// invalid values.
func LoadSettings(ctx context.Context, db *store.DB) (Settings, error) {
	s, err := loadSettings(ctx, db.Read)
	return s.Settings, err
}

// ReloadSettings reads concurrency and the minimum free space again, after
// PUT /api/settings stored them, and lets a higher concurrency start items at
// once.
func (q *Queue) ReloadSettings(ctx context.Context) error {
	s, err := loadSettings(ctx, q.db.Read)
	if err != nil {
		return err
	}
	q.mu.Lock()
	q.concurrency = s.Concurrency
	q.minFreeMB = s.MinFreeMB
	q.mu.Unlock()
	q.Wake()
	return nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func putSetting(ctx context.Context, x execer, key, value, now string) error {
	_, err := x.ExecContext(ctx, `INSERT INTO settings(key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, value, now)
	return err
}
