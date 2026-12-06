//go:build !windows

package editor

import "os/exec"

func hideConsole(*exec.Cmd) {}
