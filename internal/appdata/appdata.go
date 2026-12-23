// Package appdata locates Blueline's per-user folders. Nothing here creates
// them.
package appdata

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/auron-labs/mygo/framework/datadir"
)

const name = "blueline"

// Dir returns the folder holding Blueline's per-user files, under the
// operating system's configuration directory.
func Dir() (string, error) {
	dir, err := datadir.Default(name)
	if err != nil {
		return "", fmt.Errorf("find Blueline's folder: %w", err)
	}
	return dir, nil
}

// CacheDir returns the folder holding what Blueline downloads and can fetch
// again, under the operating system's cache directory.
func CacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find the cache folder: %w", err)
	}
	return filepath.Join(dir, name), nil
}

// RuntimeDir returns ~/.blueline, which holds the app's tool socket and is
// the background process's working folder.
func RuntimeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}
	return filepath.Join(home, ".blueline"), nil
}

// HistoryDir returns the folder holding the saved versions of designs, which
// the app and the headless commands share, one PathKey folder per design.
func HistoryDir() (string, error) { return sub("History") }

// ConversationsDir returns the folder holding the Agent panel's saved
// conversations, one PathKey folder per project or standalone design.
func ConversationsDir() (string, error) { return sub("conversations") }

// LocksDir returns the folder holding the project locks, one PathKey file per
// project.
func LocksDir() (string, error) { return sub("locks") }

func sub(folder string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, folder), nil
}

// PathKey names the folder or file that holds what Blueline keeps for path.
// It hashes path as given, so callers that must agree on a key pass the same
// spelling of the path. The folders already on disk depend on the key, so it
// must not change.
func PathKey(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:16])
}
