package tools

import (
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
	os.Setenv("HOME", home)
	// StartTurn needs a maquette-cli path; tests of the lookup itself clear this.
	os.Setenv("MAQUETTE_CLI", "/opt/maquette-cli")
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
