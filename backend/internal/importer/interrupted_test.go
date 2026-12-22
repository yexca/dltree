package importer

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/store"
)

// TestImportProcess is not a test: startImportProcess runs it as the other
// process. It imports a workbook, stops in the phase it is told to, says so,
// and goes on when its standard input closes.
func TestImportProcess(t *testing.T) {
	path := os.Getenv("DLTREE_TEST_IMPORT_DB")
	if path == "" {
		t.Skip("run by startImportProcess")
	}
	db, err := store.Open(context.Background(), path, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	opts := fullSync()
	opts.TempDir = os.Getenv("DLTREE_TEST_IMPORT_TEMP")
	stopped := false
	_, err = Run(context.Background(), db, os.Getenv("DLTREE_TEST_IMPORT_FILE"), opts, func(p Progress) {
		if !stopped && string(p.Phase) == os.Getenv("DLTREE_TEST_IMPORT_PHASE") && (p.Done > 0 || p.Phase == PhaseReading) {
			stopped = true
			os.Stdout.WriteString("stopped\n")
			io.Copy(io.Discard, os.Stdin)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

// startImportProcess starts an import of file in another process and returns
// once it is in phase. finish lets it complete; kill ends it at once.
func startImportProcess(t *testing.T, dbPath, tempDir, file string, phase Phase) (finish, kill func()) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestImportProcess$", "-test.v")
	cmd.Env = append(os.Environ(), "DLTREE_TEST_IMPORT_DB="+dbPath, "DLTREE_TEST_IMPORT_TEMP="+tempDir,
		"DLTREE_TEST_IMPORT_FILE="+file, "DLTREE_TEST_IMPORT_PHASE="+string(phase))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })

	var said strings.Builder
	lines := bufio.NewScanner(stdout)
	for lines.Scan() && lines.Text() != "stopped" {
		said.WriteString(lines.Text() + "\n")
	}
	if lines.Text() != "stopped" {
		t.Fatalf("the import process never got to %s:\n%s", phase, said.String())
	}
	finish = func() {
		t.Helper()
		stdin.Close()
		io.Copy(io.Discard, stdout)
		if err := cmd.Wait(); err != nil {
			t.Fatalf("import process: %v", err)
		}
	}
	kill = func() {
		cmd.Process.Kill()
		cmd.Wait()
	}
	return finish, kill
}

func TestImportInAnotherProcess(t *testing.T) {
	file := writeLargeWorkbook(t, 600)
	for _, phase := range []Phase{PhaseReading, PhaseApplying} {
		for _, killed := range []bool{false, true} {
			name := string(phase) + " then finishes"
			if killed {
				name = string(phase) + " then killed"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				path := t.TempDir() + "/dltree.db"
				db, err := store.Open(ctx, path, 2)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				opts := fullSync()
				opts.TempDir = filepath.Join(t.TempDir(), "cache")
				tempDirs := func() int {
					t.Helper()
					entries, err := os.ReadDir(opts.TempDir)
					if err != nil {
						t.Fatal(err)
					}
					return len(entries)
				}
				finish, kill := startImportProcess(t, path, opts.TempDir, file, phase)

				// Alive: nothing marks it, takes its files, or waits for it.
				start := time.Now()
				if n, err := RecoverInterrupted(ctx, db, opts.TempDir); err != nil || n != 0 {
					t.Fatalf("recover during a live import = %d, %v", n, err)
				}
				if _, err := Run(ctx, db, file, opts, nil); !errors.Is(err, ErrImportRunning) {
					t.Fatalf("second import = %v, want ErrImportRunning", err)
				}
				if took := time.Since(start); took > 5*time.Second {
					t.Fatalf("waited %s for the live import", took)
				}
				if n := countRows(t, db, `SELECT COUNT(*) FROM imports WHERE status = 'running'`); n != 1 {
					t.Fatalf("%d running rows, want 1", n)
				}
				if n := tempDirs(); n != 1 {
					t.Fatalf("%d temporary directories during a live import, want 1", n)
				}

				if !killed {
					finish()
					assertImportRow(t, db, 1, "completed", "")
				} else {
					kill()
					// The next import does not need the server to restart.
					mustImport(t, db, file, opts)
					assertImportRow(t, db, 1, "failed", "interrupted")
				}
				if n := tempDirs(); n != 0 {
					t.Fatalf("%d temporary directories left", n)
				}
			})
		}
	}
}

func TestRecoverInterrupted(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.Write.Exec(`INSERT INTO imports(source_kind, source_name, trigger, full_sync, status, started_at)
		VALUES ('xlsx', 'other.xlsx', 'cli', 1, 'running', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, 0} {
		if n, err := RecoverInterrupted(context.Background(), db, ""); err != nil || n != want {
			t.Fatalf("recover = %d, %v; want %d", n, err, want)
		}
	}
	assertImportRow(t, db, 1, "failed", "interrupted")
}

// The lock rules this out; an import whose row was ended all the same must
// not commit behind a revision that may exist by then.
func TestImportMarkedInterruptedCommitsNothing(t *testing.T) {
	db := openTestDB(t)
	res, err := Run(context.Background(), db, writeWorkbook(t, []testRow{work("RJ01000001")}), fullSync(), func(p Progress) {
		if p.Phase == PhaseReading {
			if _, err := db.Write.Exec(`UPDATE imports SET status = 'failed', error_code = 'interrupted', finished_at = started_at`); err != nil {
				t.Error(err)
			}
		}
	})
	if err != nil || res.Status != "failed" {
		t.Fatalf("run: %v %+v", err, res)
	}
	assertImportRow(t, db, res.ImportID, "failed", "interrupted")
	if n := countRows(t, db, `SELECT COUNT(*) FROM works`); n != 0 {
		t.Fatalf("%d works stored", n)
	}
}
