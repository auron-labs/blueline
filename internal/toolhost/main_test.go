package toolhost

import (
	"blueline/internal/fonts"
	"fmt"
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
	if err := os.Setenv("HOME", home); err != nil {
		panic(err)
	}
	// StartTurn needs a blueline-cli path; tests of the lookup itself clear this.
	if err := os.Setenv("BLUELINE_CLI", "/opt/blueline-cli"); err != nil {
		panic(err)
	}
	// The app and the CLI register the bundled Inter at startup.
	if err := fonts.Register(); err != nil {
		panic(err)
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "remove test home:", err)
	}
	os.Exit(code)
}
