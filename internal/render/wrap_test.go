package render

import (
	"slices"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestWrappedLinesKeepCharactersOutsideTheBasicPlane(t *testing.T) {
	for text, want := range map[string][]string{
		"Launch 🚀 today":          {"Launch 🚀 today"},
		"a\nb 𝔅𝔅𝔅 end\nlast line": {"a", "b 𝔅𝔅𝔅 end", "last line"},
	} {
		lines := wrappedLines(ui.Span{Text: text}, 0)
		got, starts := make([]string, 0, len(lines)), make([]int, 0, len(lines))
		for _, l := range lines {
			got, starts = append(got, l.text), append(starts, l.start)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: lines %q, want %q", text, got, want)
		}
		if len(want) == 3 && !slices.Equal(starts, []int{0, 2, 12}) {
			t.Errorf("%q: starts %v", text, starts)
		}
	}
}
