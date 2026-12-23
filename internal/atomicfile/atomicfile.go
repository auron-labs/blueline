// Package atomicfile replaces files so that a reader, or the next run after a
// crash, sees either the old content or the new, never part of either.
package atomicfile

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// WriteFile replaces path with data through a temporary file in the same
// directory. As with os.WriteFile, a new file gets perm and an existing one
// keeps its permissions.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = root.Close() }()
	return replace(root, filepath.Base(path), data, perm)
}

// WriteFileIn is WriteFile for name inside root, never reaching outside it.
func WriteFileIn(root *os.Root, name string, data []byte, perm os.FileMode) error {
	if info, err := root.Stat(name); err == nil {
		perm = info.Mode().Perm()
	}
	return replace(root, name, data, perm)
}

func replace(root *os.Root, name string, data []byte, perm os.FileMode) error {
	temp := filepath.Join(filepath.Dir(name), ".blueline-"+rand.Text())
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = root.Remove(temp) }()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err == nil {
		err = root.Chmod(temp, perm)
	}
	if err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	if err := root.Rename(temp, name); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}

// WriteJSON replaces path with v as indented JSON ending in a newline.
func WriteJSON(path string, v any, perm os.FileMode) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	return WriteFile(path, append(data, '\n'), perm)
}
