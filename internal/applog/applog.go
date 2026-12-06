// Package applog sends a process's logs and fatal crash output to Blueline's
// folder in the operating system's log location.
package applog

import (
	"context"
	"encoding/json"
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
// Logs also go to stderr. In development the crash output stays there too. It returns the function that puts them
// back on stderr. A log that cannot be opened leaves output on stderr.
func Start(name string, dev bool) (stop func()) {
	dir, err := Dir()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "logs.locate", "applog", err)
		return func() {}
	}
	options := logging.DefaultOptions(dev, dir)
	options.Filename = name + ".log"
	// A development build is still a GUI process whose stderr goes nowhere
	// on Windows and when launched from a desktop, so it logs to the file too.
	options.Development = false
	baseLevel = options.Level
	level.Set(baseLevel)
	// The handler writes everything; level, which SetDebug moves, decides what reaches it.
	options.Level = slog.LevelDebug
	logger, file, err := logging.New(options)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "logs.open", "applog", err)
		return func() {}
	}
	logger = slog.New(levelHandler{logger.Handler()})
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

var (
	level     slog.LevelVar
	baseLevel = slog.LevelInfo
)

// SetDebug turns debug records on or off in the log Start opened, without
// restarting. Off returns to Start's level: debug in development, info
// otherwise.
func SetDebug(on bool) {
	if on {
		level.Set(slog.LevelDebug)
	} else {
		level.Set(baseLevel)
	}
}

type levelHandler struct{ slog.Handler }

func (h levelHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= level.Level() }

func (h levelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return levelHandler{h.Handler.WithAttrs(attrs)}
}

func (h levelHandler) WithGroup(name string) slog.Handler {
	return levelHandler{h.Handler.WithGroup(name)}
}

// JSON logs v as JSON, encoded only when the record is written.
type JSON struct{ V any }

// LogValue encodes v.
func (j JSON) LogValue() slog.Value {
	raw, err := json.Marshal(j.V)
	if err != nil {
		return slog.StringValue(fmt.Sprintf("%+v (not JSON: %v)", j.V, err))
	}
	return slog.StringValue(string(raw))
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
