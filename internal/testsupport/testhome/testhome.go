// Package testhome gives a test binary a throwaway home folder, so its tests
// never read or write the per-user folders of the person running them: the
// app data, caches, logs and project locks Blueline keeps there.
package testhome

import (
	"fmt"
	"os"
	"path/filepath"
)

// Set points the home folder and every per-user folder under it at a new
// temporary folder, for a TestMain to call before m.Run. It returns the
// function that removes the folder.
func Set() (remove func()) {
	home, err := os.MkdirTemp("", "blueline-test-home")
	if err != nil {
		panic(err)
	}
	for key, value := range map[string]string{
		"HOME":        home,
		"USERPROFILE": home,
		// Windows resolves os.UserConfigDir and os.UserCacheDir from these, not the home folder.
		"APPDATA":      filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA": filepath.Join(home, "AppData", "Local"),
	} {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}
	// Unset, the XDG folders follow HOME, also when a test points HOME
	// somewhere else.
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"} {
		if err := os.Unsetenv(key); err != nil {
			panic(err)
		}
	}
	return func() {
		if err := os.RemoveAll(home); err != nil {
			fmt.Fprintln(os.Stderr, "remove the test home folder:", err)
		}
	}
}
