package editor

import (
	"blueline/internal/fonts"
	"os"
	"testing"
)

// TestMain points HOME at a throwaway directory. On macOS os.UserConfigDir
// ignores XDG_CONFIG_HOME and uses $HOME/Library/Application Support, so
// without this tests would read and overwrite the developer's real app state.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "blueline-test-home")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)
	if err := fonts.Register(); err != nil {
		panic(err)
	}
	// StartTurn needs a blueline-cli path; no test launches it.
	_ = os.Setenv("BLUELINE_CLI", "/opt/blueline-cli")
	setBadge = func(int) {} // there is no Dock without a running app
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
