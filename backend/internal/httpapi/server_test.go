package httpapi_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yexca/dltree/backend/internal/httpapi"
)

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	os.Exit(m.Run())
}

func TestHealthz(t *testing.T) {
	ts := newServer(t, withPassword("pw"))
	w := ts.do(http.MethodGet, "/healthz", nil)
	expectStatus(t, w, http.StatusOK)
	if w.Body.String() != "ok\n" {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestSecurityHeaders(t *testing.T) {
	ts := newServer(t)
	for _, path := range []string{"/api/session", "/healthz", "/work-index/v1/health"} {
		w := ts.do(http.MethodGet, path, nil)
		h := w.Header()
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "same-origin" ||
			h.Get("X-Frame-Options") != "DENY" || h.Get("Content-Security-Policy") != httpapi.ContentSecurityPolicy {
			t.Fatalf("%s headers = %v", path, h)
		}
	}
}

func TestUnknownAPIRoute(t *testing.T) {
	ts := newServer(t)
	expectError(t, ts.do(http.MethodGet, "/api/nope", nil), http.StatusNotFound, "not_found")
	expectError(t, ts.do(http.MethodPost, "/api/works", map[string]any{}), http.StatusNotFound, "not_found")
}

func TestPanicRecovery(t *testing.T) {
	ts := newServer(t)
	expectError(t, ts.do(http.MethodGet, "/api/mega/panic", nil), http.StatusInternalServerError, "internal")
	expectStatus(t, ts.do(http.MethodGet, "/api/session", nil), http.StatusOK)
}

func TestRequestLogOmitsQueryAndBody(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	ts := newServer(t, withPassword("example-password"))
	ts.do(http.MethodGet, "/api/session?password=example-password", nil)
	ts.do(http.MethodPost, "/api/session", map[string]string{"password": "example-password"})
	out := buf.String()
	if strings.Contains(out, "example-password") {
		t.Fatalf("log leaks the password: %s", out)
	}
	if !strings.Contains(out, "method=GET path=/api/session status=200") || !strings.Contains(out, "method=POST path=/api/session status=204") {
		t.Fatalf("log = %s", out)
	}
}

func TestWorkIndexMountedWithoutAdminAuthOrCSRF(t *testing.T) {
	ts := newServer(t, withPassword("pw"))
	w := ts.do(http.MethodGet, "/work-index/v1/entries?limit=10", nil)
	expectStatus(t, w, http.StatusOK)
	if got := decode[map[string]string](t, w); got["fake"] != "workindex" || got["path"] != "/work-index/v1/entries" {
		t.Fatalf("work index got %v", got)
	}
	r := request(http.MethodPost, "/work-index/v1/lookup", strings.NewReader(`{}`))
	r.Header.Del("X-DLTree-Request")
	expectStatus(t, ts.serve(r), http.StatusOK)
}

func TestWorkIndexPrefixWithoutSlashIsNotRedirected(t *testing.T) {
	ts := newServer(t)
	w := ts.do(http.MethodGet, "/work-index/v1", nil)
	expectStatus(t, w, http.StatusOK)
	if got := decode[map[string]string](t, w); got["fake"] != "workindex" || got["path"] != "/work-index/v1" {
		t.Fatalf("work index got %v", got)
	}
}

func TestCSRFGuard(t *testing.T) {
	ts := newServer(t)
	body := `{"name":"Kikoto"}`

	r := request(http.MethodPost, "/api/tokens", strings.NewReader(body))
	r.Header.Del("X-DLTree-Request")
	expectError(t, ts.serve(r), http.StatusForbidden, "forbidden")

	r = request(http.MethodPost, "/api/tokens", strings.NewReader(body))
	r.Header.Set("X-DLTree-Request", "0")
	expectError(t, ts.serve(r), http.StatusForbidden, "forbidden")

	for _, origin := range []string{"https://evil.example", "null", "http://" + localHost + ".evil.example", "file://" + localHost} {
		r = request(http.MethodPost, "/api/tokens", strings.NewReader(body))
		r.Header.Set("Origin", origin)
		expectError(t, ts.serve(r), http.StatusForbidden, "forbidden")
	}

	r = request(http.MethodPost, "/api/tokens", strings.NewReader(body))
	r.Header.Set("Origin", "http://"+localHost)
	expectStatus(t, ts.serve(r), http.StatusCreated)

	expectStatus(t, ts.do(http.MethodPost, "/api/tokens", map[string]string{"name": "No origin"}), http.StatusCreated)

	// The guard runs before the MEGA handler too, and on every mutating method.
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		r = request(m, "/api/mega/login", strings.NewReader(`{}`))
		r.Header.Del("X-DLTree-Request")
		expectError(t, ts.serve(r), http.StatusForbidden, "forbidden")
	}
	if ts.megaHits != 0 {
		t.Fatal("MEGA handler reached without the CSRF header")
	}
	// Reads need no header.
	expectStatus(t, ts.do(http.MethodGet, "/api/mega/status", nil), http.StatusOK)
}

func TestHostGuardWithoutPassword(t *testing.T) {
	ts := newServer(t, func(o *httpapi.Options) { o.AllowedHosts = []string{"dltree.example"} })
	// send makes the request a page at http://<host> would make.
	send := func(method, path, host string) *httptest.ResponseRecorder {
		r := request(method, path, strings.NewReader(`{"name":"Kikoto"}`))
		r.Host = host
		r.Header.Set("Origin", "http://"+host)
		return ts.serve(r)
	}

	for _, host := range []string{
		"localhost", "localhost:7648", "LocalHost:5173", "dltree.localhost", "dltree.localhost:7648",
		"127.0.0.1", "127.0.0.1:7648", "192.0.2.10", "192.0.2.10:7648",
		"[::1]", "[::1]:7648", "[2001:db8::1]", "[2001:DB8::1]:7648",
		"dltree.example", "dltree.example:7648", "DLTree.Example:443",
	} {
		if w := send(http.MethodGet, "/api/tokens", host); w.Code != http.StatusOK {
			t.Errorf("read at %q = %d %s", host, w.Code, w.Body.String())
		}
		if w := send(http.MethodPost, "/api/tokens", host); w.Code != http.StatusCreated {
			t.Errorf("write at %q = %d %s", host, w.Code, w.Body.String())
		}
	}

	hits := ts.megaHits
	for _, host := range []string{
		"", "rebind.example", "rebind.example:7648", "nas", "nas.local:7648",
		"localhost.rebind.example", "notlocalhost", "127.0.0.1.rebind.example", "127.0.0.1.rebind.example:7648",
		"[::1].rebind.example", "127.0.0.1:rebind.example", "sub.dltree.example", "dltree.example.rebind.example",
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete} {
			for _, path := range []string{"/api/session", "/api/tokens", "/api/mega/status", "/api/nope"} {
				w := send(method, path, host)
				expectError(t, w, http.StatusForbidden, "host_not_allowed")
				msg := decode[errorResponse](t, w).Error.Message
				if !strings.Contains(msg, "DLTREE_ADMIN_PASSWORD") || !strings.Contains(msg, "DLTREE_ALLOWED_HOSTS") {
					t.Fatalf("message = %q", msg)
				}
				if host != "" && strings.Contains(w.Body.String(), host) {
					t.Fatalf("message repeats the host %q: %s", host, w.Body.String())
				}
			}
		}
	}
	if ts.megaHits != hits {
		t.Fatal("MEGA handler reached under a refused host")
	}

	// The CSRF check still applies under an accepted host.
	r := request(http.MethodPost, "/api/tokens", strings.NewReader(`{"name":"Kikoto"}`))
	r.Header.Set("Origin", "http://rebind.example")
	expectError(t, ts.serve(r), http.StatusForbidden, "forbidden")
}

func TestHostGuardIsOffWithPassword(t *testing.T) {
	ts := newServer(t, withPassword("example-password"))
	send := func(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := request(method, path, strings.NewReader(body))
		r.Host = "nas.example:7648"
		r.Header.Set("Origin", "http://nas.example:7648")
		return ts.serve(r, cookies...)
	}
	expectStatus(t, send(http.MethodGet, "/api/session", ""), http.StatusOK)
	expectError(t, send(http.MethodGet, "/api/tokens", ""), http.StatusUnauthorized, "unauthorized")
	expectError(t, send(http.MethodPost, "/api/tokens", `{"name":"Kikoto"}`), http.StatusUnauthorized, "unauthorized")

	w := send(http.MethodPost, "/api/session", `{"password":"example-password"}`)
	expectStatus(t, w, http.StatusNoContent)
	c := sessionCookie(w)
	expectStatus(t, send(http.MethodGet, "/api/tokens", "", c), http.StatusOK)
	expectStatus(t, send(http.MethodPost, "/api/tokens", `{"name":"Kikoto"}`, c), http.StatusCreated)
}

func TestHostGuardCoversOnlyTheAdminAPI(t *testing.T) {
	dir := staticTempDir(t)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>DLTree</title>"), 0o644)
	ts := newServer(t, func(o *httpapi.Options) { o.StaticDir = dir })
	for _, host := range []string{"dltree:7648", "nas.example"} {
		for _, path := range []string{"/work-index/v1/health", "/work-index/v1/entries", "/healthz", "/", "/works"} {
			r := request(http.MethodGet, path, nil)
			r.Host = host
			if w := ts.serve(r); w.Code != http.StatusOK {
				t.Errorf("GET %s at %q = %d %s", path, host, w.Code, w.Body.String())
			}
		}
		r := request(http.MethodPost, "/work-index/v1/lookup", strings.NewReader(`{}`))
		r.Host = host
		r.Header.Del("X-DLTree-Request")
		expectStatus(t, ts.serve(r), http.StatusOK)
	}
}

// staticTempDir is t.TempDir with a best-effort removal: the server keeps
// the static root open for its lifetime, and Windows cannot delete a
// directory while a handle to it is open.
func staticTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "dltree-static-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestStaticSPA(t *testing.T) {
	dir := staticTempDir(t)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>DLTree</title>"), 0o644)
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "assets", "app-abc123.js"), []byte("console.log(1)"), 0o644)
	os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte("<svg/>"), 0o644)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("secret"), 0o644)
	if err := os.Symlink(outside, filepath.Join(dir, "escape.txt")); err != nil {
		// Windows allows symlinks only with Developer Mode or admin rights.
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		t.Logf("symlink case not covered: %v", err)
	}

	ts := newServer(t, func(o *httpapi.Options) { o.StaticDir = dir })
	index := func(path string) {
		t.Helper()
		w := ts.do(http.MethodGet, path, nil)
		expectStatus(t, w, http.StatusOK)
		if !strings.Contains(w.Body.String(), "<title>DLTree</title>") {
			t.Fatalf("%s did not serve index.html: %q", path, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-cache" || !hasPrefix(w.Header().Get("Content-Type"), "text/html") ||
			w.Header().Get("Content-Security-Policy") != httpapi.ContentSecurityPolicy {
			t.Fatalf("%s headers = %v", path, w.Header())
		}
	}
	index("/")
	index("/index.html")
	index("/works?q=example&work=RJ01000001")
	index("/imports/3")
	index("/assets")     // a directory, not a file
	index("/escape.txt") // a symlink out of the static root is not served
	if w := ts.do(http.MethodGet, "/../escape.txt", nil); strings.Contains(w.Body.String(), "secret") {
		t.Fatal("served a file outside the static root")
	}

	w := ts.do(http.MethodGet, "/assets/app-abc123.js", nil)
	expectStatus(t, w, http.StatusOK)
	if w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || w.Body.String() != "console.log(1)" {
		t.Fatalf("asset = %v %q", w.Header(), w.Body.String())
	}
	w = ts.do(http.MethodGet, "/favicon.svg", nil)
	expectStatus(t, w, http.StatusOK)
	if w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("favicon cache = %q", w.Header().Get("Cache-Control"))
	}
	expectError(t, ts.do(http.MethodGet, "/assets/missing-000.js", nil), http.StatusNotFound, "not_found")
	expectError(t, ts.do(http.MethodPost, "/", map[string]any{}), http.StatusNotFound, "not_found")
	w = ts.do(http.MethodHead, "/works", nil)
	expectStatus(t, w, http.StatusOK)

	// No static directory: the UI is off, the API still answers.
	off := newServer(t)
	expectError(t, off.do(http.MethodGet, "/", nil), http.StatusNotFound, "not_found")
	missing := newServer(t, func(o *httpapi.Options) { o.StaticDir = filepath.Join(dir, "missing") })
	expectError(t, missing.do(http.MethodGet, "/works", nil), http.StatusNotFound, "not_found")
}

func TestSessionAuthOff(t *testing.T) {
	ts := newServer(t)
	w := ts.do(http.MethodGet, "/api/session", nil)
	expectStatus(t, w, http.StatusOK)
	got := decode[map[string]any](t, w)
	if got["authRequired"] != false || got["authenticated"] != true || got["version"] != "0.1.0-test" {
		t.Fatalf("session = %v", got)
	}
	w = ts.do(http.MethodPost, "/api/session", map[string]string{"password": "anything"})
	expectStatus(t, w, http.StatusNoContent)
	if sessionCookie(w) != nil {
		t.Fatal("cookie set with no password configured")
	}
	expectStatus(t, ts.do(http.MethodGet, "/api/overview", nil), http.StatusOK)
	expectStatus(t, ts.do(http.MethodDelete, "/api/session", nil), http.StatusNoContent)
}

func TestSessionAuthOn(t *testing.T) {
	ts := newServer(t, withPassword("example-password"), func(o *httpapi.Options) { o.CookieSecure = true })

	got := decode[map[string]any](t, ts.do(http.MethodGet, "/api/session", nil))
	if got["authRequired"] != true || got["authenticated"] != false {
		t.Fatalf("session = %v", got)
	}
	for _, path := range []string{"/api/overview", "/api/works", "/api/imports", "/api/jobs", "/api/settings", "/api/tokens", "/api/mega/status", "/api/nope"} {
		expectError(t, ts.do(http.MethodGet, path, nil), http.StatusUnauthorized, "unauthorized")
	}
	expectError(t, ts.do(http.MethodDelete, "/api/session", nil), http.StatusUnauthorized, "unauthorized")
	if ts.megaHits != 0 {
		t.Fatal("MEGA handler reached without a session")
	}

	expectError(t, ts.do(http.MethodPost, "/api/session", map[string]string{"password": "wrong"}), http.StatusUnauthorized, "unauthorized")
	expectError(t, ts.do(http.MethodPost, "/api/session", map[string]string{"pass": "x"}), http.StatusBadRequest, "invalid_request")

	w := ts.do(http.MethodPost, "/api/session", map[string]string{"password": "example-password"})
	expectStatus(t, w, http.StatusNoContent)
	c := sessionCookie(w)
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.MaxAge < 29*24*3600 {
		t.Fatalf("cookie = %+v", c)
	}

	expectStatus(t, ts.do(http.MethodGet, "/api/overview", nil, c), http.StatusOK)
	expectStatus(t, ts.do(http.MethodGet, "/api/mega/status", nil, c), http.StatusOK)
	if got := decode[map[string]any](t, ts.do(http.MethodGet, "/api/session", nil, c)); got["authenticated"] != true {
		t.Fatalf("session with cookie = %v", got)
	}
	bad := &http.Cookie{Name: c.Name, Value: c.Value + "x"}
	expectError(t, ts.do(http.MethodGet, "/api/overview", nil, bad), http.StatusUnauthorized, "unauthorized")

	w = ts.do(http.MethodDelete, "/api/session", nil, c)
	expectStatus(t, w, http.StatusNoContent)
	if cleared := sessionCookie(w); cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("cookie not cleared: %+v", cleared)
	}
	expectError(t, ts.do(http.MethodGet, "/api/overview", nil, c), http.StatusUnauthorized, "unauthorized")
}

func TestSessionSlidesAndResendsCookie(t *testing.T) {
	ts := newServer(t, withPassword("pw"))
	now := time.Now()
	ts.sessions.SetClock(func() time.Time { return now })
	c := sessionCookie(ts.do(http.MethodPost, "/api/session", map[string]string{"password": "pw"}))

	w := ts.do(http.MethodGet, "/api/overview", nil, c)
	if sessionCookie(w) != nil {
		t.Fatal("cookie resent within the hour")
	}
	now = now.Add(2 * time.Hour)
	w = ts.do(http.MethodGet, "/api/overview", nil, c)
	expectStatus(t, w, http.StatusOK)
	if again := sessionCookie(w); again == nil || again.Value != c.Value {
		t.Fatalf("cookie not resent after refresh: %+v", again)
	}
	ts.sessions.Wait()
}

func TestSignInThrottle(t *testing.T) {
	ts := newServer(t, withPassword("pw"))
	for i := 0; i < 5; i++ {
		expectError(t, ts.do(http.MethodPost, "/api/session", map[string]string{"password": "wrong"}), http.StatusUnauthorized, "unauthorized")
	}
	w := ts.do(http.MethodPost, "/api/session", map[string]string{"password": "pw"})
	expectError(t, w, http.StatusTooManyRequests, "rate_limited")
	if ra := w.Header().Get("Retry-After"); ra == "" || ra == "0" {
		t.Fatalf("Retry-After = %q", ra)
	}
	// Another address is not throttled.
	r := request(http.MethodPost, "/api/session", jsonBody(map[string]string{"password": "pw"}))
	r.RemoteAddr = "198.51.100.7:4000"
	expectStatus(t, ts.serve(r), http.StatusNoContent)
}
