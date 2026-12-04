//go:build !dltree_mega_transfers

// Until D1's internal/mega transfer methods are merged, this stub stands in
// for mega_transfers.go: downloads are unavailable and sign-out does not
// pause the queue. Delete this file at that merge.

package main

import (
	"context"
	"errors"

	"github.com/yexca/dltree/backend/internal/config"
	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/mega"
)

func newMegaClient(cfg config.Config, _ func(context.Context) error) (*mega.Client, downloads.MEGA) {
	return mega.NewClient(mega.Config{CommandDir: cfg.MegaCmdDir}), noTransfers{}
}

var errNoTransfers = errors.New("this build has no MEGAcmd transfer support")

type noTransfers struct{}

func (noTransfers) Get(context.Context, string, string) (downloads.GetResult, error) {
	return downloads.GetResult{}, errNoTransfers
}
func (noTransfers) CancelDownloadTo(context.Context, string) error { return nil }
func (noTransfers) CancelAllDownloads(context.Context) error       { return nil }

// megaTransfersBuilt reports that this build cannot run mega-get.
const megaTransfersBuilt = false
