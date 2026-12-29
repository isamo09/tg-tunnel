//go:build windows

package procutil

import (
	"os/exec"
	"syscall"
)

// HideConsole is only for non-interactive helper commands, not the CLI or GUI.
func HideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= 0x08000000 // CREATE_NO_WINDOW
}
