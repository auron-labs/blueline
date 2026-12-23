package editor

import (
	"blueline/internal/fonts"
	"blueline/internal/testsupport/testhome"
	"os"
	"testing"

	"github.com/auron-labs/mygo/apptest"
)

// TestMain runs the tests inside the app on mygo's fake desktop, so dialogs,
// the badge and the clipboard are real calls that tests answer and read.
func TestMain(m *testing.M) {
	remove := testhome.Set()
	if err := fonts.Register(); err != nil {
		panic(err)
	}
	// StartTurn needs a blueline-cli path; no test launches it.
	_ = os.Setenv("BLUELINE_CLI", "/opt/blueline-cli")
	code := apptest.Run(m)
	remove()
	os.Exit(code)
}
