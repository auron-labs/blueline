package toolhost

import (
	"blueline/internal/fonts"
	"blueline/internal/testsupport/testhome"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	remove := testhome.Set()
	// StartTurn needs a blueline-cli path; tests of the lookup itself clear this.
	if err := os.Setenv("BLUELINE_CLI", "/opt/blueline-cli"); err != nil {
		panic(err)
	}
	// The app and the CLI register the bundled Inter at startup.
	if err := fonts.Register(); err != nil {
		panic(err)
	}
	code := m.Run()
	remove()
	os.Exit(code)
}
