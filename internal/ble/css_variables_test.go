package ble

import (
	"reflect"
	"testing"
)

func TestParseCSSColor(t *testing.T) {
	for in, want := range map[string]string{
		"#abc":                            "#AABBCC",
		"#11223380":                       "#11223380",
		"rgb(255, 0, 0)":                  "#FF0000",
		"rgb(0 128 255 / 50%)":            "#0080FF80",
		"hsl(0 100% 50%)":                 "#FF0000",
		"hsla(120, 100%, 25%, 1)":         "#008000",
		"222.2 84% 4.9%":                  "#020817",
		"oklch(62.8% 0.2577 29.23)":       "#FF0000",
		"oklch(1 0 0)":                    "#FFFFFF",
		"oklch(0 0 0 / 0.5)":              "#00000080",
		"oklab(0.7 -0.155885 0.09 / 0.2)": "#28BC5E33",
		"color(srgb 0.157304 0.737493 0.36709 / 0.2)": "#28BC5E33",
		"oklab(1 0 0)": "#FFFFFF",
		"white":        "#FFFFFF",
	} {
		if got, ok := ParseCSSColor(in); !ok || got != want {
			t.Errorf("%q = %q (%v), want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "red", "12px", "rgb(1,2)", "#12", "color-mix(in srgb, red, blue)", "color(display-p3 1 0 0)"} {
		if got, ok := ParseCSSColor(in); ok {
			t.Errorf("%q parsed as %q", in, got)
		}
	}
}

func TestParseCSSDeclarations(t *testing.T) {
	got, err := ParseCSSDeclarations(`
		/* --hidden: 1 */
		--loose: 1;
		@layer base { :root { --a: url("x;y") ; --b: 2px !important } }
		@media (prefers-color-scheme: dark) { .dark, :root { --c: calc(1px + 2px) } }
		p { color: red; --d: 'q}' }`)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(got))
	values := make([]string, 0, len(got))
	for _, d := range got {
		names = append(names, d.Name)
		values = append(values, d.Value)
	}
	if want := []string{"loose", "a", "b", "c", "d"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("names %v", names)
	}
	if want := []string{"1", `url("x;y")`, "2px", "calc(1px + 2px)", "'q}'"}; !reflect.DeepEqual(values, want) {
		t.Fatalf("values %v", values)
	}
	if got[3].Scope[1] != ".dark, :root" {
		t.Fatalf("scope %v", got[3].Scope)
	}
}

func TestCSSScopeMode(t *testing.T) {
	for _, tc := range []struct {
		scope  []string
		mode   string
		reason bool
	}{
		{nil, "", false},
		{[]string{":root"}, "", false},
		{[]string{"@layer base", ":root"}, "", false},
		{[]string{"@theme inline"}, "", false},
		{[]string{".dark"}, "Dark", false},
		{[]string{"html.theme-dark"}, "Dark", false},
		{[]string{`[data-theme='light']`}, "Light", false},
		{[]string{"@media (prefers-color-scheme: dark)", `:root:not([data-theme="light"])`}, "Dark", false},
		{[]string{".card"}, "", true},
		{[]string{"@media (min-width: 40em)", ":root"}, "", true},
	} {
		mode, reason := cssScopeMode(tc.scope)
		if mode != tc.mode || (reason != "") != tc.reason {
			t.Errorf("%v: mode %q reason %q", tc.scope, mode, reason)
		}
	}
}
