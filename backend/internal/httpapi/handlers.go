package httpapi

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yexca/dltree/backend/internal/auth"
	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/jobs"
	"github.com/yexca/dltree/backend/internal/works"
)

const maxJSONBody = 64 << 10

// paging reads page and pageSize.
func paging(r *http.Request) (page, pageSize int, err error) {
	page, pageSize = 1, 50
	q := r.URL.Query()
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > math.MaxInt32 {
			return 0, 0, httpx.BadRequest("page must be a positive integer.")
		}
		page = n
	}
	if v := q.Get("pageSize"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return 0, 0, httpx.BadRequest("pageSize must be between 1 and 200.")
		}
		pageSize = n
	}
	return page, pageSize, nil
}

// pathID parses a positive integer path value; anything else is a 404.
func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

// --- Session ---

func (s *server) getSession(w http.ResponseWriter, r *http.Request) {
	authenticated := true
	if s.Sessions.Required() {
		ok, err := s.checkSession(w, r)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		authenticated = ok
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"authRequired":  s.Sessions.Required(),
		"authenticated": authenticated,
		"version":       s.Version,
	})
}

func (s *server) createSession(w http.ResponseWriter, r *http.Request) {
	if !s.Sessions.Required() {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	addr := clientAddr(r)
	rateLimited := func(retry time.Duration) {
		e := httpx.NewError(http.StatusTooManyRequests, "rate_limited", "Too many failed sign-in attempts. Try again in a minute.")
		e.RetryAfter = max(1, int(math.Ceil(retry.Seconds())))
		httpx.WriteError(w, r, e)
	}
	if ok, retry := s.Throttle.Allow(addr); !ok {
		rateLimited(retry)
		return
	}
	rc := http.NewResponseController(w)
	if err := rc.SetReadDeadline(time.Now().Add(5 * time.Second)); err == nil {
		defer rc.SetReadDeadline(time.Time{})
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	allowed, passed, retry := s.Throttle.Attempt(addr, func() bool {
		return s.Sessions.CheckPassword(body.Password)
	})
	if !allowed {
		rateLimited(retry)
		return
	}
	if !passed {
		httpx.WriteError(w, r, httpx.NewError(http.StatusUnauthorized, "unauthorized", "Wrong password."))
		return
	}
	id, expires, err := s.Sessions.Create(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.setSessionCookie(w, id, expires)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		if err := s.Sessions.Delete(r.Context(), c.Value); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// --- Overview ---

type workIndexState struct {
	TokenRequired bool `json:"tokenRequired"`
	TokenCount    int  `json:"tokenCount"`
	EnvToken      bool `json:"envToken"`
}

type overviewResponse struct {
	works.Overview
	LastImport *works.ImportSummary `json:"lastImport"`
	WorkIndex  workIndexState       `json:"workIndex"`
	Downloads  downloads.ItemCounts `json:"downloads"`
}

func (s *server) getOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := works.GetOverview(ctx, s.DB)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	last, err := works.LastImport(ctx, s.DB)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, err := auth.CountAPITokens(ctx, s.DB)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dl, err := s.Downloads.Counts(ctx)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, overviewResponse{
		Overview:   o,
		LastImport: last,
		WorkIndex:  workIndexState{TokenRequired: n > 0 || s.EnvIndexToken, TokenCount: n, EnvToken: s.EnvIndexToken},
		Downloads:  dl,
	})
}

// --- Works ---

func (s *server) listWorks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status, ok := works.ParseStatus(q.Get("status"))
	if !ok {
		httpx.WriteError(w, r, httpx.BadRequest("status must be active, removed, or all."))
		return
	}
	sort := q.Get("sort")
	if sort == "" {
		sort = "code"
	}
	if !works.ValidSort(sort) {
		httpx.WriteError(w, r, httpx.BadRequest("sort must be code, title, circle, saleDate, size, or updated."))
		return
	}
	if !works.ValidDownload(q.Get("download")) {
		httpx.WriteError(w, r, httpx.BadRequest("download must be none, partial, complete, or active."))
		return
	}
	desc := sort == "updated"
	switch q.Get("order") {
	case "":
	case "asc":
		desc = false
	case "desc":
		desc = true
	default:
		httpx.WriteError(w, r, httpx.BadRequest("order must be asc or desc."))
		return
	}
	page, pageSize, err := paging(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := works.List(r.Context(), s.DB, works.ListParams{
		Query:      q.Get("q"),
		Status:     status,
		Type:       q.Get("type"),
		Circle:     q.Get("circle"),
		VoiceActor: q.Get("voiceActor"),
		Download:   q.Get("download"),
		Sort:       sort,
		Desc:       desc,
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (s *server) listWorkTypes(w http.ResponseWriter, r *http.Request) {
	status, ok := works.ParseStatus(r.URL.Query().Get("status"))
	if !ok {
		httpx.WriteError(w, r, httpx.BadRequest("status must be active, removed, or all."))
		return
	}
	items, err := works.Types(r.Context(), s.DB, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) getWork(w http.ResponseWriter, r *http.Request) {
	d, err := works.Get(r.Context(), s.DB, r.PathValue("code"))
	if errors.Is(err, works.ErrNotFound) {
		httpx.WriteError(w, r, httpx.NotFound("No work has this code."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	for _, l := range d.Links {
		if l.ActiveDownload != nil && l.ActiveDownload.Status == downloads.StatusRunning {
			l.ActiveDownload.DoneBytes = s.Downloads.DoneBytes(l.ActiveDownload.ItemID)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

// --- Jobs ---

func (s *server) listJobs(w http.ResponseWriter, r *http.Request) {
	active := false
	if v := r.URL.Query().Get("active"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			httpx.WriteError(w, r, httpx.BadRequest("active must be true or false."))
			return
		}
		active = b
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": s.Jobs.List(active)})
}

func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.Jobs.Get(r.PathValue("id"))
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("No job has this id."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, j)
}

// --- Settings ---

type settingsBody struct {
	Import   *jobs.ImportSettings `json:"import"`
	Download *downloads.Settings  `json:"download"`
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	imp, err := jobs.LoadImportSettings(r.Context(), s.DB)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dl, err := downloads.LoadSettings(r.Context(), s.DB)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, settingsBody{Import: &imp, Download: &dl})
}

// putSettingsBody has pointer fields so a section that leaves a field out is
// refused rather than read as zero.
type putSettingsBody struct {
	Import *struct {
		LargeRemovalThresholdPercent *int `json:"largeRemovalThresholdPercent"`
	} `json:"import"`
	Download *struct {
		Concurrency    *int    `json:"concurrency"`
		FolderTemplate *string `json:"folderTemplate"`
		MinFreeMB      *int64  `json:"minFreeMB"`
	} `json:"download"`
}

func (s *server) putSettings(w http.ResponseWriter, r *http.Request) {
	var body putSettingsBody
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if body.Import == nil && body.Download == nil {
		httpx.WriteError(w, r, httpx.BadRequest("Send an import or a download section."))
		return
	}
	rows := map[string]string{}
	if b := body.Import; b != nil {
		if b.LargeRemovalThresholdPercent == nil || !jobs.ValidThreshold(*b.LargeRemovalThresholdPercent) {
			httpx.WriteError(w, r, httpx.BadRequest("largeRemovalThresholdPercent must be between 1 and 100."))
			return
		}
		for k, v := range (jobs.ImportSettings{LargeRemovalThresholdPercent: *b.LargeRemovalThresholdPercent}).Rows() {
			rows[k] = v
		}
	}
	if b := body.Download; b != nil {
		if b.Concurrency == nil || b.FolderTemplate == nil || b.MinFreeMB == nil {
			httpx.WriteError(w, r, httpx.BadRequest("The download section needs concurrency, folderTemplate, and minFreeMB."))
			return
		}
		ds := downloads.Settings{Concurrency: *b.Concurrency, FolderTemplate: *b.FolderTemplate, MinFreeMB: *b.MinFreeMB}
		if err := ds.Validate(); err != nil {
			httpx.WriteError(w, r, httpx.BadRequestFrom(err))
			return
		}
		for k, v := range ds.Rows() {
			rows[k] = v
		}
	}
	if err := jobs.SaveSettings(r.Context(), s.DB, rows); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if body.Download != nil {
		if err := s.Downloads.ReloadSettings(r.Context()); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	s.getSettings(w, r)
}

// --- Work Index tokens ---

func (s *server) listTokens(w http.ResponseWriter, r *http.Request) {
	items, err := auth.ListAPITokens(r.Context(), s.DB)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "envToken": s.EnvIndexToken})
}

func (s *server) createToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 || !utf8.ValidString(name) {
		httpx.WriteError(w, r, httpx.BadRequest("name must be 1 to 64 characters."))
		return
	}
	token, item, err := auth.CreateAPIToken(r.Context(), s.DB, name)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"token": token, "item": item})
}

func (s *server) deleteToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("No token has this id."))
		return
	}
	found, err := auth.RevokeAPIToken(r.Context(), s.DB, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !found {
		httpx.WriteError(w, r, httpx.NotFound("No token has this id."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
