//go:build windows

package hideconsole

import (
	"os/exec"
	"syscall"
)

// createNoWindow stops a console-subsystem child from flashing a terminal
// when the parent is a GUI process with no console of its own.
const createNoWindow = 0x08000000

// hide adds to the command's process attributes, so a caller may set others
// before or after.
func hide(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
