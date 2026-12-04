package workindex

// Placeholder so the module builds before the Work Index task lands.
// That task replaces this file.

import (
	"net/http"

	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/store"
)

func newHandler(*store.DB, Options) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NewError(http.StatusServiceUnavailable, "unavailable", "Work Index API is not implemented yet."))
	})
}
