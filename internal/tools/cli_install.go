package tools

// cli_install.go installs maquette-cli for terminal use as a symlink in
// ~/.local/bin to the CLI the app ships, and reports whether the installed
// copy matches the app.

import (
	"context"
	"errors"
	"fmt"
	"maquette/internal/buildinfo"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// versionTimeout bounds running an installed copy to read its version.
const versionTimeout = 2 * time.Second

// InstallState is the outcome of checking the installed command.
type InstallState int

const (
	// NotInstalled means nothing is at InstallPath.
	NotInstalled InstallState = iota
	// Installed means the installed command is this app's maquette-cli.
	Installed
	// Mismatched means the installed command is another build, or does not run.
	Mismatched
)

// InstallStatus is the result of Status. Theirs is the installed copy's
// version line, empty when it could not be read; Ours is this app's.
type InstallStatus struct {
	State  InstallState
	Ours   string
	Theirs string
}

// InstallPath returns ~/.local/bin/maquette-cli.
func InstallPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}
	return filepath.Join(home, ".local", "bin", cliName), nil
}

// Install makes InstallPath a symlink to CLIPath, replacing whatever was
// there. The link is written under a temporary name and renamed over the
// target, so the path never disappears.
func Install() error {
	target, err := CLIPath()
	if err != nil {
		return err
	}
	path, err := InstallPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: ~/.local/bin is a user folder on PATH and gets ordinary permissions
		return fmt.Errorf("create install folder: %w", err)
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", cliName, os.Getpid()))
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return fmt.Errorf("link %s: %w", cliName, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("install %s: %w", cliName, err)
	}
	return nil
}

// OurVersion is the line `maquette-cli version` prints for this build.
func OurVersion() string { return cliName + " " + buildinfo.String() }

// Status compares the installed command with this app's CLI. Only the last
// step starts a process.
func Status() (InstallStatus, error) {
	ours := OurVersion()
	path, err := InstallPath()
	if err != nil {
		return InstallStatus{}, err
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return InstallStatus{State: NotInstalled, Ours: ours}, nil
	}
	if sameFile(path) {
		return InstallStatus{State: Installed, Ours: ours}, nil
	}
	theirs := runVersion(path)
	if theirs == ours {
		return InstallStatus{State: Installed, Ours: ours}, nil
	}
	return InstallStatus{State: Mismatched, Ours: ours, Theirs: theirs}, nil
}

// sameFile reports whether path resolves to the app's own CLI.
func sameFile(path string) bool {
	want, err := CLIPath()
	if err != nil {
		return false
	}
	want, err = filepath.EvalSymlinks(want)
	if err != nil {
		return false
	}
	got, err := filepath.EvalSymlinks(path)
	return err == nil && got == want
}

// runVersion returns the first line `path version` prints, or "" when it
// fails or does not finish within versionTimeout.
func runVersion(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return line
}
