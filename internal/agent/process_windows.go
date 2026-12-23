//go:build windows

package agent

import (
	"blueline/internal/hideconsole"
	"os/exec"
	"strconv"
	"time"
)

func isolateAgentProcess(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		kill := hideconsole.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		if err := kill.Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
}
