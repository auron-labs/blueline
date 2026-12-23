package extapi

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func keyPath() (string, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "extension-key"), nil
}

// readKey returns the stored pairing key, or fs.ErrNotExist.
func readKey() (string, error) {
	path, err := keyPath()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(path) //nolint:gosec // path is the app's own key file
	if err != nil {
		return "", fmt.Errorf("read pairing key: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}

// Key returns the pairing key the browser extension sends, creating it on
// first use. The app and the daemon share the file.
func Key() (string, error) {
	key, err := readKey()
	if errors.Is(err, fs.ErrNotExist) {
		return NewKey()
	}
	return key, err
}

// NewKey replaces the pairing key, so an extension holding the old one stops
// being accepted. A running API reads the file on every request.
func NewKey() (string, error) {
	path, err := keyPath()
	if err != nil {
		return "", err
	}
	// 32 random bytes in hex, as docs/plans/browser-extension.md specifies.
	var raw [32]byte
	_, _ = rand.Read(raw[:]) // never fails since Go 1.24
	key := hex.EncodeToString(raw[:])
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("save pairing key: %w", err)
	}
	// atomicfile keeps a replaced file's permissions; a new key is private
	// whatever the old file allowed.
	if err := os.Chmod(path, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("save pairing key: %w", err)
	}
	if err := atomicfile.WriteFile(path, []byte(key), 0o600); err != nil {
		return "", fmt.Errorf("save pairing key: %w", err)
	}
	return key, nil
}
