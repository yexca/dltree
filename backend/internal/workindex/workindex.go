// Package workindex serves the Work Index API v1 under /work-index/v1/.
// docs/design/work-index-api.md is the specification.
//
// NewHandler and Options are the contract httpapi mounts; keep their
// signatures and put the implementation in other files.
package workindex

import (
	"net/http"

	"github.com/yexca/dltree/backend/internal/store"
)

// Options configures the handler.
type Options struct {
	// EnvToken is DLTREE_INDEX_TOKEN; empty when unset. It is accepted beside
	// the tokens in api_tokens.
	EnvToken string
	// ServerName is sent as serverName in /health.
	ServerName string
}

// NewHandler returns the handler httpapi mounts at "/work-index/v1/". It sees
// full request paths (no prefix stripping) and answers every path below the
// prefix, including unknown ones (404 not_found in the shared error shape).
func NewHandler(db *store.DB, opts Options) http.Handler {
	return newHandler(db, opts)
}
