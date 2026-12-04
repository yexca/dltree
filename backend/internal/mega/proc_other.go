//go:build !unix

package mega

import "os/exec"

// ownProcessGroup leaves cmd as it is: outside Unix, a context cancel kills
// the command's own process only.
func ownProcessGroup(cmd *exec.Cmd) {}
