// Package httpapi composes the HTTP server: the Admin API under /api/, the
// Work Index API under /work-index/v1/, /healthz, and the web UI, with the
// middleware around them. docs/design/admin-api.md is the specification.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/yexca/dltree/backend/internal/auth"
	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/jobs"
	"github.com/yexca/dltree/backend/internal/store"
)

// Options are the server's dependencies.
type Options struct {
	DB       *store.DB
	Sessions *auth.Sessions
	// Throttle limits sign-in failures; nil uses auth.NewThrottle().
	Throttle *auth.Throttle
	Jobs     *jobs.Manager
	// Downloads is the download queue.
	Downloads *downloads.Queue
	// WorkIndex is mounted at /work-index/v1/ and does its own token auth.
	WorkIndex http.Handler
	// Mega is mounted at /api/mega/ behind the admin middleware.
	Mega http.Handler
	// StaticDir holds the built web UI; empty disables it.
	StaticDir string
	// UploadsDir receives uploads while they import.
	UploadsDir     string
	UploadMaxBytes int64
	CookieSecure   bool
	// AllowedHosts are the lower-case host names /api/ answers under while no
	// password is configured, beside localhost and IP addresses.
	AllowedHosts []string
	// EnvIndexToken reports whether DLTREE_INDEX_TOKEN is set.
	EnvIndexToken bool
	Version       string
}

type server struct {
	Options
}

// New returns the root handler.
func New(opts Options) http.Handler {
	if opts.Throttle == nil {
		opts.Throttle = auth.NewThrottle()
	}
	s := &server{Options: opts}

	api := http.NewServeMux()
	api.HandleFunc("GET /api/session", s.getSession)
	api.HandleFunc("POST /api/session", s.createSession)
	api.HandleFunc("DELETE /api/session", s.deleteSession)
	api.HandleFunc("GET /api/overview", s.getOverview)
	api.HandleFunc("GET /api/works", s.listWorks)
	api.HandleFunc("GET /api/works/types", s.listWorkTypes)
	api.HandleFunc("GET /api/works/{code}", s.getWork)
	api.HandleFunc("POST /api/imports", s.createImport)
	api.HandleFunc("GET /api/imports", s.listImports)
	api.HandleFunc("GET /api/imports/{id}", s.getImport)
	api.HandleFunc("GET /api/imports/{id}/errors", s.listImportErrors)
	api.HandleFunc("GET /api/imports/{id}/errors.csv", s.exportImportErrors)
	api.HandleFunc("GET /api/jobs", s.listJobs)
	api.HandleFunc("GET /api/jobs/{id}", s.getJob)
	api.HandleFunc("GET /api/downloads/queue", s.getQueue)
	api.HandleFunc("PUT /api/downloads/queue", s.putQueue)
	api.HandleFunc("GET /api/downloads/folder-preview", s.folderPreview)
	api.HandleFunc("GET /api/downloads", s.listDownloads)
	api.HandleFunc("POST /api/downloads", s.createDownloads)
	api.HandleFunc("GET /api/downloads/{id}", s.getDownload)
	api.HandleFunc("POST /api/downloads/{id}/cancel", s.cancelDownload)
	api.HandleFunc("POST /api/downloads/{id}/retry", s.retryDownload)
	api.HandleFunc("GET /api/settings", s.getSettings)
	api.HandleFunc("PUT /api/settings", s.putSettings)
	api.HandleFunc("GET /api/tokens", s.listTokens)
	api.HandleFunc("POST /api/tokens", s.createToken)
	api.HandleFunc("DELETE /api/tokens/{id}", s.deleteToken)
	if opts.Mega != nil {
		api.Handle("/api/mega/", opts.Mega)
	}
	api.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NotFound("Unknown API route."))
	})

	root := http.NewServeMux()
	root.Handle("/api/", s.hostGuard(s.csrfGuard(s.requireSession(api))))
	if opts.WorkIndex != nil {
		root.Handle("/work-index/v1/", opts.WorkIndex)
		// The exact path too: without it ServeMux redirects to the trailing
		// slash, and the contract forbids redirects.
		root.Handle("/work-index/v1", opts.WorkIndex)
	}
	root.HandleFunc("GET /healthz", s.healthz)
	root.Handle("/", newStatic(opts.StaticDir))

	return logRequests(recoverPanics(securityHeaders(root)))
}

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.DB.Read.PingContext(ctx); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("unavailable\n"))
		return
	}
	w.Write([]byte("ok\n"))
}
