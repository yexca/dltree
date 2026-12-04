//go:build dltree_mega_transfers

// This file adapts internal/mega's v2 transfer methods to the download
// queue. It builds once D1's internal/mega (Get, GetResult, GetProblem,
// CancelDownloadTo, CancelAllDownloads, Config.BeforeLogout) is merged: at
// that merge, delete mega_transfers_stub.go and the build constraint above.

package main

import (
	"context"

	"github.com/yexca/dltree/backend/internal/config"
	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/mega"
)

// newMegaClient returns the MEGAcmd client, with beforeLogout run before
// every mega-logout, and its adapter for the download queue.
func newMegaClient(cfg config.Config, beforeLogout func(context.Context) error) (*mega.Client, downloads.MEGA) {
	c := mega.NewClient(mega.Config{CommandDir: cfg.MegaCmdDir, BeforeLogout: beforeLogout})
	return c, megaTransfers{c}
}

// megaTransfers is *mega.Client as downloads.MEGA.
type megaTransfers struct{ c *mega.Client }

func (m megaTransfers) Get(ctx context.Context, url, dir string) (downloads.GetResult, error) {
	r, err := m.c.Get(ctx, url, dir)
	return downloads.GetResult{ExitCode: r.ExitCode, Problem: problem(r.Problem), Message: r.Message}, err
}

func (m megaTransfers) CancelDownloadTo(ctx context.Context, dir string) error {
	return m.c.CancelDownloadTo(ctx, dir)
}

func (m megaTransfers) CancelAllDownloads(ctx context.Context) error {
	return m.c.CancelAllDownloads(ctx)
}

func problem(p mega.GetProblem) downloads.Problem {
	switch p {
	case mega.GetOK:
		return downloads.ProblemNone
	case mega.GetQuota:
		return downloads.ProblemQuota
	case mega.GetUnavailable:
		return downloads.ProblemUnavailable
	case mega.GetLinkUnavailable:
		return downloads.ProblemLinkUnavailable
	default:
		return downloads.ProblemFailed
	}
}

// megaTransfersBuilt reports that this build can run mega-get.
const megaTransfersBuilt = true
