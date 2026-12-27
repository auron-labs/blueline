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
		before[r.Node.ID] = s.Layout().Boxes.At(r)
	}
	s.mosaic()

	roots := s.Layout().Roots
	for i, a := range roots {
		ba := s.Layout().Boxes.At(a)
		if ba.W != before[a.Node.ID].W || ba.H != before[a.Node.ID].H {
			t.Errorf("%s resized", a.Node.ID)
		}
		for _, b := range roots[i+1:] {
			bb := s.Layout().Boxes.At(b)
			if ba.X < bb.X+bb.W && bb.X < ba.X+ba.W && ba.Y < bb.Y+bb.H && bb.Y < ba.Y+ba.H {
				t.Errorf("%s and %s overlap: %v %v", a.Node.ID, b.Node.ID, ba, bb)
			}
		}
	}

	s.WS.Undo()
	s.InvalidateLayout()
	for _, r := range s.Layout().Roots {
		if got := s.Layout().Boxes.At(r); got.X != before[r.Node.ID].X || got.Y != before[r.Node.ID].Y {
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
