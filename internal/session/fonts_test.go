package session

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func installedFamily(t *testing.T) string {
	t.Helper()
	families := ui.FontFamilies()
	if len(families) == 0 {
		t.Skip("no fonts installed")
	}
	return families[0].Name
}

func TestFontAvailability(t *testing.T) {
	installed := installedFamily(t)
	for _, family := range []string{installed, strings.ToUpper(installed), " " + installed + " ", "sans-serif", "system-ui", "monospace", ""} {
		if !fontAvailable(family) {
			t.Errorf("%q reported missing", family)
		}
	}
	if fontAvailable("Nonexistent Sans") {
		t.Error("a made-up family reported installed")
	}
}

func TestMissingFontNamesTheRequestedFamilyAndFallback(t *testing.T) {
	installed := installedFamily(t)
	cases := []struct {
		value, family, fallback string
		missing                 bool
	}{
		{value: installed},
		{value: ""},
		{value: "Nonexistent Sans", family: "Nonexistent Sans", fallback: "the system font", missing: true},
		{value: `"Nonexistent Sans", sans-serif`, family: "Nonexistent Sans", fallback: "the system font", missing: true},
		{value: "Nonexistent Sans, " + installed, family: "Nonexistent Sans", fallback: installed, missing: true},
		{value: installed + ", Nonexistent Sans"},
	}
	for _, tc := range cases {
		family, missing := MissingFont(tc.value)
		if family != tc.family || missing != tc.missing {
			t.Errorf("%q: got %q missing=%v", tc.value, family, missing)
		}
		if missing && FontFallbackName(tc.value) != tc.fallback {
			t.Errorf("%q: fallback %q, want %q", tc.value, FontFallbackName(tc.value), tc.fallback)
		}
	}
}
