//go:build windows

package listen

import "os/exec"

func killTree(cmd *exec.Cmd) {}
