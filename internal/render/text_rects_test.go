package render

import (
	"blueline/internal/ble"
	"strings"
	"testing"
)

func TestTextRectsFindRunesOnLaterLines(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"plain","type":"text","x":10,"y":20,"content":"one two\none two","fontSize":14},
 {"id":"spaced","type":"text","x":10,"y":20,"content":"one two\none two","fontSize":14,"lineHeight":3}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	laid := doc.Layout(nil)
	for _, id := range []string{"plain", "spaced"} {
		e := laid.ByPath(id)
		// "two" on the first line and on the second.
		rects := TextRects(doc, e, laid.Boxes.At(e), [][2]int{{4, 7}, {12, 15}})
		if len(rects[0]) != 1 || len(rects[1]) != 1 {
			t.Fatalf("%s: rects = %v", id, rects)
		}
		first, second := rects[0][0], rects[1][0]
		if first.X <= 10 || first.X != second.X || second.Y <= first.Y {
			t.Errorf("%s: first at %v, second at %v", id, first, second)
		}
		if id == "spaced" && second.Y-first.Y != 3*14 {
			t.Errorf("lines %v apart, want %v", second.Y-first.Y, 3*14)
		}
	}
}
