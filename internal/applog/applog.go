// Package applog sends a process's logs and fatal crash output to Blueline's
// folder in the operating system's log location.
package applog

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/auron-labs/mygo-framework/v2/datadir"
	"github.com/auron-labs/mygo-framework/v2/logging"
)

// Dir is where the app writes its logs: ~/Library/Logs/blueline on macOS,
// %LocalAppData%\blueline\Logs on Windows and $XDG_STATE_HOME/blueline on
// Linux. It is not created.
func Dir() (string, error) {
	dir, err := datadir.Logs("blueline")
	if err != nil {
		return "", fmt.Errorf("find the log folder: %w", err)
	}
	return dir, nil
}

// Path is the log file Start(name) writes. It is empty when the log folder
// cannot be found.
func Path(name string) string {
	dir, err := Dir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, name+".log")
}

// Start sends slog to name.log in Dir, rotated by size, and fatal crash output
// to name-crash.log beside it, keeping the previous run's as name-crash.log.1.
// In development both stay on stderr. It returns the function that puts them
// back on stderr. A log that cannot be opened leaves output on stderr.
func Start(name string, dev bool) (stop func()) {
	dir, err := Dir()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "logs.locate", "applog", err)
		return func() {}
	}
	options := logging.DefaultOptions(dev, dir)
	options.Filename = name + ".log"
	logger, file, err := logging.New(options)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "logs.open", "applog", err)
		return func() {}
	}
	// Logs used to be written to ~/.blueline; nothing writes those files now.
	if home, err := os.UserHomeDir(); err == nil {
		old := filepath.Join(home, ".blueline", name+".log")
		_ = os.Remove(old)
		_ = os.Remove(old + ".1")
	}
	previous := slog.Default()
	slog.SetDefault(logger)
	var crash io.Closer
	if !dev {
		crash = openCrash(filepath.Join(dir, name+"-crash.log"))
	}
	return func() {
		if crash != nil {
			_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
			_ = crash.Close()
		}
		slog.SetDefault(previous)
		_ = file.Close()
	}
}

// openCrash points fatal crash output at path, which a panic's trace reaches
// even after the deferred calls have run. It returns nil when the file cannot
// be opened.
func openCrash(path string) io.Closer {
	f, err := rotateAndOpen(path)
	if err == nil {
		err = debug.SetCrashOutput(f, debug.CrashOptions{})
		if err != nil {
			_ = f.Close()
		}
	}
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "logs.crash_output", "applog", err)
		return nil
	}
	return f
}

func rotateAndOpen(path string) (*os.File, error) {
	if err := os.Rename(path, path+".1"); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("rotate %s: %w", filepath.Base(path), err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // the app's own log folder
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	return f, nil
}
