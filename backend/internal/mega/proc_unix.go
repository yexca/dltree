//go:build unix

package mega

import (
	"os/exec"
	"syscall"
)

// ownProcessGroup starts cmd in a process group of its own and makes a
// context cancel kill the whole group. Each mega-* command is a bash script
// that runs mega-exec as a child, so killing only the script would leave
// mega-exec running. MEGAcmd's server is not in the group: mega-exec starts
// it with setsid.
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
