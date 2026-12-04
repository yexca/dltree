//go:build unix

package mega

import (
	"errors"
	"syscall"
)

// processGone reports that no process has the pid.
func processGone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
