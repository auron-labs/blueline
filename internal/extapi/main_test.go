package extapi

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain points HOME and the config folder at a throwaway directory, so the
// pairing key and project registry are never the developer's own.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "blueline-test-home")
	if err != nil {
		panic(err)
	}
	for k, v := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config")} {
		if err := os.Setenv(k, v); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "remove test home:", err)
	}
	os.Exit(code)
}
