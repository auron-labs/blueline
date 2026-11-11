package editor

// cli_install.go holds the "Command line tool" state shared by Settings and
// the dashboard: whether maquette-cli is installed for terminal use and
// matches this app. Checks and installs run off the UI thread.

import (
	"maquette/internal/errreport"
	"maquette/internal/tools"

	"github.com/egoist/mygo"
)

type cliInstall struct {
	status  tools.InstallStatus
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
	s.run(win, tools.Install)
}

func (s *cliInstall) run(win *mygo.Window, before func() error) {
	if win == nil || s.closed || s.busy {
		return
	}
	s.busy = true
	go func() {
		defer errreport.Recover()
		var err error
		if before != nil {
			err = before()
		}
		status, statusErr := tools.Status()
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
	case s.status.State == tools.NotInstalled:
		return "Not installed"
	case s.status.State == tools.Mismatched:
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
	return s.checked && s.err == nil && s.status.State == tools.Mismatched
}

func (s *cliInstall) buttonLabel() string {
	if s.status.State == tools.NotInstalled {
		return "Install"
	}
	return "Update"
}
