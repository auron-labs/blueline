// Command blueline launches the Blueline design editor and its agent tooling.
package main

import (
	"blueline/internal/applog"
	"blueline/internal/editor"
	"blueline/internal/fonts"
	"blueline/internal/loginenv"
	"context"
	"log/slog"
	"os"
	"runtime"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/logging"
	"github.com/egoist/mygo"
)

func main() {
	os.Exit(run())
}

func run() int {
	// In a browser there is no login shell, and the console keeps the log.
	if runtime.GOOS != "js" {
		loginenv.Apply()
	}
	// An empty release leaves the SDK to read SENTRY_RELEASE.
	if err := errorreport.Init(""); err != nil {
		slog.Error("error reporting is off", "error", err)
	}
	defer errorreport.Flush()
	if runtime.GOOS != "js" {
		// Launched from Finder, stderr goes nowhere; the file keeps why it
		// quit. Not stopped: a panic prints its trace after the deferred
		// calls run.
		applog.Start("blueline", mygo.IsDev())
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
