package mega

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// dlFake is a Client wired to testdata/fake-megacmd, the stateful fake
// MEGAcmd whose transfers outlive their mega-get clients.
type dlFake struct {
	*Client
	state string // FAKE_MEGACMD_STATE
}

// newDownloadFake copies the fake commands into a temporary directory (with
// the executable bit, whatever the checkout did to it). Tests that use it
// cannot run in parallel: the fake reads its settings from the environment.
func newDownloadFake(t *testing.T) *dlFake {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake MEGAcmd commands are shell scripts")
	}
	src := filepath.Join("testdata", "fake-megacmd")
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	dir, state := t.TempDir(), t.TempDir()
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "mega-") {
			copyExec(t, filepath.Join(src, e.Name()), filepath.Join(dir, e.Name()))
		}
	}
	t.Setenv("FAKE_MEGACMD_STATE", state)
	t.Setenv("FAKE_MEGACMD_MODE", "")
	f := &dlFake{Client: NewClient(Config{CommandDir: dir, Timeout: 10 * time.Second}), state: state}
	t.Cleanup(func() {
		// Leave no fake transfer running behind the test.
		_ = f.CancelAllDownloads(context.Background())
	})
	return f
}

// calls returns the fake's command lines ("get -- <url> <dir>", ...).
func (f *dlFake) calls(t *testing.T) []string {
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

// transfers lists the fake server's running download transfers.
func (f *dlFake) transfers(t *testing.T) []transfer {
	t.Helper()
	res, err := f.run(context.Background(), "transfers", transfersArgs...)
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("mega-transfers: %v, exit %d", err, res.ExitCode)
	}
	return parseTransfers(res.Stdout)
}

// leaveRunning starts a slow download into each dir and ends the clients once
// their transfers are listed, leaving the transfers running in the fake
// server, as killed mega-get clients do in MEGAcmd.
func (f *dlFake) leaveRunning(t *testing.T, dirs ...string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, len(dirs))
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		go func() {
			_, err := f.Get(ctx, "https://mega.example/file/size-50000000-slow#keykeykey", dir)
			done <- err
		}()
	}
	waitFor(t, "the transfers", func() bool {
		ts := f.transfers(t)
		for _, dir := range dirs {
			if !hasTransferIn(ts, dir) {
				return false
			}
		}
		return true
	})
	cancel()
	for range dirs {
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("Get after cancel: %v", err)
		}
	}
}

func hasTransferIn(ts []transfer, dir string) bool {
	for _, tr := range ts {
		if strings.HasPrefix(tr.Dest, dir+"/") {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &logs
}

func TestGetDownloads(t *testing.T) {
	f := newDownloadFake(t)
	dir := t.TempDir()
	url := "https://mega.example/file/size-3000000#keykeykey"
	res, err := f.Get(context.Background(), url, dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 || res.Problem != GetOK {
		t.Fatalf("result = %+v", res)
	}
	fi, err := os.Stat(filepath.Join(dir, "size-3000000.bin"))
	if err != nil || fi.Size() != 3000000 {
		t.Fatalf("downloaded file: %v, %v", fi, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("destination holds %d entries, want the file only", len(entries))
	}
	if res.Message != "Download finished: size-3000000.bin" {
		t.Fatalf("message = %q", res.Message)
	}
	calls := f.calls(t)
	if len(calls) != 1 || calls[0] != "get -- "+url+" "+dir {
		t.Fatalf("calls = %q", calls)
	}
	if ts := f.transfers(t); len(ts) != 0 {
		t.Fatalf("transfers left: %+v", ts)
	}
}

func TestGetProblems(t *testing.T) {
	f := newDownloadFake(t)
	cases := []struct {
		url  string
		exit int
		want GetProblem
	}{
		{"https://mega.example/file/gone#keykeykey", 9, GetLinkUnavailable},
		{"https://mega.example/file/badlink#keykeykey", 2, GetLinkUnavailable},
		{"https://mega.example/file/quotanow#keykeykey", 17, GetQuota},
		{"https://mega.example/file/size-3000000-fail#keykeykey", 5, GetFailed},
	}
	for _, c := range cases {
		dir := t.TempDir()
		res, err := f.Get(context.Background(), c.url, dir)
		if err != nil {
			t.Fatal(err)
		}
		if res.ExitCode != c.exit || res.Problem != c.want {
			t.Errorf("%s: %+v, want exit %d %q", c.url, res, c.exit, c.want)
		}
		if res.Message == "" {
			t.Errorf("%s: empty message", c.url)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%s: left %d entries in the destination", c.url, len(entries))
		}
	}

	// Not a link MEGAcmd would take: nothing runs.
	before := len(f.calls(t))
	res, err := f.Get(context.Background(), "/Documents/example.zip", t.TempDir())
	if err != nil || res.Problem != GetLinkUnavailable || res.ExitCode != -1 {
		t.Fatalf("cloud path: %+v, %v", res, err)
	}
	if len(f.calls(t)) != before {
		t.Fatal("a cloud path reached mega-get")
	}

	t.Setenv("FAKE_MEGACMD_MODE", "server-down")
	res, err = f.Get(context.Background(), "https://mega.example/file/size-10#keykeykey", t.TempDir())
	if err != nil || res.Problem != GetUnavailable {
		t.Fatalf("server down: %+v, %v", res, err)
	}
}

func TestGetNotInstalled(t *testing.T) {
	c := NewClient(Config{CommandDir: t.TempDir()})
	res, err := c.Get(context.Background(), "https://mega.example/file/size-10#keykeykey", t.TempDir())
	if err != nil || res.Problem != GetUnavailable || res.Message != "MEGAcmd is not installed." {
		t.Fatalf("Get = %+v, %v", res, err)
	}
}

// A transfer that runs into the quota makes MEGAcmd wait, not exit: Get ends
// the client and cancels the transfer itself.
func TestGetQuotaWaitStopsAndCancels(t *testing.T) {
	f := newDownloadFake(t)
	dir := t.TempDir()
	start := time.Now()
	res, err := f.Get(context.Background(), "https://mega.example/file/size-3000000-quota#keykeykey", dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Problem != GetQuota || !strings.HasPrefix(res.Message, "Transfer quota exceeded.") {
		t.Fatalf("result = %+v", res)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Get took %s", d)
	}
	if ts := f.transfers(t); len(ts) != 0 {
		t.Fatalf("transfer not canceled: %+v", ts)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("partial file left: %v", entries)
	}
	var canceled bool
	for _, c := range f.calls(t) {
		canceled = canceled || strings.HasPrefix(c, "transfers -c ")
	}
	if !canceled {
		t.Fatalf("no mega-transfers -c in %q", f.calls(t))
	}
}

func TestGetContextCancelEndsClient(t *testing.T) {
	f := newDownloadFake(t)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type got struct {
		res GetResult
		err error
	}
	done := make(chan got, 1)
	go func() {
		res, err := f.Get(ctx, "https://mega.example/file/size-50000000-slow#keykeykey", dir)
		done <- got{res, err}
	}()

	// The temporary file grows in the destination as data arrives.
	var tmp string
	waitFor(t, "the partial file", func() bool {
		m, _ := filepath.Glob(filepath.Join(dir, ".getxfer.*.mega"))
		if len(m) == 1 {
			tmp = m[0]
		}
		return tmp != ""
	})
	pid := clientPID(t, f, dir)

	cancel()
	select {
	case g := <-done:
		if !errors.Is(g.err, context.Canceled) {
			t.Fatalf("Get = %+v, %v; want context.Canceled", g.res, g.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Get did not return after cancel")
	}
	// The client (the script and its mega-exec) is gone...
	if !processGone(pid) {
		t.Fatalf("client %d still runs", pid)
	}
	// ...but its transfer runs on in the server, until canceled.
	if !hasTransferIn(f.transfers(t), dir) {
		t.Fatal("the transfer ended with its client")
	}
	if err := f.CancelDownloadTo(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	if hasTransferIn(f.transfers(t), dir) {
		t.Fatal("transfer still listed after CancelDownloadTo")
	}
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial file after cancel: %v", err)
	}
}

// clientPID reads the pid the fake mega-get recorded for its transfer into
// dir.
func clientPID(t *testing.T, f *dlFake, dir string) int {
	t.Helper()
	recs, _ := filepath.Glob(filepath.Join(f.state, "transfers", "*"))
	for _, rec := range recs {
		b, _ := os.ReadFile(filepath.Join(rec, "dest"))
		if strings.TrimSpace(string(b)) != dir {
			continue
		}
		b, err := os.ReadFile(filepath.Join(rec, "client"))
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		return pid
	}
	t.Fatalf("no transfer record for %s", dir)
	return 0
}

func TestCancelDownloadToByDestination(t *testing.T) {
	f := newDownloadFake(t)
	base := t.TempDir()
	// Twelve transfers: MEGAcmd lists ten unless told otherwise. d1 and d10
	// share a prefix; d3 is a directory inside base/sub.
	dirs := make([]string, 12)
	for i := range dirs {
		dirs[i] = filepath.Join(base, "d"+strconv.Itoa(i))
	}
	dirs[3] = filepath.Join(base, "sub", "inner")
	f.leaveRunning(t, dirs...)
	if n := len(f.transfers(t)); n != 12 {
		t.Fatalf("%d transfers listed, want 12", n)
	}

	ctx := context.Background()
	for _, d := range []string{dirs[11], dirs[1], filepath.Join(base, "sub")} {
		if err := f.CancelDownloadTo(ctx, d); err != nil {
			t.Fatalf("CancelDownloadTo(%s): %v", d, err)
		}
	}
	ts := f.transfers(t)
	if len(ts) != 9 || hasTransferIn(ts, dirs[11]) || hasTransferIn(ts, dirs[1]) || hasTransferIn(ts, dirs[3]) || !hasTransferIn(ts, dirs[10]) {
		t.Fatalf("after canceling d11, d1, sub: %+v", ts)
	}

	// No transfer there: not an error.
	if err := f.CancelDownloadTo(ctx, filepath.Join(base, "none")); err != nil {
		t.Fatal(err)
	}

	if err := f.CancelAllDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	if ts := f.transfers(t); len(ts) != 0 {
		t.Fatalf("after CancelAllDownloads: %+v", ts)
	}
	calls := f.calls(t)
	if last := calls[len(calls)-2]; last != "transfers --only-downloads -c -a" {
		t.Fatalf("CancelAllDownloads ran %q", last)
	}
}

func TestCancelErrorsCarryNoPath(t *testing.T) {
	f := newDownloadFake(t)
	dir := filepath.Join(t.TempDir(), "secret-folder-name")
	t.Setenv("FAKE_MEGACMD_MODE", "server-down")
	for _, err := range []error{f.CancelDownloadTo(context.Background(), dir), f.CancelAllDownloads(context.Background())} {
		if err == nil || strings.Contains(err.Error(), "secret-folder-name") {
			t.Fatalf("err = %v", err)
		}
	}
	missing := NewClient(Config{CommandDir: t.TempDir()})
	if err := missing.CancelDownloadTo(context.Background(), dir); err == nil {
		t.Fatal("no error without mega-transfers")
	}
}

// The URL, its key, and its handle never reach a returned or logged string.
func TestGetRedactsLinkEverywhere(t *testing.T) {
	f := newDownloadFake(t)
	logs := captureLogs(t)
	const handle, key = "badlinkHANDLE", "SECRETKEY0123456789"
	url := "https://mega.example/file/" + handle + "#" + key
	res, err := f.Get(context.Background(), url, t.TempDir())
	if err != nil || res.Problem != GetLinkUnavailable {
		t.Fatalf("Get = %+v, %v", res, err)
	}
	if !strings.Contains(res.Message, "The link provided might be incorrect: [link]") {
		t.Fatalf("message = %q", res.Message)
	}
	quota := "https://mega.example/file/size-2000000-quota" + "#" + key
	res2, err := f.Get(context.Background(), quota, t.TempDir())
	if err != nil || res2.Problem != GetQuota {
		t.Fatalf("Get = %+v, %v", res2, err)
	}
	for _, s := range []string{res.Message, res2.Message, logs.String()} {
		for _, secret := range []string{url, quota, handle, key, "mega.example"} {
			if strings.Contains(s, secret) {
				t.Fatalf("%q leaks %q", s, secret)
			}
		}
	}
	if !strings.Contains(logs.String(), "mega-get") {
		t.Fatalf("no command log: %q", logs.String())
	}
}

func TestBeforeLogout(t *testing.T) {
	f := newDownloadFake(t)
	ctx := context.Background()
	if _, err := f.Login(ctx, LoginRequest{Email: "user@example.com", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	countLogouts := func() int {
		n := 0
		for _, c := range f.calls(t) {
			if c == "logout" {
				n++
			}
		}
		return n
	}

	// It runs once, before mega-logout.
	var ran, logoutsBefore int
	f.cfg.BeforeLogout = func(context.Context) error {
		ran++
		logoutsBefore = countLogouts()
		return nil
	}
	s, err := f.Logout(ctx)
	if err != nil || s.LoggedIn {
		t.Fatalf("Logout = %+v, %v", s, err)
	}
	if ran != 1 || logoutsBefore != 0 || countLogouts() != 1 {
		t.Fatalf("ran %d times, %d logouts before it, %d after", ran, logoutsBefore, countLogouts())
	}

	// An error is logged and the logout goes on.
	logs := captureLogs(t)
	if _, err := f.Login(ctx, LoginRequest{Email: "user@example.com", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	f.cfg.BeforeLogout = func(context.Context) error { return errors.New("queue did not stop") }
	s, err = f.Logout(ctx)
	if err != nil || s.LoggedIn || countLogouts() != 2 {
		t.Fatalf("Logout = %+v, %v; %d logouts", s, err, countLogouts())
	}
	if !strings.Contains(logs.String(), "queue did not stop") {
		t.Fatalf("error not logged: %q", logs.String())
	}

	// A canceled request stops before mega-logout.
	cctx, cancel := context.WithCancel(ctx)
	f.cfg.BeforeLogout = func(context.Context) error { cancel(); return context.Canceled }
	if _, err := f.Logout(cctx); !errors.Is(err, context.Canceled) || countLogouts() != 2 {
		t.Fatalf("canceled Logout: %v, %d logouts", err, countLogouts())
	}
}

func TestStatusListsDownloadCommands(t *testing.T) {
	f := newDownloadFake(t)
	s, err := f.Status(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if s.Commands.Get == nil || s.Commands.Transfers == nil || !strings.HasSuffix(*s.Commands.Transfers, "mega-transfers") {
		t.Fatalf("commands = %+v", s.Commands)
	}
}
