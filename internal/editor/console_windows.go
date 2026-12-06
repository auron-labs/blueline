//go:build windows

package editor

import (
	"os/exec"
	"syscall"
)

// createNoWindow stops a console-subsystem child from flashing a terminal
// when the parent is a GUI process with no console of its own.
const createNoWindow = 0x08000000

func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
