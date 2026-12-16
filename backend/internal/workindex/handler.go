package workindex

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/tokens"
)

const (
	// pathPrefix is where httpapi mounts the handler; paths arrive unstripped.
	pathPrefix = "/work-index/v1/"

	apiName    = "work-index"
	apiVersion = 1

	// touchInterval bounds how often one token's last_used_at is written.
	touchInterval = time.Minute
	// touchTimeout bounds one last_used_at write. An import can hold the
	// writer for a minute, so the write gives up rather than queue.
	touchTimeout = 2 * time.Second
)

type handler struct {
	db      *store.DB
	opts    Options
	envHash string // SHA-256 of Options.EnvToken; empty when unset
	now     func() time.Time

	mu      sync.Mutex
	touched map[int64]time.Time // token id -> last last_used_at attempt
	touches sync.WaitGroup      // pending last_used_at writes (tests wait on it)
}

func newHandler(db *store.DB, opts Options) http.Handler {
	return newWorkIndex(db, opts)
}

func newWorkIndex(db *store.DB, opts Options) *handler {
	h := &handler{db: db, opts: opts, now: time.Now, touched: map[int64]time.Time{}}
	if token := strings.TrimSpace(opts.EnvToken); token != "" {
		h.envHash = tokens.Hash(token)
	}
	return h
}

// Wait blocks until any in-flight background last_used_at updates finish.
func (h *handler) Wait() { h.touches.Wait() }

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		h.fail(w, r, err)
		return
	}
	route, ok := strings.CutPrefix(r.URL.Path, pathPrefix)
	if !ok {
		route = ""
	}
	isGet := r.Method == http.MethodGet || r.Method == http.MethodHead
	var err error
	switch {
	case route == "health" && isGet:
		err = h.health(w, r)
	case route == "entries" && isGet:
		err = h.entries(w, r)
	case route == "lookup" && r.Method == http.MethodPost:
		err = h.lookup(w, r)
	default:
		err = httpx.NotFound("Unknown Work Index API path or method.")
	}
	if err != nil {
		h.fail(w, r, err)
	}
}

// fail writes err in the shared error shape. Anything that is not an
// *httpx.Error (a database failure) is logged and answered as 503
// unavailable, since the contract has no 500.
func (h *handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var he *httpx.Error
	if !errors.As(err, &he) {
		if r.Context().Err() == nil {
			slog.Error("work index request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		}
		err = httpx.NewError(http.StatusServiceUnavailable, "unavailable", "The work index cannot be read right now.")
	} else if he.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="work-index"`)
	}
	httpx.WriteError(w, r, err)
}

func errUnauthorized() error {
	return httpx.NewError(http.StatusUnauthorized, "unauthorized", "A valid bearer token is required.")
}

// authorize accepts the request when no token is configured, or when its
// bearer token matches the environment token or a row of api_tokens. Every
// configured hash is compared in constant time.
func (h *handler) authorize(r *http.Request) error {
	rows, err := h.db.Read.QueryContext(r.Context(), `SELECT id, token_hash FROM api_tokens`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type stored struct {
		id   int64
		hash string
	}
	var configured []stored
	for rows.Next() {
		var s stored
		if err := rows.Scan(&s.id, &s.hash); err != nil {
			return err
		}
		configured = append(configured, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if h.envHash == "" && len(configured) == 0 {
		return nil
	}

	token, ok := bearerToken(r.Header.Get("Authorization"))
	if !ok {
		return errUnauthorized()
	}
	presented := tokens.Hash(token)
	matched := false
	var matchedID int64
	if h.envHash != "" && tokens.EqualHash(presented, h.envHash) {
		matched = true
	}
	for _, s := range configured {
		if tokens.EqualHash(presented, s.hash) {
			matched = true
			matchedID = s.id
		}
	}
	if !matched {
		return errUnauthorized()
	}
	if matchedID != 0 {
		h.touch(matchedID)
	}
	return nil
}

func bearerToken(header string) (string, bool) {
	scheme, rest, ok := strings.Cut(strings.TrimSpace(header), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(rest)
	return token, token != ""
}

// touch records a token's use off the request path: at most once per
// touchInterval per token, with a short timeout, and never failing the
// request.
func (h *handler) touch(id int64) {
	now := h.now()
	h.mu.Lock()
	if last, ok := h.touched[id]; ok && now.Sub(last) < touchInterval {
		h.mu.Unlock()
		return
	}
	h.touched[id] = now
	h.mu.Unlock()

	h.touches.Add(1)
	go func() {
		defer h.touches.Done()
		ctx, cancel := context.WithTimeout(context.Background(), touchTimeout)
		defer cancel()
		if _, err := h.db.Write.ExecContext(ctx,
			`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, store.Timestamp(now), id); err != nil {
			slog.Debug("work index token last_used_at not updated", "token_id", id, "err", err)
		}
	}()
}

type healthBody struct {
	API        string  `json:"api"`
	Version    int     `json:"version"`
	Revision   int64   `json:"revision"`
	EntryCount int64   `json:"entryCount"`
	UpdatedAt  *string `json:"updatedAt"`
	ServerName *string `json:"serverName"`
	// Fields lists the optional entry fields the server sends.
	Fields []string `json:"fields"`
}

func (h *handler) health(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	tx, err := h.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	body := healthBody{API: apiName, Version: apiVersion, Fields: optionalFields}
	if body.Revision, err = currentRevision(ctx, tx); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE is_deleted = 0`).Scan(&body.EntryCount); err != nil {
		return err
	}
	if body.Revision > 0 {
		var finished sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT finished_at FROM imports WHERE id = ?`, body.Revision).Scan(&finished)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if finished.Valid {
			// Re-format so the client always gets RFC 3339 UTC, or null.
			if t, perr := store.ParseTimestamp(finished.String); perr == nil {
				stamp := store.Timestamp(t)
				body.UpdatedAt = &stamp
			}
		}
	}
	if name := strings.TrimSpace(h.opts.ServerName); name != "" {
		body.ServerName = &name
	}
	httpx.WriteJSON(w, http.StatusOK, body)
	return nil
}

// currentRevision is the highest changed_revision over all works, tombstones
// included, or 0 for an empty list (data-model.md, Index Revision).
func currentRevision(ctx context.Context, tx *sql.Tx) (int64, error) {
	var revision int64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(changed_revision), 0) FROM works`).Scan(&revision)
	return revision, err
}
