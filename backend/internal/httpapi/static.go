package httpapi

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/yexca/dltree/backend/internal/httpx"
)

// static serves the built web UI with an SPA fallback: a GET for a path that
// is not a file gets index.html, except below /assets/, where a missing file
// is a 404 (a stale hashed asset must not turn into HTML).
type static struct {
	root *os.Root // nil when the UI is disabled
}

func newStatic(dir string) *static {
	if dir == "" {
		return &static{}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		slog.Warn("web UI disabled: static directory cannot be opened", "err", err)
		return &static{}
	}
	return &static{root: root}
}

var errNoUI = httpx.NotFound("The web UI is not available.")

func (s *static) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	if s.root == nil {
		httpx.WriteError(w, r, errNoUI)
		return
	}
	p := path.Clean("/" + r.URL.Path)
	if p == "/" || p == "/index.html" {
		s.serveIndex(w, r)
		return
	}
	name := strings.TrimPrefix(p, "/")
	if s.serveFile(w, r, name) {
		return
	}
	if strings.HasPrefix(p, "/assets/") {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
		return
	}
	s.serveIndex(w, r)
}

// serveFile serves name when it is a regular file and reports whether it did.
func (s *static) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	f, err := s.root.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
	return true
}

func (s *static) serveIndex(w http.ResponseWriter, r *http.Request) {
	f, err := s.root.Open("index.html")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Error("open index.html", "err", err)
		}
		httpx.WriteError(w, r, errNoUI)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", info.ModTime(), f)
}
