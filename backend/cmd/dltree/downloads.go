package main

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/mega"
)

// megaGetResolves reports whether mega-get resolves the way internal/mega
// looks commands up: in DLTREE_MEGACMD_DIR when set (a regular, executable
// file), else in PATH; never where internal/mega runs no command. Downloads
// are unavailable while it does not.
func megaGetResolves(commandDir string) func() error {
	return func() error {
		if reason := mega.Unsupported(); reason != "" {
			return downloads.UnavailableError(reason)
		}
		if commandDir == "" {
			_, err := exec.LookPath("mega-get")
			return err
		}
		fi, err := os.Stat(filepath.Join(commandDir, "mega-get"))
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
			return errors.New("mega-get is not an executable file")
		}
		return nil
	}
}

// megaHandler serves /api/mega/ for c.
func megaHandler(c *mega.Client) http.Handler { return mega.NewHandler(c) }
