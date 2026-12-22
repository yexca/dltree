// Package store opens the SQLite database and applies the embedded migrations.
//
// SQLite allows one writer at a time, so DB keeps two pools: Write holds a
// single connection that starts every transaction with BEGIN IMMEDIATE, and
// Read is a query-only pool. In WAL mode readers keep a consistent snapshot
// while a long import writes.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/dltree/backend/migrations"

	"modernc.org/sqlite" // registers the "sqlite" driver
	sqlite3 "modernc.org/sqlite/lib"
)

// DB is the opened database.
type DB struct {
	// Write is the only pool that may change data. One connection;
	// transactions begin IMMEDIATE.
	Write *sql.DB
	// Read is a query-only pool for every read.
	Read *sql.DB

	path string
}

const (
	writePragmas = "_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	readPragmas  = "_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=query_only(1)"
)

func sqliteDSN(path, rawQuery string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	uriPath := filepath.ToSlash(abs)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	return (&url.URL{Scheme: "file", Path: uriPath, RawQuery: rawQuery}).String(), nil
}

// Open opens (creating if needed) the database at path, applies pending
// migrations, and returns both pools.
func Open(ctx context.Context, path string, readConns int) (*DB, error) {
	if path == "" {
		return nil, errors.New("store: empty database path")
	}
	if readConns < 1 {
		readConns = 1
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("store: create database directory: %w", err)
		}
	}

	writeDSN, err := sqliteDSN(path, writePragmas)
	if err != nil {
		return nil, fmt.Errorf("store: resolve database path: %w", err)
	}
	write, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("store: open writer: %w", err)
	}
	write.SetMaxOpenConns(1)
	write.SetMaxIdleConns(1)
	write.SetConnMaxLifetime(0)
	if err := write.PingContext(ctx); err != nil {
		write.Close()
		return nil, fmt.Errorf("store: open writer: %w", err)
	}
	if err := migrate(ctx, write); err != nil {
		write.Close()
		return nil, err
	}

	readDSN, err := sqliteDSN(path, readPragmas)
	if err != nil {
		write.Close()
		return nil, fmt.Errorf("store: resolve database path: %w", err)
	}
	read, err := sql.Open("sqlite", readDSN)
	if err != nil {
		write.Close()
		return nil, fmt.Errorf("store: open reader: %w", err)
	}
	read.SetMaxOpenConns(readConns)
	read.SetMaxIdleConns(readConns)
	if err := read.PingContext(ctx); err != nil {
		write.Close()
		read.Close()
		return nil, fmt.Errorf("store: open reader: %w", err)
	}
	return &DB{Write: write, Read: read, path: path}, nil
}

// Close closes both pools.
func (db *DB) Close() error {
	return errors.Join(db.Read.Close(), db.Write.Close())
}

// busyRetry is the wait between BeginWrite's attempts, after the busy timeout
// each attempt already waited.
const busyRetry = 100 * time.Millisecond

// BeginWrite begins a write transaction, waiting for the writer until ctx
// ends. A writer in this process holds the pool's one connection, so BeginTx
// waits for it; one in another process (a CLI import) makes BeginTx give up
// with SQLITE_BUSY after the busy timeout, and BeginWrite tries again.
func (db *DB) BeginWrite(ctx context.Context) (*sql.Tx, error) {
	for {
		tx, err := db.Write.BeginTx(ctx, nil)
		if err == nil || !isBusy(err) {
			return tx, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(busyRetry):
		}
	}
}

// TryLock takes the exclusive lock called name and returns the function that
// releases it, or ok false when it is held, here or in another process. It
// never waits.
//
// The lock is SQLite's own file lock, held by a transaction on an empty
// database beside the real one (<database>-<name>). The operating system
// drops it when the process that holds it ends, however it ends, so a lock
// that is held always has a live holder. It works wherever the database
// itself does.
func (db *DB) TryLock(ctx context.Context, name string) (unlock func(), ok bool, err error) {
	// The journal stays in memory: BEGIN EXCLUSIVE on an empty database
	// starts one.
	dsn, err := sqliteDSN(db.path+"-"+name, "_pragma=busy_timeout(0)&_pragma=journal_mode(MEMORY)")
	if err != nil {
		return nil, false, fmt.Errorf("store: resolve lock path: %w", err)
	}
	pool, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false, fmt.Errorf("store: open lock: %w", err)
	}
	conn, err := pool.Conn(ctx)
	if err == nil {
		if _, err = conn.ExecContext(ctx, `BEGIN EXCLUSIVE`); err == nil {
			return func() { conn.Close(); pool.Close() }, true, nil
		}
		conn.Close()
	}
	pool.Close()
	if isBusy(err) {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("store: take lock: %w", err)
}

// isBusy reports whether err is SQLITE_BUSY or one of its extended codes.
func isBusy(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff == sqlite3.SQLITE_BUSY
}

// Now returns the current time in the stored text form.
func Now() string { return Timestamp(time.Now()) }

// Timestamp formats t as RFC 3339 UTC with second precision, the form every
// time column uses.
func Timestamp(t time.Time) string { return t.UTC().Truncate(time.Second).Format(time.RFC3339) }

// StringPtr returns a nullable column as a JSON-ready pointer: nil for NULL.
func StringPtr(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

// Int64Ptr returns a nullable column as a JSON-ready pointer: nil for NULL.
func Int64Ptr(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	return &n.Int64
}

// ParseTimestamp parses a stored time column.
func ParseTimestamp(s string) (time.Time, error) { return time.Parse(time.RFC3339, s) }

type migration struct {
	version int
	name    string
	sql     string
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return nil, fmt.Errorf("store: read migrations: %w", err)
	}
	var out []migration
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(name, "_")
		if !ok {
			return nil, fmt.Errorf("store: migration %q has no version prefix", name)
		}
		version, err := strconv.Atoi(prefix)
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("store: migration %q has a bad version", name)
		}
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return nil, fmt.Errorf("store: read migration %q: %w", name, err)
		}
		out = append(out, migration{version: version, name: name, sql: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i := 1; i < len(out); i++ {
		if out[i].version == out[i-1].version {
			return nil, fmt.Errorf("store: duplicate migration version %d", out[i].version)
		}
	}
	return out, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	all, err := loadMigrations()
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("store: create schema_migrations: %w", err)
	}
	applied := map[int]bool{}
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("store: read schema_migrations: %w", err)
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return fmt.Errorf("store: read schema_migrations: %w", err)
		}
		applied[v] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("store: read schema_migrations: %w", err)
	}
	latest := 0
	for _, m := range all {
		latest = max(latest, m.version)
	}
	for v := range applied {
		if v > latest {
			return fmt.Errorf("store: database schema version %d is newer than this build (%d)", v, latest)
		}
	}
	for _, m := range all {
		if applied[m.version] {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("store: begin migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: apply migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, ?)`,
			m.version, m.name, Now()); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: record migration %s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: commit migration %s: %w", m.name, err)
		}
	}
	return nil
}
