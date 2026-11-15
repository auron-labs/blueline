//go:build windows

package agent

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// createNoWindow stops a console-subsystem child from allocating a console
// window when the parent is a GUI process with no console of its own.
const createNoWindow = 0x08000000

func isolateAgentProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	cmd.Cancel = func() error {
		kill := exec.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
		if err := kill.Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
}
