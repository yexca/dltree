// Package mega wraps the MEGAcmd client commands (mega-whoami, mega-login,
// mega-logout, mega-df, mega-version, mega-get, mega-transfers) and serves
// /api/mega/. docs/design/admin-api.md#mega is the HTTP contract.
//
// Config, NewClient, and NewHandler are the contract httpapi uses; keep their
// signatures and put the implementation in other files. get.go holds the
// download methods internal/downloads uses through its own interface.
package mega

import (
	"context"
	"net/http"
	"time"
)

// Config configures the client.
type Config struct {
	// CommandDir holds the mega-* commands; empty searches PATH.
	CommandDir string
	// Timeout bounds each command except mega-get; 0 means 60 seconds.
	Timeout time.Duration
	// BeforeLogout, when set, runs before mega-logout (the download queue
	// pauses and stops its running items there). An error is logged and the
	// logout goes on.
	BeforeLogout func(context.Context) error
}

// Client runs MEGAcmd commands. It is safe for concurrent use.
type Client struct {
	cfg Config
	st  *state // client.go
}

// NewClient returns a client.
func NewClient(cfg Config) *Client {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	return &Client{cfg: cfg, st: newState()}
}

// NewHandler returns the handler httpapi mounts at "/api/mega/" behind the
// admin middleware (session and CSRF checks happen before it). It sees full
// request paths.
func NewHandler(c *Client) http.Handler {
	return newHandler(c)
}
