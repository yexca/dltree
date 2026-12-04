package store

import (
	"context"
	"path/filepath"
	"testing"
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
