// Package applog keeps a process's standard log and fatal crash output in a
// file under ~/.blueline.
package applog

import (
	"blueline/internal/errreport"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
)

// Path is where the log called name is written.
func Path(name string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}
	return filepath.Join(home, ".blueline", name), nil
}

// Redirect sends the standard log and fatal crash output to the log called
// name, keeping the previous run's as name.1, and returns the function that
// restores them. A log that cannot be opened leaves the output where it was.
func Redirect(name string) (restore func()) {
	f, err := open(name)
	if err != nil {
		errreport.Capture(err)
		log.Print(err)
		return func() {}
	}
	errreport.SetLogOutput(f)
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		log.Printf("%s: crash output: %v", name, err)
	}
	return func() {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		errreport.SetLogOutput(os.Stderr)
		_ = f.Close()
	}
}

func open(name string) (*os.File, error) {
	path, err := Path(name)
	if err != nil {
		return nil, fmt.Errorf("log %s: %w", name, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("log %s: %w", name, err)
	}
	if err := os.Rename(path, path+".1"); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("log %s: rotate: %w", name, err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // the app's own log under the home folder
	if err != nil {
		return nil, fmt.Errorf("log %s: %w", name, err)
	}
	return f, nil
}
