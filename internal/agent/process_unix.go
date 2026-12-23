//go:build unix

package agent

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func killTreeOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Codex may be a JS launcher; cancel its entire process group as well.
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		if err != nil {
			return fmt.Errorf("kill agent process group: %w", err)
		}
		return nil
	}
}
