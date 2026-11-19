package daemon

import (
	"blueline/internal/applog"
	"fmt"
	"os"
	"path/filepath"
)

const logName = "daemon.log"

// redirectLog sends the standard log and fatal crash output to
// ~/.blueline/daemon.log. It runs only once the daemon owns the socket, so a
// daemon that lost never rotates the owner's log.
func redirectLog() (restore func()) { return applog.Redirect(logName) }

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
	return filepath.Join(dir, logName)
}
