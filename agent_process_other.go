//go:build !unix && !windows

package main

import (
	"os/exec"
	"time"
)

func isolateAgentProcess(cmd *exec.Cmd) { cmd.WaitDelay = 2 * time.Second }
