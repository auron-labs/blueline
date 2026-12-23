package editor

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"blueline/internal/testsupport/testhome"
	"os"
	"path/filepath"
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

func parseFixture(t *testing.T, name string) *ble.Document {
	t.Helper()
	f, err := os.Open(filepath.Join("../../fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	d, err := ble.Parse(f, "../../fixtures")
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return d
}

func must(b []byte, err error) string {
	if err != nil {
		panic(err)
	}
	return string(b)
}
