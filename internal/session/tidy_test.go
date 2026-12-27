package session

import (
	"blueline/internal/ble"
	"slices"
	"strings"
	"testing"
)

func TestTidySpotsOrdersBySizeAndStacksShortBoxes(t *testing.T) {
	boxes := []ble.Rect{{W: 400, H: 300}, {W: 400, H: 800}, {W: 400, H: 300}, {W: 400, H: 800}}
	got := tidySpots(boxes, 0, 0, 80, 2)
	// The tall pair lead the row; the second short box fits under the first.
	want := []ble.Point{{X: 960}, {}, {X: 960, Y: 380}, {X: 480}}
	if !slices.Equal(got, want) {
		t.Errorf("spots %v, want %v", got, want)
	}
}

func TestTidySectionsAsUnits(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"frame","id":"a","x":0,"y":0,"width":1000,"height":800},
 {"type":"frame","id":"b","x":1900,"y":1700,"width":1000,"height":800},
 {"type":"frame","id":"part","x":10,"y":2000,"width":300,"height":60},
 {"type":"note","id":"n","x":500,"y":2000,"width":300,"height":200},
 {"type":"frame","id":"c","x":50,"y":40,"width":200,"height":300},
 {"type":"section","id":"s","blueline":{"members":["a","b","part","n"]}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if err := s.Tidy(1.25); err != nil {
		t.Fatal(err)
	}
	laid := s.Layout()
	at := func(id string) ble.Rect { return laid.Boxes.At(laid.ByPath(id)) }
	box := s.Doc.Section("s").SectionBox()
	a, b, note, part := at("a"), at("b"), at("n"), at("part")
	if a.X != box.X+ble.SectionPadding || a.Y != box.Y+ble.SectionPadding {
		t.Errorf("the first screen %v is not padded from its section %v", a, box)
	}
	if b.X != a.X || b.Y-(a.Y+a.H) != tidyGap {
		t.Errorf("screens were not tidied: %v %v", a, b)
	}
	// The note and the component share a strip below the screens, tallest first.
	if note.X != a.X || note.Y-(b.Y+b.H) != tidyGap || part.Y != note.Y || part.X-(note.X+note.W) != tidyStripGap {
		t.Errorf("strip %v %v below %v", note, part, b)
	}
	if c := at("c"); c.X-(box.X+box.W) != tidySectionGap || c.Y != box.Y {
		t.Errorf("the loose screen %v is not beside the section %v", c, box)
	}
}
