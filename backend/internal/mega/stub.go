package mega

// Placeholder so the module builds before the MEGA task lands.
// That task replaces this file.

import (
	"net/http"

	"github.com/yexca/dltree/backend/internal/httpx"
)

func newHandler(*Client) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NewError(http.StatusServiceUnavailable, "mega_unavailable", "MEGA support is not implemented yet."))
	})
}
