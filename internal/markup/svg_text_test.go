package markup

import (
	"fmt"
	"strings"
	"testing"
)

// Long strings are referred to and short ones copied; the document must hold
// them in the order they were written.
func TestSVGTextKeepsItsOrder(t *testing.T) {
	var got svgText
	var want strings.Builder
	for i, n := range []int{3, longText, 0, longText + 1, longText - 1, 5, longText, longText} {
		s := strings.Repeat(string(rune('a'+i)), n)
		got.WriteString(s)
		_, _ = fmt.Fprintf(&got, "<%d>", i)
		want.WriteString(s + fmt.Sprintf("<%d>", i))
	}
	if out := string(got.appendTo([]byte("head"))); out != "head"+want.String() || got.Len() != want.Len() {
		t.Fatalf("wrote %d bytes, want %d in the order written", got.Len(), want.Len())
	}
}
