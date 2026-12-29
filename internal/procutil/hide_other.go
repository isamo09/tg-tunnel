//go:build !windows

package procutil

import "os/exec"

func HideConsole(cmd *exec.Cmd) {}
