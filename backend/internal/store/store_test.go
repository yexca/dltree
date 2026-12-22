package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenAppliesMigrationsOnceAndReadPoolIsQueryOnly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dltree.db")

	db, err := Open(ctx, path, 2)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	var count int
	if err := db.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if count == 0 {
		t.Fatal("no migrations recorded")
	}
	if _, err := db.Read.ExecContext(ctx, `INSERT INTO settings(key, value, updated_at) VALUES ('k', 'v', 't')`); err == nil {
		t.Fatal("read pool accepted a write")
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	db, err = Open(ctx, path, 1)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db.Close()
	var again int
	if err := db.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&again); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if again != count {
		t.Fatalf("migrations applied twice: %d then %d", count, again)
	}
}

// A CLI import writes from another process: a second DB on the same file.
func TestBeginWriteWaitsForAnotherProcess(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dltree.db")
	db, err := Open(ctx, path, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	other, err := Open(ctx, path, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := db.Write.Exec(`PRAGMA busy_timeout = 10`); err != nil {
		t.Fatal(err)
	}
	held, err := other.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback()

	if _, err := db.Write.BeginTx(ctx, nil); !isBusy(err) {
		t.Fatalf("BeginTx past the busy timeout = %v, want SQLITE_BUSY", err)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := db.BeginWrite(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("BeginWrite past its deadline = %v", err)
	}

	release := time.AfterFunc(200*time.Millisecond, func() { held.Rollback() })
	defer release.Stop()
	tx, err := db.BeginWrite(ctx)
	if err != nil {
		t.Fatalf("BeginWrite after the other writer ended = %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
}
