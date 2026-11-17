package cli

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points HOME at a throwaway directory. On macOS os.UserConfigDir
// ignores XDG_CONFIG_HOME and uses $HOME/Library/Application Support, so
// without this tests would read and overwrite the developer's real app state.
func TestMain(m *testing.M) {
	// The fake agent harness is this binary, started by a script named codex.
	if scenario := os.Getenv(fakeCodexEnv); scenario != "" {
		os.Exit(runFakeCodex(scenario, os.Args[1:]))
	}
	// A spawned daemon is this binary started with `daemon run`.
	if len(os.Args) == 3 && os.Args[1] == "daemon" && os.Args[2] == "run" {
		os.Exit(Run(os.Args[1:]))
	}
	home, err := os.MkdirTemp("", "blueline-test-home")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("HOME", home); err != nil {
		panic(err)
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}
