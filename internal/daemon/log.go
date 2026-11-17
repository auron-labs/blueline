package daemon

import (
	"blueline/internal/errreport"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
)

// redirectLog sends the standard log and fatal crash output to
// ~/.blueline/daemon.log, keeping the previous run's as daemon.log.1, and
// returns the function that restores them. It runs only once the daemon owns
// the socket, so a daemon that lost never rotates the owner's log. A log that
// cannot be opened leaves the output where it was.
func redirectLog() (restore func()) {
	f, err := openLog()
	if err != nil {
		errreport.Capture(err)
		log.Print(err)
		return func() {}
	}
	errreport.SetLogOutput(f)
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		log.Printf("daemon: crash output: %v", err)
	}
	return func() {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		errreport.SetLogOutput(os.Stderr)
		_ = f.Close()
	}
}

// stateDir is ~/.blueline, where the daemon keeps its log and runs from.
func stateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}
	return filepath.Join(home, ".blueline"), nil
}

// logPath is where the daemon writes its log.
func logPath() string {
	dir, _ := stateDir()
	return filepath.Join(dir, "daemon.log")
}

func openLog() (*os.File, error) {
	dir, err := stateDir()
	if err != nil {
		return nil, fmt.Errorf("daemon log: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("daemon log: %w", err)
	}
	path := logPath()
	if err := os.Rename(path, path+".1"); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("daemon log: rotate: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // the daemon's own log under the home folder
	if err != nil {
		return nil, fmt.Errorf("daemon log: %w", err)
	}
	return f, nil
}
