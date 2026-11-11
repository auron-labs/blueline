// Package appdata locates Maquette's per-user files and writes them atomically.
package appdata

import (
	"os"
	"path/filepath"
)

// Dir returns the folder holding Maquette's per-user files, under the
// operating system's configuration directory. It is not created.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "maquette"), nil
}

// WriteFileAtomic replaces path through a temporary file in the same
// directory, so an interrupted write leaves the previous content intact.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".maquette-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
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
		return err
	}
	return os.Rename(f.Name(), path)
}
