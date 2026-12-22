package mega

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fake is a Client wired to a copy of testdata/fake-megacmd, the one fake
// MEGAcmd every test here uses (its README lists what it does).
type fake struct {
	*Client
	dir   string // command directory
	state string // FAKE_MEGACMD_STATE
}

// needCommands skips a test on native Windows, where no mega-* command runs
// and none is looked up; exec_windows_test.go proves that.
func needCommands(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("no mega-* command runs on native Windows")
	}
}

// newFake copies mega-exec and the fake commands (all, or only the mega-*
// named, as in "whoami") into a temporary command directory, with the
// executable bit whatever the checkout did to it. Tests that use it cannot
// run in parallel: the fake reads its settings from the environment. They
// are skipped on Windows and run on Linux and macOS.
func newFake(t *testing.T, commands ...string) *fake {
	t.Helper()
	needCommands(t)
	src := filepath.Join("testdata", "fake-megacmd")
	if len(commands) == 0 {
		entries, err := os.ReadDir(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if name, ok := strings.CutPrefix(e.Name(), "mega-"); ok && name != "exec" {
				commands = append(commands, name)
			}
		}
	}
	dir, state := t.TempDir(), t.TempDir()
	copyExec(t, filepath.Join(src, "mega-exec"), filepath.Join(dir, "mega-exec"))
	for _, c := range commands {
		copyExec(t, filepath.Join(src, "mega-"+c), filepath.Join(dir, "mega-"+c))
	}
	t.Setenv("FAKE_MEGACMD_STATE", state)
	t.Setenv("FAKE_MEGACMD_MODE", "")
	f := &fake{Client: NewClient(Config{CommandDir: dir, Timeout: 10 * time.Second}), dir: dir, state: state}
	t.Cleanup(func() {
		// Leave no fake transfer running behind the test.
		_ = f.CancelAllDownloads(context.Background())
	})
	return f
}

func copyExec(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o755); err != nil {
		t.Fatal(err)
	}
}

func (f *fake) signIn(t *testing.T, email string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.state, "session"), []byte(email), 0o600); err != nil {
		t.Fatal(err)
	}
}

// calls returns the fake's command lines ("get -- <url> <dir>", ...).
func (f *fake) calls(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.state, "calls"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// count counts how often mega-<name> ran.
func (f *fake) count(t *testing.T, name string) int {
	t.Helper()
	n := 0
	for _, line := range f.calls(t) {
		if line == name || strings.HasPrefix(line, name+" ") {
			n++
		}
	}
	return n
}

// argv returns the arguments of the last mega-<name> call.
func (f *fake) argv(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.state, "argv-"+name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}
