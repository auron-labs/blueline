package render

import (
	"blueline/internal/ble"
	"strings"
	"testing"
)

func TestNoteWithoutHeightFitsItsText(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"short","type":"note","x":0,"y":0,"width":200,"content":"One line"},
 {"id":"long","type":"note","x":0,"y":0,"width":200,"content":"A note that runs long enough to wrap onto several lines at this width, so it is taller than the short one."},
 {"id":"fixed","type":"note","x":0,"y":0,"width":200,"height":50,"content":"Explicit height wins over the text, however long it runs, as it did before notes could fit their text."}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	laid := doc.Layout(Measurer{})
	box := func(id string) ble.Rect { return laid.Boxes.At(laid.ByPath(id)) }
	if h := box("short").H; h <= 2*NotePadding {
		t.Errorf("short note height = %v, want room for its line inside the padding", h)
	}
	if box("long").H <= box("short").H {
		t.Errorf("long note height = %v, want taller than the short one (%v)", box("long").H, box("short").H)
	}
	if h := box("fixed").H; h != 50 {
		t.Errorf("fixed note height = %v, want 50", h)
	}
}
