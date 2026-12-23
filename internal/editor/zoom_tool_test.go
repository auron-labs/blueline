package editor

import (
	"blueline/internal/ble"
	"math"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

type zoomRig struct {
	t *testing.T
	a *editorApp
}

func newZoomRig(t *testing.T) *zoomRig {
	s := scaleSession(t)
	s.viewW, s.viewH = 800, 600
	a := &editorApp{cv: s}
	r := &zoomRig{t: t, a: a}
	return r
}

// send delivers input to the canvas as its handlers get it: a key press or
// release, a pointer press or release.
func (r *zoomRig) send(kind ui.InputKind, x, y float64, key ui.Key, mods ui.Modifiers) {
	switch kind { //nolint:exhaustive // the rig sends only keys and presses
	case ui.InputKeyDown, ui.InputKeyUp:
		r.a.canvasKey(kind, ui.KeyEvent{Key: key, Mods: mods})
	case ui.InputPointerDown:
		r.a.canvasPointer(ui.PointerEvent{Kind: ui.PointerPress, X: float32(x), Y: float32(y), Mods: mods})
	case ui.InputPointerUp:
		r.a.canvasPointer(ui.PointerEvent{Kind: ui.PointerRelease, X: float32(x), Y: float32(y), Mods: mods})
	}
}

func (r *zoomRig) move(x, y float64, mods ui.Modifiers) {
	r.a.canvasPointer(ui.PointerEvent{Kind: ui.PointerMove, X: float32(x), Y: float32(y), Mods: mods})
}

func (r *zoomRig) drag(from, to ble.Point, mods ui.Modifiers) {
	r.send(ui.InputPointerDown, from.X, from.Y, 0, mods)
	r.move(to.X, to.Y, mods)
	r.send(ui.InputPointerUp, to.X, to.Y, 0, mods)
}

func closeTo(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestZoomToolClickZoomsAtPointer(t *testing.T) {
	r := newZoomRig(t)
	s := r.a.cv
	s.panX, s.panY = 30, 40
	pt := ble.Point{X: 300, Y: 200}
	before := s.toDoc(pt)
	z := s.zoom
	r.send(ui.InputKeyDown, 0, 0, ui.KeyZ, 0)
	r.drag(pt, pt, 0)
	if s.zoom <= z {
		t.Fatalf("zoom %v, want above %v", s.zoom, z)
	}
	if after := s.toDoc(pt); !closeTo(after.X, before.X) || !closeTo(after.Y, before.Y) {
		t.Errorf("point under pointer moved: %v -> %v", before, after)
	}
	if len(s.Sel) != 1 || s.Sel[0] != "card" || s.WS.UndoDepth() != 0 {
		t.Errorf("sel %v undo %d", s.Sel, s.WS.UndoDepth())
	}
	z = s.zoom
	r.drag(pt, pt, ui.Alt)
	if s.zoom >= z {
		t.Errorf("alt-click zoom %v, want below %v", s.zoom, z)
	}
	if after := s.toDoc(pt); !closeTo(after.X, before.X) || !closeTo(after.Y, before.Y) {
		t.Errorf("point moved on zoom out: %v -> %v", before, after)
	}
}

func TestZoomToolDragFitsRegionCentred(t *testing.T) {
	r := newZoomRig(t)
	s := r.a.cv
	from, to := ble.Point{X: 100, Y: 100}, ble.Point{X: 300, Y: 200}
	region := ble.Rect{X: s.toDoc(from).X, Y: s.toDoc(from).Y, W: 200 / s.zoom, H: 100 / s.zoom}
	r.send(ui.InputKeyDown, 0, 0, ui.KeyZ, 0)
	r.drag(from, to, 0)
	c := ble.Point{X: region.X + region.W/2, Y: region.Y + region.H/2}
	sc := ble.Point{X: c.X*s.zoom + s.panX, Y: c.Y*s.zoom + s.panY}
	if !closeTo(sc.X, 400) || !closeTo(sc.Y, 300) {
		t.Errorf("region centre at %v, want view centre", sc)
	}
	if w := region.W * s.zoom; w > 800 || w < 600 {
		t.Errorf("region width on screen %v does not fill the view", w)
	}
}

func TestZoomToolTinyDragIsClick(t *testing.T) {
	r := newZoomRig(t)
	s := r.a.cv
	z := s.zoom
	r.send(ui.InputKeyDown, 0, 0, ui.KeyZ, 0)
	r.drag(ble.Point{X: 100, Y: 100}, ble.Point{X: 102, Y: 101}, 0)
	if !closeTo(s.zoom, z*2) {
		t.Errorf("zoom %v, want %v", s.zoom, z*2)
	}
}

func TestZoomToolNeedsZHeldAndPlainPress(t *testing.T) {
	r := newZoomRig(t)
	s := r.a.cv
	z := s.zoom
	r.drag(ble.Point{X: 10, Y: 10}, ble.Point{X: 12, Y: 12}, 0) // no Z
	if s.zoom != z {
		t.Errorf("zoom changed without Z")
	}
	r.send(ui.InputKeyDown, 0, 0, ui.KeyZ, ui.Cmd)
	if s.zoomDown {
		t.Errorf("Cmd+Z engaged the zoom tool")
	}
	r.send(ui.InputKeyDown, 0, 0, ui.KeyZ, 0)
	r.send(ui.InputKeyUp, 0, 0, ui.KeyZ, 0)
	if s.zoomDown {
		t.Errorf("zoom tool stuck after key up")
	}
}

func TestZoomToolCmdZStillUndoes(t *testing.T) {
	r := newZoomRig(t)
	s := r.a.cv
	if err := s.WS.EditSimple("Edit", func(d *ble.Document) { d.Find("card").Set("x", 5.0) }); err != nil {
		t.Fatal(err)
	}
	d := s.WS.UndoDepth()
	r.send(ui.InputKeyDown, 0, 0, ui.KeyZ, ui.Cmd)
	if s.WS.UndoDepth() != d-1 {
		t.Errorf("undo depth %d, want %d", s.WS.UndoDepth(), d-1)
	}
}

func TestZoomToolReleaseMidDragFinishesGesture(t *testing.T) {
	r := newZoomRig(t)
	s := r.a.cv
	r.send(ui.InputKeyDown, 0, 0, ui.KeyZ, 0)
	r.send(ui.InputPointerDown, 100, 100, 0, 0)
	r.move(300, 250, 0)
	r.send(ui.InputKeyUp, 0, 0, ui.KeyZ, 0)
	r.send(ui.InputPointerUp, 300, 250, 0, 0)
	if s.drag != nil || s.zoomDown {
		t.Errorf("stuck state: drag=%v zoomDown=%v", s.drag, s.zoomDown)
	}
	if s.WS.UndoDepth() != 0 {
		t.Errorf("undo depth %d", s.WS.UndoDepth())
	}
}

func TestHeldZoomKeyDoesNotOutliveCanvasFocus(t *testing.T) {
	for name, leave := range map[string]func(*ui.Tester) error{
		"another control": func(tt *ui.Tester) error { return tt.Click("Search layers") },
		"another window":  func(tt *ui.Tester) error { tt.SetFocused(false); settle(tt); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			s := scaleSession(t)
			a := &editorApp{doc: &harnessDocument{}, cv: s, sidebarTab: "Layers"}
			tt := newTester(a.view, 1200, 800)
			settle(tt)
			bounds, ok := tt.Find("Design canvas")
			if !ok {
				t.Fatal("no canvas")
			}
			tt.ClickAt(pt(bounds.X+bounds.W/2, bounds.Y+bounds.H/2))
			tt.KeyPress(0, ui.KeyZ)
			settle(tt)
			if !s.zoomDown {
				t.Fatal("holding Z on the focused canvas did not engage the tool")
			}
			if err := leave(tt); err != nil {
				t.Fatal(err)
			}
			if s.zoomDown {
				t.Fatal("the tool stayed on after the canvas lost focus")
			}
		})
	}
}

func TestEditMenuCommandReachesCanvas(t *testing.T) {
	r := newZoomRig(t)
	s := r.a.cv
	s.Sel = nil
	if !r.a.canvasInput(ui.InputEvent{Kind: ui.InputCommand, Text: "selectAll"}) {
		t.Fatal("canvas ignored the command")
	}
	if len(s.Sel) == 0 {
		t.Fatal("Select All selected nothing")
	}
}
