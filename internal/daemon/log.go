package daemon

import (
	"blueline/internal/applog"
	"fmt"
	"os"
	"path/filepath"
)

const logName = "daemon"

// redirectLog sends the daemon's logs and fatal crash output to daemon.log in
// the app's log folder. It runs only once the daemon owns the socket, so a
// daemon that lost never rotates the owner's crash log.
func redirectLog() (stop func()) { return applog.Start(logName, false) }

// stateDir is ~/.blueline, where the daemon runs from.
func stateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}
	return filepath.Join(home, ".blueline"), nil
}

// logPath is where the daemon writes its log.
func logPath() string { return applog.Path(logName) }
