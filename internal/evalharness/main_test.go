package evalharness

import (
	"blueline/internal/testsupport/testhome"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	remove := testhome.Set()
	code := m.Run()
	remove()
	os.Exit(code)
}
