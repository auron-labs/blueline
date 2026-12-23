package cli

import (
	"blueline/internal/daemon/server"
	"blueline/internal/testsupport/testhome"
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	// The fake agent harness is this binary, started by a script named codex.
	if scenario := os.Getenv(fakeCodexEnv); scenario != "" {
		os.Exit(runFakeCodex(scenario, os.Args[1:]))
	}
	// A spawned daemon is this binary started with `daemon run`. Its
	// extension API takes any free port, never the developer's app's.
	if len(os.Args) == 3 && os.Args[1] == "daemon" && os.Args[2] == "run" {
		if err := server.Run("127.0.0.1:0"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	remove := testhome.Set()
	code := m.Run()
	remove()
	os.Exit(code)
}
