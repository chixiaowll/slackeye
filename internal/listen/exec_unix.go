//go:build !windows

package listen

import (
	"os/exec"
	"syscall"
)

// killTree makes a timeout kill the whole process group, not just /bin/sh,
// so children (sleep, curl, ...) cannot outlive it and hold the pipes open.
func killTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
