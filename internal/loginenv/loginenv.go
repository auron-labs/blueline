// Package loginenv gives a Finder- or Dock-launched app the environment the
// user's terminal would have. launchd starts apps with a minimal environment
// (PATH=/usr/bin:/bin:/usr/sbin:/sbin), so tools installed by Homebrew, mise,
// npm and the like cannot be found.
package loginenv

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	startMarker = "__BLUELINE_ENV_START__"
	endMarker   = "__BLUELINE_ENV_END__"
	timeout     = 4 * time.Second
	launchdPath = "/usr/bin:/bin:/usr/sbin:/sbin"
)

// Apply sets the login shell's environment on this process when it looks
// launched by launchd. It never fails: on any error the environment is kept.
func Apply() {
	if os.Getenv("PATH") != launchdPath {
		return
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, shellArgs(shell)...) //nolint:gosec // G204: runs the user's login shell on purpose
	cmd.Stdin = nil
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return
	}
	env := Parse(out)
	// A login shell may only print the markers; require a plausible PATH.
	if env["PATH"] == "" {
		return
	}
	for _, key := range []string{"PATH", "LANG", "LC_ALL", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		if v, ok := env[key]; ok && v != "" {
			_ = os.Setenv(key, v)
		}
	}
}

// shellArgs runs `env -0` between markers in a login shell. Fish rejects -i
// without a terminal; other shells need -i so that rc files such as ~/.zshrc
// (where PATH is often set) are read.
func shellArgs(shell string) []string {
	script := "printf '%s' " + startMarker + "; env -0; printf '%s' " + endMarker
	if filepath.Base(shell) == "fish" {
		return []string{"-l", "-c", script}
	}
	return []string{"-l", "-i", "-c", script}
}

// Parse extracts NAME=value pairs from the NUL-separated block between the
// markers, ignoring any output the shell's startup files printed around it.
func Parse(out []byte) map[string]string {
	env := map[string]string{}
	start := bytes.LastIndex(out, []byte(startMarker))
	if start < 0 {
		return env
	}
	block := out[start+len(startMarker):]
	end := bytes.Index(block, []byte(endMarker))
	if end < 0 {
		return env
	}
	for _, entry := range strings.Split(string(block[:end]), "\x00") {
		if k, v, ok := strings.Cut(entry, "="); ok && k != "" {
			env[k] = v
		}
	}
	return env
}
