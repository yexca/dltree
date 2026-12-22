package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/yexca/dltree/backend/internal/config"
	"github.com/yexca/dltree/backend/internal/importer"
	"github.com/yexca/dltree/backend/internal/store"
)

const importUsage = `Usage: dltree import [--no-full-sync] [--allow-large-removal] FILE

Imports a DL tree workbook (.xlsx) or a legacy DLTreeDownloader database.

Flags:
  --no-full-sync          Keep works the file does not list (default: remove them)
  --allow-large-removal   Skip the large-removal guard
`

// runImport implements "dltree import". Exit codes: 0 completed, 1 failed,
// 2 usage error.
func runImport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	noFullSync := fs.Bool("no-full-sync", false, "")
	allowLarge := fs.Bool("allow-large-removal", false, "")

	// Accept flags before and after FILE.
	var files []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(stdout, importUsage)
				return 0
			}
			fmt.Fprintf(stderr, "dltree import: %v\n\n%s", err, importUsage)
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		files = append(files, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(files) != 1 {
		fmt.Fprintf(stderr, "dltree import: expected exactly one FILE\n\n%s", importUsage)
		return 2
	}
	file := files[0]

	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintf(stderr, "dltree import: %v\n", err)
		return 1
	}
	db, err := store.Open(ctx, cfg.DBPath, 1)
	if err != nil {
		fmt.Fprintf(stderr, "dltree import: %v\n", err)
		return 1
	}
	defer db.Close()
	if _, err := importer.LoadVoiceActorCredits(cfg.VoiceActorCreditsPath()); err != nil {
		fmt.Fprintf(stderr, "dltree import: %v\n", err)
		return 1
	}
	// A row left running by a killed import would hold back the re-split.
	if _, err := importer.RecoverInterrupted(ctx, db, cfg.CacheDir); err != nil {
		fmt.Fprintf(stderr, "dltree import: %v\n", err)
		return 1
	}
	if _, err := importer.ResplitVoiceActors(ctx, db); err != nil {
		fmt.Fprintf(stderr, "dltree import: %v\n", err)
		return 1
	}

	opts := importer.Options{
		SourceName:        filepath.Base(file),
		Trigger:           importer.TriggerCLI,
		FullSync:          !*noFullSync,
		AllowLargeRemoval: *allowLarge,
		TempDir:           cfg.CacheDir,
	}
	res, err := importer.Run(ctx, db, file, opts, func(p importer.Progress) {
		if p.Total > 0 {
			fmt.Fprintf(stderr, "import %d: %s %d/%d\n", p.ImportID, p.Phase, p.Done, p.Total)
		} else {
			fmt.Fprintf(stderr, "import %d: %s %d\n", p.ImportID, p.Phase, p.Done)
		}
	})
	switch {
	case errors.Is(err, importer.ErrUnsupportedFile):
		fmt.Fprintln(stderr, "dltree import: the file is neither an .xlsx workbook nor a legacy SQLite database")
		return 1
	case errors.Is(err, importer.ErrImportRunning):
		fmt.Fprintln(stderr, "dltree import: another import is running")
		return 1
	case err != nil:
		fmt.Fprintf(stderr, "dltree import: %v\n", err)
		return 1
	}
	printImportSummary(stdout, res)
	if res.Status != "completed" {
		return 1
	}
	return 0
}

func printImportSummary(w io.Writer, res importer.Result) {
	if res.Status != "completed" {
		fmt.Fprintf(w, "import %d failed: %s: %s\n", res.ImportID, res.ErrorCode, res.Message)
		return
	}
	s := res.Stats
	fmt.Fprintf(w, "import %d completed\n", res.ImportID)
	for _, line := range []struct {
		name string
		n    int
	}{
		{"rows", s.TotalRows},
		{"inserted", s.Inserted},
		{"updated", s.Updated},
		{"unchanged", s.Unchanged},
		{"restored", s.Restored},
		{"removed", s.Removed},
		{"link sets changed", s.LinkSetsChanged},
		{"row errors", s.Errors},
		{"index changes", s.IndexChanged},
	} {
		fmt.Fprintf(w, "  %-18s %d\n", line.name+":", line.n)
	}
}
