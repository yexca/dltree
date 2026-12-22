//go:build !unix

package mega

import "os/exec"

// ownProcessGroup is never reached on Windows, where no command runs
// (Unsupported): a context cancel would kill the command's own process only.
func ownProcessGroup(cmd *exec.Cmd) {}
