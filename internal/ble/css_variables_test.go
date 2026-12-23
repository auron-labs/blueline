package ble

import (
	"reflect"
	"testing"
)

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

func TestCSSTokensKeepMalformedNumbersAsText(t *testing.T) {
	tokens, err := ParseCSSTokens(`:root { --gap: .5rem; --version: 1.2.3; --size: 1.2.3px; --ratio: 1.5 }`)
	if err != nil {
		t.Fatal(err)
	}
	var light map[string]InterchangeToken
	for _, mode := range tokens {
		light = mode
	}
	for name, want := range map[string]any{"gap": 8.0, "version": "1.2.3", "size": "1.2.3px", "ratio": 1.5} {
		if got := light[name].Value; got != want {
			t.Errorf("--%s = %#v, want %#v", name, got, want)
		}
	}
}
