// Command blueline-cli runs Blueline's headless commands. It never opens a window.
package main

import (
	"blueline/internal/cli"
	"blueline/internal/fonts"
	"context"
	"log/slog"
	"os"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

func main() {
	os.Exit(run())
}

func run() int {
	// Commands log to stderr; the daemon moves its log to a file once it runs.
	logger, _, err := logging.New(logging.Options{Development: true, Level: slog.LevelInfo})
	if err != nil {
		slog.Error("command logging falls back to plain text", "error", err)
	} else {
		slog.SetDefault(logger)
	}
	// An empty release leaves the SDK to read SENTRY_RELEASE.
	if err := errorreport.Init("", errorreport.Tracing(1)); err != nil {
		slog.Error("error reporting is off", "error", err)
	}
	defer errorreport.Flush()
	defer errorreport.RecoverAndRepanic()
	// Renders and measurements must match the editor's, which ships these.
	if err := fonts.Register(); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "fonts.register", "cli", err)
	}
	return cli.Run(os.Args[1:])
}
