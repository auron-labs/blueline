package session

import (
	"errors"
	"strings"
	"testing"
)

func TestIsHTMLSnippet(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"fragment", `<div><p>Hi</p></div>`, true},
		{"leading space and comment", "\n  <!--StartFragment--><span>Hi</span>", true},
		{"document", "<!DOCTYPE html>\n<html><body>Hi</body></html>", true},
		{"table row", `<tr><td>a</td></tr>`, true},
		{"custom element", `<my-card>Hi</my-card>`, true},
		{"void element", `<img src="a.png">`, true},
		{"plain text", `Hello there`, false},
		{"comparison", `a < b && c > d`, false},
		{"leading comparison", `< 5 minutes`, false},
		{"markup after text", `Use <div> for that`, false},
		{"placeholder", `<name> goes here`, false},
		{"address", `<jo-smith@example.com>`, false},
		{"link in angle brackets", `<https://example.com>`, false},
		{"unterminated tag", `<div`, false},
		{"doctype only", `<!DOCTYPE html>`, false},
		{"svg", `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`, false},
		{"svg with declaration", `<?xml version="1.0"?><svg></svg>`, false},
		{"clipboard JSON", `{"type":"blueline-clipboard","nodes":[{"type":"text","content":"<div>"}]}`, false},
		{"empty", "", false},
	} {
		if got := IsHTMLSnippet(tc.text); got != tc.want {
			t.Errorf("%s: IsHTMLSnippet(%q) = %v", tc.name, tc.text, got)
		}
	}
}

func TestParseHTMLSnippetRejectsWhatItCannotShow(t *testing.T) {
	for name, markup := range map[string]string{
		"nothing visible": `<script>alert(1)</script><style>p{}</style>`,
		"too deep":        strings.Repeat("<div>", 5000),
	} {
		if _, err := ParseHTMLSnippet(markup); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := ParseHTMLSnippet("<div>" + strings.Repeat("<p>x</p>", maxHTMLElements) + "</div>"); !errors.Is(err, ErrHTMLTooLarge) {
		t.Errorf("too many elements: %v", err)
	}
}
