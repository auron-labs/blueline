//go:build harness

package editor

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Throwaway: renders harness views for design comparison. Not committed.
func TestZZRender(t *testing.T) {
	fx := filepath.Join("..", "..", "fixtures")
	out := os.Getenv("OUT")
	if out == "" {
		t.Skip("throwaway render")
	}
	only := os.Getenv("ONLY")
	shots := []struct {
		name string
		w, h int
		f    func(string) (func(), func(), error)
	}{
		{"sidebar", 1440, 900, harnessSidebar},
		{"home", 1440, 900, harnessHome},
		{"firstrun", 1440, 900, harnessHomeFirstRun},
		{"inspector-project", 1600, 900, harnessInspector("project")},
		{"editor", 1600, 900, harnessEditor},
		{"browser", 1440, 900, harnessBrowser(true)},
	}
	for _, s := range shots {
		if only != "" && !strings.Contains(","+only+",", ","+s.name+",") {
			continue
		}
		view, cleanup, err := s.f(fx)
		if err != nil {
			t.Fatal(err)
		}
		tt := newTester(view, float32(s.w), float32(s.h))
		tt.Frame()
		f, _ := os.Create(filepath.Join(out, s.name+".png")) //nolint:gosec // G703: artifact file under the render out dir
		_ = png.Encode(f, tt.Image())
		_ = f.Close()
		cleanup()
	}
}
