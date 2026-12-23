//go:build !unix && !windows

package agent

import "os/exec"

func killTreeOnCancel(*exec.Cmd) {}
