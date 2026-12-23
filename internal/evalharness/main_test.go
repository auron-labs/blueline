package evalharness

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points HOME at a throwaway directory, so the version history the
// runs record stays out of the developer's real app state.
func TestMain(m *testing.M) {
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
