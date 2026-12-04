package editor

import (
	"blueline/internal/ble"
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

func TestMosaicSpotsGroupsSimilarHeightsIntoRows(t *testing.T) {
	// Alternating tall and short designs would otherwise share rows.
	boxes := make([]ble.Rect, 0, 6)
	for i := range 6 {
		h := 800.0
		if i%2 == 1 {
			h = 300
		}
		boxes = append(boxes, ble.Rect{W: 400, H: h + float64(i)})
	}
	spots := mosaicSpots(boxes, 0, 0)
	for i, b := range boxes {
		for j := i + 1; j < len(boxes); j++ {
			if (b.H > 500) != (boxes[j].H > 500) && spots[i].Y == spots[j].Y {
				t.Errorf("designs %d (h=%v) and %d (h=%v) share a row", i, b.H, j, boxes[j].H)
			}
		}
	}
}

func TestMosaicTidiesSectionsAsUnits(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"frame","id":"a","x":0,"y":0,"width":200,"height":300},
 {"type":"frame","id":"b","x":1900,"y":700,"width":200,"height":300},
 {"type":"frame","id":"c","x":50,"y":40,"width":200,"height":300},
 {"type":"section","id":"s","blueline":{"members":["a","b"]}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.viewW, s.viewH = 1000, 800
	s.mosaic()
	laid := s.Layout()
	box := s.Doc.Section("s").SectionBox()
	if got := s.Doc.Section("s").SectionMembers(); len(got) != 2 {
		t.Fatalf("members = %v", got)
	}
	for _, id := range []string{"a", "b"} {
		m := laid.Boxes[laid.ByPath(id)]
		if m.X < box.X || m.Y < box.Y || m.X+m.W > box.X+box.W || m.Y+m.H > box.Y+box.H {
			t.Errorf("%s %v left its section %v", id, m, box)
		}
	}
	// Two screens of one size stack a gap apart from the section's corner.
	a, b := laid.Boxes[laid.ByPath("a")], laid.Boxes[laid.ByPath("b")]
	if a.X != box.X+ble.SectionPadding || b.X != a.X || b.Y-(a.Y+a.H) != mosaicGap {
		t.Errorf("members were not tidied: %v %v in %v", a, b, box)
	}
	if c := laid.Boxes[laid.ByPath("c")]; c.X < box.X+box.W && box.X < c.X+c.W && c.Y < box.Y+box.H && box.Y < c.Y+c.H {
		t.Errorf("the loose screen %v overlaps the section %v", c, box)
	}
}
