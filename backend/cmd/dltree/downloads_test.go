package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMegaGetResolves(t *testing.T) {
	dir := t.TempDir()
	check := megaGetResolves(dir)
	if err := check(); err == nil {
		t.Fatal("a missing mega-get resolved")
	}
	path := filepath.Join(dir, "mega-get")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := check(); err == nil {
			t.Fatal("a mega-get without the executable bit resolved")
		}
	}
	os.Chmod(path, 0o755)
	if runtime.GOOS != "windows" {
		if err := check(); err != nil {
			t.Fatalf("mega-get = %v", err)
		}
	}
	os.Remove(path)
	os.Mkdir(path, 0o755)
	if err := check(); err == nil {
		t.Fatal("a directory named mega-get resolved")
	}
}
