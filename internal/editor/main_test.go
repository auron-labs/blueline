package editor

import (
	"blueline/internal/fonts"
	"blueline/internal/testsupport/testhome"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	remove := testhome.Set()
	if err := fonts.Register(); err != nil {
		panic(err)
	}
	// StartTurn needs a blueline-cli path; no test launches it.
	_ = os.Setenv("BLUELINE_CLI", "/opt/blueline-cli")
	code := m.Run()
	remove()
	os.Exit(code)
}
