package fonts

import (
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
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
		if !Available(family) {
			t.Errorf("%q reported missing", family)
		}
	}
	if Available("Nonexistent Sans") {
		t.Error("a made-up family reported installed")
	}
}

func TestMissingFontNamesTheRequestedFamily(t *testing.T) {
	installed := installedFamily(t)
	cases := []struct {
		value, family string
		missing       bool
	}{
		{value: installed},
		{value: ""},
		{value: "Nonexistent Sans", family: "Nonexistent Sans", missing: true},
		{value: `"Nonexistent Sans", sans-serif`, family: "Nonexistent Sans", missing: true},
		{value: "Nonexistent Sans, " + installed},
		{value: "Nonexistent Sans, Other Missing, " + installed},
		{value: "Nonexistent Sans, Other Missing", family: "Nonexistent Sans", missing: true},
		{value: installed + ", Nonexistent Sans"},
	}
	for _, tc := range cases {
		family, missing := Missing(tc.value)
		if family != tc.family || missing != tc.missing {
			t.Errorf("%q: got %q missing=%v", tc.value, family, missing)
		}
	}
}

func TestVariableBuildResolvesToItsPlainFamily(t *testing.T) {
	installed := installedFamily(t)
	if value := installed + " Variable"; Available(value) {
		t.Skipf("%q is installed", value)
	} else if family, missing := Missing(value); missing {
		t.Errorf("%q reported missing as %q although %q is installed", value, family, installed)
	}
	if got := ResolveFamily("Nonexistent Sans Variable"); got != "Nonexistent Sans" {
		t.Errorf("ResolveFamily = %q, want the plain family to fetch", got)
	}
	if family, missing := Missing("Nonexistent Sans Variable"); !missing || family != "Nonexistent Sans Variable" {
		t.Errorf("Missing = %q, %v; want the requested family reported missing", family, missing)
	}
}

func TestFamiliesKeepQuotedCommas(t *testing.T) {
	got := Families(`"Acme, Inc Sans", 'Helvetica Neue', system-ui ,serif`)
	want := []string{"Acme, Inc Sans", "Helvetica Neue", "system-ui", "serif"}
	if !slices.Equal(got, want) {
		t.Errorf("Families = %q, want %q", got, want)
	}
}
