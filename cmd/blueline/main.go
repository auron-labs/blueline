// Command blueline launches the Blueline design editor and its agent tooling.
package main

import (
	"blueline/internal/applog"
	"blueline/internal/editor"
	"blueline/internal/fonts"
	"blueline/internal/loginenv"
	"blueline/internal/perf"
	"context"
	"log/slog"
	"os"
	"runtime"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

func main() {
	os.Exit(run())
}

func run() int {
	// Before error reporting starts, which reads its settings from the
	// environment.
	loginenv.Apply()
	// An empty release leaves the SDK to read SENTRY_RELEASE.
	reportingErr := errorreport.Init("", errorreport.Tracing(1))
	defer errorreport.Flush()
	// In a browser the console keeps the log.
	if runtime.GOOS != "js" {
		perf.Start()
		// Launched from Finder, stderr goes nowhere; the file keeps why it
		// quit. Not stopped: a panic prints its trace after the deferred
		// calls run.
		applog.Start("blueline", mygo.IsDev())
	}
	// Logged only now that the log file is open.
	if reportingErr != nil {
		slog.Error("error reporting is off", "error", reportingErr)
	} else if !errorreport.Configured() {
		slog.Warn("error reporting is off: no SENTRY_DSN was linked into this build or set")
	}
	defer errorreport.RecoverAndRepanic()
	// Without its own fonts the interface falls back to the system's, which
	// measure differently on each platform.
	var notice string
	if err := fonts.Register(); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "fonts.register", "main", err)
		notice = "Blueline's fonts did not load, so text may look different. Restart the app; if it persists, reinstall."
	}

	if err := editor.Run(notice); err != nil {
		slog.Error("editor stopped", "error", err)
		return 1
	}
	return 0
}
