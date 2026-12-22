package httpapi

import (
	"errors"
	"net/http"

	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/works"
)

// refuseDuringImport answers 409 import_running while an import runs, so a
// queue write never waits for the writer an import holds. It reports whether
// it answered.
func (s *server) refuseDuringImport(w http.ResponseWriter, r *http.Request) bool {
	if s.Jobs.Busy() {
		httpx.WriteError(w, r, errImportRunning)
		return true
	}
	running, err := works.ImportRunning(r.Context(), s.DB)
	if err != nil {
		httpx.WriteError(w, r, err)
		return true
	}
	if running {
		httpx.WriteError(w, r, errImportRunning)
		return true
	}
	return false
}

func errNoDownload() *httpx.Error { return httpx.NotFound("No download has this id.") }

func (s *server) writeDownloadError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, downloads.ErrNotFound) {
		err = errNoDownload()
	}
	httpx.WriteError(w, r, err)
}

func (s *server) getQueue(w http.ResponseWriter, r *http.Request) {
	st, err := s.Downloads.Status(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (s *server) putQueue(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused *bool `json:"paused"`
	}
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if body.Paused == nil {
		httpx.WriteError(w, r, httpx.BadRequest("paused must be true or false."))
		return
	}
	if s.refuseDuringImport(w, r) {
		return
	}
	st, err := s.Downloads.SetPaused(r.Context(), *body.Paused)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (s *server) listDownloads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	view := downloads.View(q.Get("view"))
	switch view {
	case "":
		view = downloads.ViewActive
	case downloads.ViewActive, downloads.ViewHistory, downloads.ViewUnresolved:
	default:
		httpx.WriteError(w, r, httpx.BadRequest("view must be active, history, or unresolved."))
		return
	}
	status := q.Get("status")
	switch status {
	case "":
	case downloads.StatusCompleted, downloads.StatusFailed, downloads.StatusCanceled:
		if view != downloads.ViewHistory {
			httpx.WriteError(w, r, httpx.BadRequest("status needs view=history."))
			return
		}
	default:
		httpx.WriteError(w, r, httpx.BadRequest("status must be completed, failed, or canceled."))
		return
	}
	page, pageSize, err := paging(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := s.Downloads.List(r.Context(), downloads.ListParams{
		View: view, WorkCode: q.Get("work"), Status: status, Page: page, PageSize: pageSize,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (s *server) createDownloads(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Works []downloads.WorkRequest `json:"works"`
	}
	if err := httpx.DecodeJSON(w, r, &body, 1<<20); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if s.refuseDuringImport(w, r) {
		return
	}
	res, err := s.Downloads.Create(r.Context(), body.Works)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, res)
}

func (s *server) getDownload(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.WriteError(w, r, errNoDownload())
		return
	}
	d, err := s.Downloads.Get(r.Context(), id)
	if err != nil {
		s.writeDownloadError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (s *server) cancelDownload(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.WriteError(w, r, errNoDownload())
		return
	}
	if s.refuseDuringImport(w, r) {
		return
	}
	d, err := s.Downloads.Cancel(r.Context(), id)
	if err != nil {
		s.writeDownloadError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (s *server) retryDownload(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.WriteError(w, r, errNoDownload())
		return
	}
	if s.refuseDuringImport(w, r) {
		return
	}
	d, err := s.Downloads.Retry(r.Context(), id)
	if err != nil {
		s.writeDownloadError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (s *server) folderPreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var tmpl *string
	if v, ok := q["template"]; ok {
		t := ""
		if len(v) > 0 {
			t = v[0]
		}
		tmpl = &t
	}
	folder, err := s.Downloads.FolderPreview(r.Context(), tmpl, q.Get("code"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"folder": folder})
}
