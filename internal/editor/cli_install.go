package editor

// cli_install.go holds the "Command line tool" state shared by Settings and
// the dashboard: whether blueline-cli is installed for terminal use and
// matches this app. Checks and installs run off the UI thread. An install is
// a symlink in ~/.local/bin to the CLI the app ships.

import (
	"blueline/internal/buildinfo"
	"blueline/internal/hideconsole"
	"blueline/internal/toolhost"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/egoist/mygo"
)

type cliInstall struct {
	status  InstallStatus
	checked bool
	busy    bool
	err     error
	closed  bool
}

// refresh re-reads the install status in the background.
func (s *cliInstall) refresh(win *mygo.Window) {
	s.run(win, nil)
}

// install installs (or updates) the command, then re-reads the status.
func (s *cliInstall) install(win *mygo.Window) {
	s.run(win, Install)
}

func (s *cliInstall) run(win *mygo.Window, before func() error) {
	if win == nil || s.closed || s.busy {
		return
	}
	s.busy = true
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("cliInstall.run", "editor")
		var err error
		if before != nil {
			err = before()
		}
		status, statusErr := Status()
		if err == nil {
			err = statusErr
		}
		win.Update(func() {
			s.busy = false
			if s.closed {
				return
			}
			s.status, s.checked, s.err = status, true, err
		})
	}()
}

// statusLine describes the status for the Settings row.
func (s *cliInstall) statusLine() string {
	switch {
	case s.err != nil:
		return s.err.Error()
	case !s.checked:
		return "Checking…"
	case s.status.State == NotInstalled:
		return "Not installed"
	case s.status.State == Mismatched:
		return s.mismatchLine()
	}
	return "Installed"
}

func (s *cliInstall) mismatchLine() string {
	theirs := s.status.Theirs
	if theirs == "" {
		theirs = "unreadable"
	}
	return "Installed copy is " + theirs + "; this app is " + s.status.Ours
}

// needsUpdate is true only for a mismatch, the one state the dashboard flags.
func (s *cliInstall) needsUpdate() bool {
	return s.checked && s.err == nil && s.status.State == Mismatched
}

func (s *cliInstall) buttonLabel() string {
	if s.status.State == NotInstalled {
		return "Install"
	}
	return "Update"
}

// versionTimeout bounds running an installed copy to read its version.
const versionTimeout = 2 * time.Second

// InstallState is the outcome of checking the installed command.
type InstallState int

const (
	// NotInstalled means nothing is at InstallPath.
	NotInstalled InstallState = iota
	// Installed means the installed command is this app's blueline-cli.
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

// InstallPath returns ~/.local/bin/blueline-cli.
func InstallPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}
	return filepath.Join(home, ".local", "bin", toolhost.CLIName), nil
}

// Install makes InstallPath a symlink to CLIPath, replacing whatever was
// there. The link is written under a temporary name and renamed over the
// target, so the path never disappears.
func Install() error {
	target, err := toolhost.CLIPath()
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
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", toolhost.CLIName, os.Getpid()))
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return fmt.Errorf("link %s: %w", toolhost.CLIName, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("install %s: %w", toolhost.CLIName, err)
	}
	return nil
}

// OurVersion is the line `blueline-cli version` prints for this build.
func OurVersion() string { return toolhost.CLIName + " " + buildinfo.String() }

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
	want, err := toolhost.CLIPath()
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
	cmd := hideconsole.CommandContext(ctx, path, "version")
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return line
}
