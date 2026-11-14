package toolhost

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points HOME at a throwaway directory. On macOS os.UserConfigDir
// ignores XDG_CONFIG_HOME and uses $HOME/Library/Application Support, so
// without this tests would read and overwrite the developer's real app state.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "maquette-test-home")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("HOME", home); err != nil {
		panic(err)
	}
	// StartTurn needs a maquette-cli path; tests of the lookup itself clear this.
	if err := os.Setenv("MAQUETTE_CLI", "/opt/maquette-cli"); err != nil {
		panic(err)
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "remove test home:", err)
	}
	os.Exit(code)
}
