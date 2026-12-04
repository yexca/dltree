package mega

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/httpx"
)

// fake is a Client wired to the fake commands in testdata/fakemega.
type fake struct {
	*Client
	dir   string // command directory
	state string // FAKE_MEGA_STATE
}

// newFake copies the fake commands (all, or only those named) into a
// temporary command directory. Tests that use it cannot run in parallel:
// the fake reads its settings from the environment. The fakes are shell
// scripts, so the tests that use them are skipped on Windows and run on
// Linux and macOS.
func newFake(t *testing.T, commands ...string) *fake {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake MEGAcmd commands are shell scripts")
	}
	fixtures, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir, state := t.TempDir(), t.TempDir()
	if len(commands) == 0 {
		commands = []string{"whoami", "login", "logout", "df", "version", "get"}
	}
	copyExec(t, filepath.Join(fixtures, "fakemega", "fake.sh"), filepath.Join(dir, "fake.sh"))
	for _, c := range commands {
		copyExec(t, filepath.Join(fixtures, "fakemega", "mega-"+c), filepath.Join(dir, "mega-"+c))
	}
	t.Setenv("FAKE_MEGA_FIXTURES", fixtures)
	t.Setenv("FAKE_MEGA_STATE", state)
	t.Setenv("FAKE_MEGA_MODE", "")
	return &fake{Client: NewClient(Config{CommandDir: dir, Timeout: 10 * time.Second}), dir: dir, state: state}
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

// calls counts how often mega-<name> ran.
func (f *fake) calls(t *testing.T, name string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.state, "calls"))
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		if line == name {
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

func wantAPIError(t *testing.T, err error, status int, code string) *httpx.Error {
	t.Helper()
	var he *httpx.Error
	if !errors.As(err, &he) {
		t.Fatalf("err = %v, want *httpx.Error %s", err, code)
	}
	if he.Status != status || he.Code != code {
		t.Fatalf("err = %d %s (%q), want %d %s", he.Status, he.Code, he.Message, status, code)
	}
	return he
}

func TestStatusSignedOut(t *testing.T) {
	f := newFake(t)
	s, err := f.Status(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Installed || s.LoggedIn || s.Email != nil || s.Storage != nil || s.Message != nil {
		t.Fatalf("status = %+v", s)
	}
	if s.Version == nil || *s.Version != "2.7.1" {
		t.Fatalf("version = %v", s.Version)
	}
	if s.Commands.Login == nil || *s.Commands.Login != filepath.Join(f.dir, "mega-login") {
		t.Fatalf("commands.login = %v", s.Commands.Login)
	}
	if _, err := time.Parse(time.RFC3339, s.CheckedAt); err != nil {
		t.Fatalf("checkedAt = %q", s.CheckedAt)
	}
	if f.calls(t, "df") != 0 {
		t.Fatal("df ran while signed out")
	}
}

func TestStatusSignedIn(t *testing.T) {
	f := newFake(t)
	f.signIn(t, "user@example.com")
	s, err := f.Status(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !s.LoggedIn || s.Email == nil || *s.Email != "user@example.com" {
		t.Fatalf("status = %+v", s)
	}
	if s.Storage == nil || *s.Storage != (Storage{UsedBytes: 1074790400, TotalBytes: 21474836480}) {
		t.Fatalf("storage = %+v", s.Storage)
	}
}

func TestStatusCache(t *testing.T) {
	f := newFake(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.st.now = func() time.Time { return now }
	ctx := context.Background()

	for range 3 {
		if _, err := f.Status(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.calls(t, "whoami"); n != 1 {
		t.Fatalf("whoami ran %d times within the TTL, want 1", n)
	}
	if _, err := f.Status(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := f.calls(t, "whoami"); n != 2 {
		t.Fatalf("refresh: whoami ran %d times, want 2", n)
	}
	now = now.Add(statusTTL)
	if _, err := f.Status(ctx, false); err != nil {
		t.Fatal(err)
	}
	if n := f.calls(t, "whoami"); n != 3 {
		t.Fatalf("after the TTL: whoami ran %d times, want 3", n)
	}
	if n := f.calls(t, "version"); n != 1 {
		t.Fatalf("version ran %d times, want 1 (remembered)", n)
	}
}

func TestMissingMEGAcmd(t *testing.T) {
	c := NewClient(Config{CommandDir: t.TempDir()})
	ctx := context.Background()
	s, err := c.Status(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if s.Installed || s.LoggedIn || s.Version != nil || s.Commands != (Commands{}) {
		t.Fatalf("status = %+v", s)
	}
	if s.Message == nil || *s.Message != "MEGAcmd is not installed." {
		t.Fatalf("message = %v", s.Message)
	}
	_, err = c.Login(ctx, LoginRequest{Email: "user@example.com", Password: "pw"})
	wantAPIError(t, err, http.StatusServiceUnavailable, "mega_unavailable")
	_, err = c.Logout(ctx)
	wantAPIError(t, err, http.StatusServiceUnavailable, "mega_unavailable")
}

func TestMissingFromPATH(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	s, err := NewClient(Config{}).Status(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if s.Installed || s.Commands.Whoami != nil {
		t.Fatalf("status = %+v", s)
	}
}

func TestResolveFromPATH(t *testing.T) {
	f := newFake(t)
	t.Setenv("PATH", f.dir)
	s, err := NewClient(Config{}).Status(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Installed || s.Commands.Get == nil || *s.Commands.Get != filepath.Join(f.dir, "mega-get") {
		t.Fatalf("status = %+v", s)
	}
}

func TestPartialInstall(t *testing.T) {
	f := newFake(t, "whoami", "version")
	s, err := f.Status(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if s.Installed || s.Commands.Whoami == nil || s.Commands.Login != nil || s.Version == nil {
		t.Fatalf("status = %+v", s)
	}
}

func TestLoginSuccess(t *testing.T) {
	f := newFake(t)
	ctx := context.Background()
	if _, err := f.Status(ctx, false); err != nil { // fill the cache
		t.Fatal(err)
	}
	// A password with shell syntax and a leading dash reaches mega-login as
	// one argument after "--".
	pw := `-x; touch pwned $(id) 'q' \ z`
	s, err := f.Login(ctx, LoginRequest{Email: " user@example.com ", Password: pw})
	if err != nil {
		t.Fatal(err)
	}
	if !s.LoggedIn || *s.Email != "user@example.com" || s.Storage == nil {
		t.Fatalf("status = %+v (the cache must not survive a login)", s)
	}
	got := f.argv(t, "login")
	want := []string{"--", "user@example.com", pw}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("mega-login args = %q, want %q", got, want)
	}
	if _, err := os.Stat("pwned"); err == nil {
		t.Fatal("the password ran through a shell")
	}
}

func TestLoginWrongCredentials(t *testing.T) {
	f := newFake(t)
	_, err := f.Login(context.Background(), LoginRequest{Email: "nobody@example.com", Password: "wrongpassword"})
	he := wantAPIError(t, err, http.StatusBadRequest, "mega_login_failed")
	if he.Message != "Login failed: invalid email or password" {
		t.Fatalf("message = %q", he.Message)
	}
}

func TestLoginUnconfirmed(t *testing.T) {
	f := newFake(t)
	_, err := f.Login(context.Background(), LoginRequest{Email: "user@example.com", Password: "unconfirmed-pw"})
	he := wantAPIError(t, err, http.StatusBadRequest, "mega_login_failed")
	if !strings.Contains(he.Message, "unconfirmed account") {
		t.Fatalf("message = %q", he.Message)
	}
}

func TestLogin2FA(t *testing.T) {
	f := newFake(t)
	ctx := context.Background()
	req := LoginRequest{Email: "user@example.com", Password: "mfa-password"}

	_, err := f.Login(ctx, req)
	wantAPIError(t, err, http.StatusBadRequest, "mega_2fa_required")

	empty := "  "
	req.AuthCode = &empty
	_, err = f.Login(ctx, req)
	wantAPIError(t, err, http.StatusBadRequest, "mega_2fa_required")

	bad := "654321"
	req.AuthCode = &bad
	_, err = f.Login(ctx, req)
	he := wantAPIError(t, err, http.StatusBadRequest, "mega_login_failed")
	if he.Message != "Login failed: incorrect authentication" {
		t.Fatalf("message = %q", he.Message)
	}
	if got := f.argv(t, "login"); got[0] != "--auth-code=654321" || got[1] != "--" {
		t.Fatalf("mega-login args = %q", got)
	}

	good := "123456"
	req.AuthCode = &good
	s, err := f.Login(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !s.LoggedIn {
		t.Fatalf("status = %+v", s)
	}
}

func TestLoginAlreadyLoggedIn(t *testing.T) {
	f := newFake(t)
	f.signIn(t, "user@example.com")
	_, err := f.Login(context.Background(), LoginRequest{Email: "other@example.com", Password: "pw"})
	wantAPIError(t, err, http.StatusConflict, "mega_already_logged_in")
}

func TestLoginValidation(t *testing.T) {
	f := newFake(t)
	code := func(s string) *string { return &s }
	for _, req := range []LoginRequest{
		{Password: "pw"},
		{Email: "user@example.com"},
		{Email: "   ", Password: "pw"},
		{Email: "not-an-email", Password: "pw"},
		{Email: "user@example.com", Password: "line\nbreak"},
		{Email: `"user"@example.com`, Password: "pw"},
		{Email: "user@example.com", Password: `"quoted`},
		{Email: "user@example.com", Password: "'quoted"},
		{Email: "user@example.com", Password: `two "words`},
		{Email: "user@example.com", Password: "pw", AuthCode: code("12ab56")},
		{Email: "user@example.com", Password: "pw", AuthCode: code("1234567")},
	} {
		_, err := f.Login(context.Background(), req)
		wantAPIError(t, err, http.StatusBadRequest, "invalid_request")
	}
	if n := f.calls(t, "login"); n != 0 {
		t.Fatalf("mega-login ran %d times for invalid requests", n)
	}
}

func TestLoginTimeout(t *testing.T) {
	f := newFake(t)
	f.cfg.Timeout = 300 * time.Millisecond
	t.Setenv("FAKE_MEGA_MODE", "slow")
	start := time.Now()
	_, err := f.Login(context.Background(), LoginRequest{Email: "user@example.com", Password: "pw"})
	he := wantAPIError(t, err, http.StatusGatewayTimeout, "mega_timeout")
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("timed-out login took %s", d)
	}
	if strings.Contains(he.Message, "/") {
		t.Fatalf("message = %q", he.Message)
	}

	// Status reports a timeout instead of failing.
	s, err := f.Status(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if s.Message == nil || !strings.Contains(*s.Message, "did not answer") || s.LoggedIn {
		t.Fatalf("status = %+v", s)
	}
}

func TestServerDown(t *testing.T) {
	f := newFake(t)
	t.Setenv("FAKE_MEGA_MODE", "server-down")
	ctx := context.Background()
	_, err := f.Login(ctx, LoginRequest{Email: "user@example.com", Password: "pw"})
	wantAPIError(t, err, http.StatusServiceUnavailable, "mega_unavailable")
	_, err = f.Logout(ctx)
	wantAPIError(t, err, http.StatusServiceUnavailable, "mega_unavailable")
	s, err := f.Status(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Installed || s.LoggedIn || s.Message == nil || *s.Message != msgServerDown {
		t.Fatalf("status = %+v", s)
	}
}

func TestPasswordRedaction(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	f := newFake(t)
	const pw = "echo-secret-Pa55"
	_, err := f.Login(context.Background(), LoginRequest{Email: "user@example.com", Password: pw})
	he := wantAPIError(t, err, http.StatusBadRequest, "mega_login_failed")
	if strings.Contains(he.Message, pw) || !strings.Contains(he.Message, "[redacted]") {
		t.Fatalf("message = %q", he.Message)
	}
	if !strings.Contains(logs.String(), "mega-login") {
		t.Fatalf("no command log: %q", logs.String())
	}
	if strings.Contains(logs.String(), pw) {
		t.Fatalf("the password reached the log: %q", logs.String())
	}
}

func TestLogout(t *testing.T) {
	f := newFake(t)
	f.signIn(t, "user@example.com")
	ctx := context.Background()
	if s, err := f.Status(ctx, false); err != nil || !s.LoggedIn {
		t.Fatalf("status = %+v, %v", s, err)
	}
	s, err := f.Logout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.LoggedIn || s.Email != nil || s.Storage != nil || s.Message != nil {
		t.Fatalf("status after logout = %+v", s)
	}
	// Signed out already: MEGAcmd still answers "Logging out..." with exit 0.
	if s, err = f.Logout(ctx); err != nil || s.LoggedIn {
		t.Fatalf("second logout = %+v, %v", s, err)
	}
}

func TestLoginWaitsForContext(t *testing.T) {
	f := newFake(t)
	f.st.op <- struct{}{} // another login or logout is running
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := f.Login(ctx, LoginRequest{Email: "user@example.com", Password: "pw"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the context's", err)
	}
	if _, err := f.Logout(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("logout err = %v", err)
	}
	if n := f.calls(t, "login") + f.calls(t, "logout"); n != 0 {
		t.Fatalf("%d commands ran while another operation held the lock", n)
	}
}

func TestRunCapsAndDecodesOutput(t *testing.T) {
	f := newFake(t)
	t.Setenv("FAKE_MEGA_MODE", "flood")
	res, err := f.run(context.Background(), "version")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Stdout, "aaaa") || len(res.Stdout) != outputCap {
		t.Fatalf("stdout has %d bytes, want %d", len(res.Stdout), outputCap)
	}

	var b cappedBuffer
	_, _ = io.WriteString(&b, "ok \xff\xfe end")
	if got := b.String(); got != "ok � end" {
		t.Fatalf("decoded %q", got)
	}
}
