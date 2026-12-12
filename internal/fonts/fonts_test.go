package fonts

import (
	"sync"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

var registerTestFonts struct {
	once sync.Once
	err  error
}

func registerFonts(t *testing.T) {
	t.Helper()
	registerTestFonts.once.Do(func() { registerTestFonts.err = Register() })
	if registerTestFonts.err != nil {
		t.Fatal(registerTestFonts.err)
	}
}

// Every weight the interface asks for must come from the bundled Inter, not
// a system fallback.
func TestRegisterProvidesInter(t *testing.T) {
	registerFonts(t)
	for _, f := range ui.FontFamilies() {
		if f.Name == "Inter" && f.Registered {
			return
		}
	}
	t.Fatal("Inter is not among the registered families")
}

// Inter's italic faces have their own metrics. When they are missing the
// Linux text engine falls back to slanting the upright face, whose advances
// stay the upright face's.
func TestRegisterProvidesInterItalics(t *testing.T) {
	registerFonts(t)
	font := style.Of(style.Font("Inter"), style.FontSize(20), style.FontWeight(700))
	upright := ui.ShapeText("abcdefghijklmnopqrstuvwxyz", font, 0).Width
	italic := ui.ShapeText("abcdefghijklmnopqrstuvwxyz", style.Of(font, style.Italic(true)), 0).Width
	if italic == upright {
		t.Fatalf("italic width = %v, the upright face's; Inter's italic faces are not registered", italic)
	}
}

func TestStack(t *testing.T) {
	for in, want := range map[string]string{
		"":                            "",
		"Inter":                       "Inter",
		"SF Pro":                      "SF Pro, Inter",
		`"SF Pro", system-ui`:         `"SF Pro", Inter`,
		"system-ui":                   "Inter",
		"Menlo, monospace":            "Menlo, monospace",
		"Georgia, serif":              "Georgia, serif",
		"Roboto, sans-serif":          "Roboto, Inter",
		"Inter Variable":              "Inter Variable, Inter",
		`"Geist Variable", system-ui`: `"Geist Variable", Geist, Inter`,
	} {
		if got := Stack(in); got != want {
			t.Errorf("Stack(%q) = %q, want %q", in, got, want)
		}
	}
}
