//go:build !windows

package hideconsole

import "os/exec"

func hide(*exec.Cmd) {}
