// Package importer reads DL tree workbooks and legacy DLTreeDownloader-SQLite
// databases and syncs the works table to them. docs/design/data-model.md is
// the specification.
//
// The exported names in this file are the contract other packages (the job
// runner, the CLI) build against. Keep their signatures; put the
// implementation in other files.
package importer

import (
	"context"
	"errors"

	"github.com/yexca/dltree/backend/internal/store"
)

// ErrImportRunning means another import is running, in this process or
// another; nothing was recorded.
var ErrImportRunning = errors.New("importer: another import is running")

// ErrUnsupportedFile means the file is neither a workbook nor a legacy
// database; nothing was recorded.
var ErrUnsupportedFile = errors.New("importer: unsupported file")

// SourceKind is imports.source_kind.
type SourceKind string

const (
	KindXLSX         SourceKind = "xlsx"
	KindLegacySQLite SourceKind = "legacy_sqlite"
)

// Trigger is imports.trigger.
type Trigger string

const (
	TriggerWeb Trigger = "web"
	TriggerCLI Trigger = "cli"
)

// Options controls one import.
type Options struct {
	// SourceName is the display name stored in imports.source_name: the base
	// name of the original file, never a server path.
	SourceName string
	Trigger    Trigger
	// FullSync removes active works the source does not list.
	FullSync bool
	// AllowLargeRemoval skips the large-removal guard.
	AllowLargeRemoval bool
	// LargeRemovalThresholdPercent overrides the stored setting when above 0.
	LargeRemovalThresholdPercent int
	// TempDir is where the import makes its temporary directory, created when
	// missing; empty means the system's.
	TempDir string
}

// Phase names a step of a running import.
type Phase string

const (
	PhaseReading   Phase = "reading"
	PhaseApplying  Phase = "applying"
	PhaseRemoving  Phase = "removing"
	PhaseFinishing Phase = "finishing"
)

// Progress is reported while an import runs. The callback runs on the import
// goroutine and must return quickly.
type Progress struct {
	ImportID int64
	Phase    Phase
	Done     int
	// Total is the expected row count, or 0 when unknown.
	Total int
}

// Stats are the counts stored on the imports row.
type Stats struct {
	TotalRows       int
	Inserted        int
	Updated         int
	Unchanged       int
	Restored        int
	Removed         int
	LinkSetsChanged int
	Errors          int
	IndexChanged    int
}

// Result describes a recorded import.
type Result struct {
	ImportID int64
	// Status is "completed" or "failed".
	Status string
	// ErrorCode and Message are set when Status is "failed"
	// (imports.error_code, imports.message).
	ErrorCode string
	Message   string
	Stats     Stats
}

// DetectKind sniffs the file's first bytes. It returns ErrUnsupportedFile for
// anything but a ZIP (workbook) or an SQLite database.
func DetectKind(path string) (SourceKind, error) {
	return detectKind(path)
}

// Run imports the file at path.
//
// A non-nil error means nothing was recorded: ErrImportRunning,
// ErrUnsupportedFile, or a database that cannot be reached. Once the imports
// row exists, Run returns a nil error and reports success or failure in
// Result. Canceling ctx rolls the import back and records it as failed with
// error code "canceled".
func Run(ctx context.Context, db *store.DB, path string, opts Options, progress func(Progress)) (Result, error) {
	return run(ctx, db, path, opts, progress)
}

// ResplitVoiceActors brings the stored voice actors in line with the current
// split rule and returns how many listed works changed. Those move to a new
// revision, recorded as an import named "Voice actor cleanup". It writes
// nothing when every work already agrees, so serve and import call it at
// startup, and nothing while an import runs: a later start does it then.
func ResplitVoiceActors(ctx context.Context, db *store.DB) (int, error) {
	return resplitVoiceActors(ctx, db)
}

// RecoverInterrupted marks the imports whose process ended before they did
// failed with error code "interrupted" and returns how many it changed. It
// also deletes the files they left in tempDir (Options.TempDir). An import that
// is still running, in any process, is left alone with its files. serve calls
// it at startup and while it runs, import at startup.
func RecoverInterrupted(ctx context.Context, db *store.DB, tempDir string) (int, error) {
	return recoverInterrupted(ctx, db, tempDir)
}
