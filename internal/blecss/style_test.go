package blecss

import (
	"reflect"
	"testing"
)

func TestStyleReadsDeclarationsAParserWould(t *testing.T) {
	got := Style(`COLOR: red; background: url("a;b.png") no-repeat; content: 'x;y'; bad; ` +
		`width: 3px !important; --Brand: #fff; color: blue`)
	want := map[string]string{
		"color":      "blue",
		"background": `url("a;b.png") no-repeat`,
		"content":    `'x;y'`,
		"width":      "3px",
		"--Brand":    "#fff",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Style = %#v\nwant %#v", got, want)
	}
}

func TestListKeepsFunctionsWhole(t *testing.T) {
	got := List(`0 1px 2px rgba(0, 0, 0, .5), inset 0 0 0 1px #fff`)
	want := [][]string{{"0", "1px", "2px", "rgba(0, 0, 0, .5)"}, {"inset", "0", "0", "0", "1px", "#fff"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %q, want %q", got, want)
	}
}

func TestJustifyFromCSSInAReversedContainer(t *testing.T) {
	for _, tc := range []struct {
		value    string
		reversed bool
		want     string
	}{
		{"flex-start", false, ""},
		{"flex-start", true, "end"},
		{"", true, "end"},
		{"flex-end", false, "end"},
		{"flex-end", true, ""},
		{"center", true, "center"},
		{"space-evenly", false, "space_around"},
		{"stretch", true, ""},
	} {
		if got := JustifyFromCSS(tc.value, tc.reversed); got != tc.want {
			t.Errorf("JustifyFromCSS(%q, %v) = %q, want %q", tc.value, tc.reversed, got, tc.want)
		}
	}
}
