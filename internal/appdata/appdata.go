// Package appdata locates Blueline's per-user files and writes them atomically.
package appdata

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/auron-labs/mygo-framework/v2/datadir"
)

// Dir returns the folder holding Blueline's per-user files, under the
// operating system's configuration directory. It is not created.
func Dir() (string, error) {
	dir, err := datadir.Default("blueline")
	if err != nil {
		return "", fmt.Errorf("find Blueline's folder: %w", err)
	}
	return dir, nil
}

// HistoryDir returns the folder holding the saved versions of designs, which
// the app and the headless commands share. It is not created.
func HistoryDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "History"), nil
}

// MoveHistory moves the history folder from legacy, where earlier releases
// kept it, to HistoryDir. It does nothing when legacy is missing or HistoryDir
// exists, which includes both being the same folder on a case-insensitive
// volume.
func MoveHistory(legacy string) error {
	dir, err := HistoryDir()
	if err != nil {
		return err
	}
	if _, err := os.Stat(legacy); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("check the old history folder: %w", err)
	}
	if _, err := os.Stat(dir); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("check the history folder: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return fmt.Errorf("create the history folder's parent: %w", err)
	}
	if err := os.Rename(legacy, dir); err != nil {
		return fmt.Errorf("move the history folder: %w", err)
	}
	return nil
}

// WriteFileAtomic replaces path through a temporary file in the same
// directory, so an interrupted write leaves the previous content intact.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".blueline-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err == nil {
		err = os.Chmod(f.Name(), perm)
	}
	if err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}
