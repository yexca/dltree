package mega

import (
	"net/http"

	"github.com/yexca/dltree/backend/internal/httpx"
)

// maxLoginBody bounds the POST /api/mega/login body.
const maxLoginBody = 8 << 10

// newHandler serves /api/mega/*. Paths are full; an unknown path or method is
// 404 not_found.
func newHandler(c *Client) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/mega/status", func(w http.ResponseWriter, r *http.Request) {
		refresh := r.URL.Query().Get("refresh")
		s, err := c.Status(r.Context(), refresh == "1" || refresh == "true")
		writeStatus(w, r, s, err)
	})
	mux.HandleFunc("POST /api/mega/login", func(w http.ResponseWriter, r *http.Request) {
		var req LoginRequest
		if err := httpx.DecodeJSON(w, r, &req, maxLoginBody); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		s, err := c.Login(r.Context(), req)
		writeStatus(w, r, s, err)
	})
	mux.HandleFunc("POST /api/mega/logout", func(w http.ResponseWriter, r *http.Request) {
		s, err := c.Logout(r.Context())
		writeStatus(w, r, s, err)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NotFound("Not found."))
	})
	return mux
}

func writeStatus(w http.ResponseWriter, r *http.Request, s Status, err error) {
	if err != nil {
		if r.Context().Err() != nil {
			return // the client went away
		}
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}
