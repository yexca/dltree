package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// On native Windows the server starts and answers, runs no mega-* command
// (not even the transfer cancel at startup), and says why MEGA is off.
func TestServeOnNativeWindowsLeavesMEGAcmdAlone(t *testing.T) {
	bin := t.TempDir()
	for _, name := range []string{"whoami", "login", "logout", "df", "version", "get", "transfers"} {
		body := "@echo off\r\necho %* > \"%~dp0ran-mega-" + name + "\"\r\n"
		if err := os.WriteFile(filepath.Join(bin, "mega-"+name+".bat"), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	serveEnv(t, t.TempDir())
	t.Setenv("DLTREE_ADMIN_PASSWORD", "")
	t.Setenv("DLTREE_MEGACMD_DIR", "")
	t.Setenv("PATH", bin)
	base, stop, _ := startServer(t)

	get := func(path string, v any) {
		t.Helper()
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", path, resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			t.Fatal(err)
		}
	}
	const want = "MEGA is not supported on native Windows. Run DLTree in Docker or on Linux."
	var queue struct {
		Available bool
		Message   string
	}
	get("/api/downloads/queue", &queue)
	if queue.Available || queue.Message != want {
		t.Errorf("queue = %+v", queue)
	}
	var mega struct {
		Installed bool
		Message   string
	}
	get("/api/mega/status", &mega)
	if mega.Installed || mega.Message != want {
		t.Errorf("MEGA status = %+v", mega)
	}
	var works struct{ Total int }
	get("/api/works", &works)

	stop()
	ran, err := filepath.Glob(filepath.Join(bin, "ran-*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ran {
		t.Errorf("a command ran and left %s", filepath.Base(p))
	}
}
