package utils

import (
	"os/exec"
	"syscall"
)

// HideWindow sets the CREATE_NO_WINDOW flag on a command so it doesn't
// pop up a console window on Windows.
func HideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags = 0x08000000 // CREATE_NO_WINDOW
}
