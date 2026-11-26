package fonts

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Every weight the interface asks for must come from the bundled Inter, not
// a system fallback.
func TestRegisterProvidesInter(t *testing.T) {
	if err := Register(); err != nil {
		t.Fatal(err)
	}
	for _, f := range ui.FontFamilies() {
		if f.Name == "Inter" && f.Registered {
			return
		}
	}
	t.Fatal("Inter is not among the registered families")
}

func TestStack(t *testing.T) {
	for in, want := range map[string]string{
		"":                    "",
		"Inter":               "Inter",
		"SF Pro":              "SF Pro, Inter",
		`"SF Pro", system-ui`: `"SF Pro", Inter`,
		"system-ui":           "Inter",
		"Menlo, monospace":    "Menlo, monospace",
		"Georgia, serif":      "Georgia, serif",
		"Roboto, sans-serif":  "Roboto, Inter",
	} {
		if got := Stack(in); got != want {
			t.Errorf("Stack(%q) = %q, want %q", in, got, want)
		}
	}
}
