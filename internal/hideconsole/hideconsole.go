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
