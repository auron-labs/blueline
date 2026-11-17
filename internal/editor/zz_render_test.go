package editor

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"blueline/internal/fonts"

	"github.com/egoist/mygo/ui"
)

// Throwaway: renders harness views for design comparison. Not committed.
func TestZZRender(t *testing.T) {
	if err := fonts.Register(); err != nil {
		t.Fatal(err)
	}
	fx := filepath.Join("..", "..", "fixtures")
	out := os.Getenv("OUT")
	if out == "" {
		t.Skip("throwaway render")
	}
	only := os.Getenv("ONLY")
	shots := []struct {
		name string
		w, h int
		f    func(string) (func(*ui.Context), func(), error)
	}{
		{"rail", 1600, 900, HarnessRail},
		{"home", 1440, 900, HarnessHome},
		{"firstrun", 1440, 900, HarnessHomeFirstRun},
		{"inspector-project", 1600, 900, HarnessInspector("project")},
		{"editor", 1600, 900, HarnessEditor},
		{"browser", 1440, 900, HarnessBrowser(true)},
	}
	for _, s := range shots {
		if only != "" && !strings.Contains(","+only+",", ","+s.name+",") {
			continue
		}
		view, cleanup, err := s.f(fx)
		if err != nil {
			t.Fatal(err)
		}
		tt := ui.NewTester(view, s.w, s.h)
		tt.Frame()
		f, _ := os.Create(filepath.Join(out, s.name+".png"))
		png.Encode(f, tt.Image())
		f.Close()
		cleanup()
	}
}
