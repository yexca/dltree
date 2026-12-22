package mega

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const wantUnsupported = "MEGA is not supported on native Windows. Run DLTree in Docker or on Linux."

// newBatTrap makes the only directory in PATH one that holds every mega-*
// command in the form MEGAcmd has on Windows, a .bat file, each leaving a file
// next to itself when it runs. It moves the test to an empty working directory,
// where a command injected through an argument leaves its output. The real
// MEGAcmd of this computer is out of reach. ran lists both kinds of traces.
func newBatTrap(t *testing.T) (dir string, ran func() []string) {
	t.Helper()
	dir = t.TempDir()
	work := t.TempDir()
	for _, name := range []string{"whoami", "login", "logout", "df", "version", "get", "transfers"} {
		body := "@echo off\r\necho %* > \"%~dp0ran-mega-" + name + "\"\r\n"
		if err := os.WriteFile(filepath.Join(dir, "mega-"+name+".bat"), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Chdir(work)
	return dir, func() []string {
		t.Helper()
		var found []string
		for _, d := range []string{dir, work} {
			entries, err := os.ReadDir(d)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if filepath.Ext(e.Name()) != ".bat" {
					found = append(found, e.Name())
				}
			}
		}
		return found
	}
}

// cmd.exe runs a .bat file and interprets its arguments, so on native Windows
// no mega-* command may run at all: not with a hostile link or password, and
// not with harmless arguments either.
func TestNativeWindowsRunsNoCommand(t *testing.T) {
	ctx := context.Background()
	unavailable := func(t *testing.T, err error) {
		t.Helper()
		if he := wantAPIError(t, err, http.StatusServiceUnavailable, "mega_unavailable"); he.Message != wantUnsupported {
			t.Errorf("message = %q", he.Message)
		}
	}
	tests := []struct {
		name string
		call func(t *testing.T, c *Client)
	}{
		{"status", func(t *testing.T, c *Client) {
			s, err := c.Status(ctx, true)
			if err != nil {
				t.Fatal(err)
			}
			if s.Installed || s.LoggedIn || s.Version != nil || s.Commands != (Commands{}) {
				t.Errorf("status = %+v", s)
			}
			if s.Message == nil || *s.Message != wantUnsupported {
				t.Errorf("message = %v", s.Message)
			}
		}},
		{"login", func(t *testing.T, c *Client) {
			_, err := c.Login(ctx, LoginRequest{Email: "user@example.com", Password: "x&ver>pw.txt"})
			unavailable(t, err)
		}},
		{"logout", func(t *testing.T, c *Client) {
			_, err := c.Logout(ctx)
			unavailable(t, err)
		}},
		{"get", func(t *testing.T, c *Client) {
			res, err := c.Get(ctx, "https://mega.example/file/a#b&ver>owned.txt", t.TempDir())
			if err != nil || res.Problem != GetUnavailable || res.Message != wantUnsupported {
				t.Errorf("Get = %+v, %v", res, err)
			}
		}},
		{"cancel one transfer", func(t *testing.T, c *Client) {
			if err := c.CancelDownloadTo(ctx, t.TempDir()); err == nil || !strings.Contains(err.Error(), wantUnsupported) {
				t.Errorf("err = %v", err)
			}
		}},
		{"cancel all transfers", func(t *testing.T, c *Client) {
			if err := c.CancelAllDownloads(ctx); err == nil || !strings.Contains(err.Error(), wantUnsupported) {
				t.Errorf("err = %v", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, ran := newBatTrap(t)
			defer func() {
				if found := ran(); len(found) > 0 {
					t.Errorf("a command ran and left %v", found)
				}
			}()
			for _, commandDir := range []string{"", dir} {
				tt.call(t, NewClient(Config{CommandDir: commandDir, BeforeLogout: func(context.Context) error {
					t.Error("the queue was paused for a sign-out that cannot happen")
					return nil
				}}))
			}
		})
	}
}
