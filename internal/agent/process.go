package agent

import (
	"os/exec"
	"time"
)

// isolateAgentProcess makes cancelling cmd end the agent and every process it
// started, and bounds how long Wait then waits for its output.
func isolateAgentProcess(cmd *exec.Cmd) {
	killTreeOnCancel(cmd)
	cmd.WaitDelay = 2 * time.Second
}
