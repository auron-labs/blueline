package domimport

import (
	"slices"
	"testing"
)

func TestImportedFontFamily(t *testing.T) {
	installed := func(names ...string) func(string) bool {
		return func(f string) bool { return slices.Contains(names, f) }
	}
	const system = `-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif`
	for _, tc := range []struct {
		name, css string
		have      func(string) bool
		want      string
	}{
		{"system stack uses the installed stand-in for Arial", system, installed("Liberation Sans", "DejaVu Sans"), "Liberation Sans"},
		{"system stack prefers an installed named family", system, installed("Roboto", "Liberation Sans"), "Roboto"},
		{"system stack with nothing installed keeps the keyword", system, installed("DejaVu Sans"), "-apple-system"},
		{"monospace stack", `ui-monospace, SFMono-Regular, "Liberation Mono", monospace`, installed("Liberation Mono"), "Liberation Mono"},
		{"named first family is kept even when missing", `Inter, Arial, sans-serif`, installed("Liberation Sans"), "Inter"},
		{"empty", "", installed(), ""},
	} {
		if got := importedFontFamily(tc.css, tc.have); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestBoxShadowsReadNegativeAndRelativeLengths(t *testing.T) {
	got := boxShadows(`-2px 1em 4px rgba(0, 0, 0, 0.5), inset 0 0 0 1px #fff`)
	if len(got) != 2 {
		t.Fatalf("shadows = %v", got)
	}
	outer := got[0].(map[string]any)
	if offset := outer["offset"].(map[string]any); offset["x"] != -2.0 || offset["y"] != 16.0 || outer["blur"] != 4.0 {
		t.Errorf("outer shadow = %v", outer)
	}
	if inner := got[1].(map[string]any); inner["shadowType"] != "inner" || inner["spread"] != 1.0 {
		t.Errorf("inner shadow = %v", inner)
	}
}
