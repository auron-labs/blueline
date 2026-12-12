package editor

import (
	"blueline/internal/ble"
	"slices"
	"strings"
	"testing"
)

const mosaicDoc = `{"version":"1","children":[
 {"type":"frame","id":"a","x":900,"y":40,"width":400,"height":300},
 {"type":"frame","id":"b","x":0,"y":0,"width":200,"height":700},
 {"type":"frame","id":"c","x":10,"y":20,"width":300,"height":300},
 {"type":"frame","id":"d","x":2000,"y":5,"width":500,"height":200}]}`

func TestMosaicPacksIntoGridAndUndoesAsOneStep(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(mosaicDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.viewW, s.viewH = 1000, 800
	s.InvalidateLayout()
	before := map[string]ble.Rect{}
	for _, r := range s.Layout().Roots {
		before[r.Node.ID] = s.Layout().Boxes[r]
	}
	s.mosaic()

	roots := s.Layout().Roots
	for i, a := range roots {
		ba := s.Layout().Boxes[a]
		if ba.W != before[a.Node.ID].W || ba.H != before[a.Node.ID].H {
			t.Errorf("%s resized", a.Node.ID)
		}
		for _, b := range roots[i+1:] {
			bb := s.Layout().Boxes[b]
			if ba.X < bb.X+bb.W && bb.X < ba.X+ba.W && ba.Y < bb.Y+bb.H && bb.Y < ba.Y+ba.H {
				t.Errorf("%s and %s overlap: %v %v", a.Node.ID, b.Node.ID, ba, bb)
			}
		}
	}

	s.WS.Undo()
	s.InvalidateLayout()
	for _, r := range s.Layout().Roots {
		if got := s.Layout().Boxes[r]; got.X != before[r.Node.ID].X || got.Y != before[r.Node.ID].Y {
			t.Errorf("%s at %v after undo, want %v", r.Node.ID, got, before[r.Node.ID])
		}
	}
	if s.WS.UndoLabel() != "" {
		t.Errorf("undo left another step: %q", s.WS.UndoLabel())
	}
}

func TestMosaicNeedsSeveralDesigns(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"type":"frame","id":"a","x":5,"y":5,"width":100,"height":100}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	if s.canMosaic() {
		t.Error("a single design can be tidied")
	}
}

func TestMosaicSpotsOrdersBySizeAndStacksShortBoxes(t *testing.T) {
	boxes := []ble.Rect{{W: 400, H: 300}, {W: 400, H: 800}, {W: 400, H: 300}, {W: 400, H: 800}}
	got := mosaicSpots(boxes, 0, 0, 80, 2)
	// The tall pair lead the row; the second short box fits under the first.
	want := []P{{960, 0}, {0, 0}, {960, 380}, {480, 0}}
	if !slices.Equal(got, want) {
		t.Errorf("spots %v, want %v", got, want)
	}
}

func TestMosaicTidiesSectionsAsUnits(t *testing.T) {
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
	s := newCanvas(doc)
	s.viewW, s.viewH = 1000, 800
	s.mosaic()
	laid := s.Layout()
	at := func(id string) ble.Rect { return laid.Boxes[laid.ByPath(id)] }
	box := s.Doc.Section("s").SectionBox()
	a, b, note, part := at("a"), at("b"), at("n"), at("part")
	if a.X != box.X+ble.SectionPadding || a.Y != box.Y+ble.SectionPadding {
		t.Errorf("the first screen %v is not padded from its section %v", a, box)
	}
	if b.X != a.X || b.Y-(a.Y+a.H) != mosaicGap {
		t.Errorf("screens were not tidied: %v %v", a, b)
	}
	// The note and the component share a strip below the screens, tallest first.
	if note.X != a.X || note.Y-(b.Y+b.H) != mosaicGap || part.Y != note.Y || part.X-(note.X+note.W) != mosaicStripGap {
		t.Errorf("strip %v %v below %v", note, part, b)
	}
	if c := at("c"); c.X-(box.X+box.W) != mosaicSectionGap || c.Y != box.Y {
		t.Errorf("the loose screen %v is not beside the section %v", c, box)
	}
}
