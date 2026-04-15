//go:build !windows

package security

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
