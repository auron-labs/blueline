// Package hideconsole starts console programs from the GUI app without
// flashing a terminal window on Windows. Start every child process here; the
// lint rules in .golangci/rules.go reject exec.Command elsewhere.
package hideconsole

import (
	"context"
	"os/exec"
)

// CommandContext is exec.CommandContext with the console window hidden.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: callers choose the program
	hide(cmd)
	return cmd
}

// Command is exec.Command with the console window hidden, for a child that
// must run after every context it could take has ended.
func Command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...) //nolint:gosec,noctx // G204: callers choose the program; noctx: Command is for when no context is live
	hide(cmd)
	return cmd
}
