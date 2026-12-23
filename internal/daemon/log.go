package daemon

import (
	"blueline/internal/applog"
)

const logName = "daemon"

// redirectLog sends the daemon's logs and fatal crash output to daemon.log in
// the app's log folder. It runs only once the daemon owns the socket, so a
// daemon that lost never rotates the owner's crash log.
func redirectLog() (stop func()) { return applog.Start(logName, false) }

// logPath is where the daemon writes its log.
func logPath() string { return applog.Path(logName) }
