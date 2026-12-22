package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/works"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

func TestServeStartsAndStops(t *testing.T) {
	dir := t.TempDir()
	addr := freeAddr(t)
	cacheDir := filepath.Join(dir, "cache")
	os.MkdirAll(filepath.Join(cacheDir, "uploads"), 0o750)
	leftover := filepath.Join(cacheDir, "uploads", "upload-123")
	os.WriteFile(leftover, []byte("PK\x03\x04"), 0o600)
	leftoverDir := filepath.Join(cacheDir, "dltree-import-123")
	os.MkdirAll(leftoverDir, 0o700)
	os.WriteFile(filepath.Join(leftoverDir, "excelize-1"), []byte("<worksheet>"), 0o600)
	workbook := filepath.Join(cacheDir, "example-workbook.xlsx") // for the CLI
	os.WriteFile(workbook, []byte("PK\x03\x04"), 0o600)

	t.Setenv("DLTREE_HTTP_ADDR", addr)
	t.Setenv("DLTREE_CONFIG_DIR", filepath.Join(dir, "config"))
	t.Setenv("DLTREE_CACHE_DIR", cacheDir)
	t.Setenv("DLTREE_DOWNLOADS_DIR", filepath.Join(dir, "downloads"))
	t.Setenv("DLTREE_STATIC_DIR", "")
	t.Setenv("DLTREE_ADMIN_PASSWORD", "example-password")

	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runServe(ctx, nil, &stdout, &stderr) }()

	base := "http://" + addr
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get(base + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("server never became healthy: %v\n%s", err, stdout.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatal("leftover upload not deleted at startup")
	}
	if _, err := os.Stat(leftoverDir); !os.IsNotExist(err) {
		t.Fatal("leftover import files not deleted at startup")
	}
	if _, err := os.Stat(workbook); err != nil {
		t.Fatalf("startup deleted another file in the cache directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "config", "dltree.db")); err != nil {
		t.Fatalf("database not created: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "downloads")); err != nil || !fi.IsDir() {
		t.Fatalf("downloads directory not created: %v", err)
	}
	resp, err := http.Get(base + "/api/session")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), `"authRequired":true`) {
		t.Fatalf("session = %s", body)
	}
	resp, err = http.Get(base + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("overview without a session = %d", resp.StatusCode)
	}

	start := time.Now()
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit code %d\n%s%s", code, stdout.String(), stderr.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("serve did not stop within 20 seconds")
	}
	t.Logf("stopped in %v", time.Since(start).Round(time.Millisecond))
	if strings.Contains(stdout.String(), "example-password") {
		t.Fatal("log leaks the admin password")
	}
}

// A killed "dltree import" must not block imports until the server restarts.
func TestSweepImportsEndsDeadImports(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "dltree.db"), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Write.Exec(`INSERT INTO imports(source_kind, source_name, trigger, full_sync, status, started_at)
		VALUES ('xlsx', 'Example workbook.xlsx', 'cli', 1, 'running', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); sweepImports(ctx, db, t.TempDir(), time.Millisecond) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		running, err := works.ImportRunning(context.Background(), db)
		if err != nil {
			t.Fatal(err)
		}
		if !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the dead import is still running")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestServeRejectsArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runServe(context.Background(), []string{"--port", "1"}, &out, &errOut); code != 2 {
		t.Fatalf("exit code = %d", code)
	}
}
