package editor

import (
	"blueline/internal/ble"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func rect(x, y, w, h float64) ble.Rect { return ble.Rect{X: x, Y: y, W: w, H: h} }

// three 100x100 boxes in a row with 100 gaps.
var row3 = []ble.Rect{rect(0, 0, 100, 100), rect(200, 0, 100, 100), rect(400, 0, 100, 100)}

func TestEqualSpacingSnapRow(t *testing.T) {
	got := equalSpacingSnap(rect(603, 0, 100, 100), row3, true, 6)
	if !got.OK || got.Delta != -3 {
		t.Fatalf("snap = %+v, want delta -3", got)
	}
	// the two existing 100 gaps plus the new one
	if len(got.Marks) != 3 {
		t.Fatalf("marks = %+v, want 3", got.Marks)
	}
	for _, m := range got.Marks {
		if !m.Horizontal || m.Value() != 100 || m.At != 50 {
			t.Errorf("mark = %+v, want a horizontal 100 gap at y 50", m)
		}
	}
	last := got.Marks[2]
	if last.From != 500 || last.To != 600 {
		t.Errorf("new gap = %v..%v, want 500..600", last.From, last.To)
	}
}

func TestEqualSpacingSnapColumn(t *testing.T) {
	col := []ble.Rect{rect(10, 0, 80, 40), rect(10, 60, 80, 40)} // one 20 gap
	got := equalSpacingSnap(rect(10, 117, 80, 40), col, false, 6)
	if !got.OK || got.Delta != 3 {
		t.Fatalf("snap = %+v, want delta 3", got)
	}
	for _, m := range got.Marks {
		if m.Horizontal || m.Value() != 20 || m.At != 50 {
			t.Errorf("mark = %+v, want a vertical 20 gap at x 50", m)
		}
	}
}

func TestEqualSpacingSnapBetweenTwoSiblings(t *testing.T) {
	sibs := []ble.Rect{rect(0, 0, 100, 100), rect(400, 0, 100, 100)}
	got := equalSpacingSnap(rect(197, 0, 100, 100), sibs, true, 6)
	// the 300 free space leaves 100 gaps either side: left edge at 200
	if !got.OK || got.Delta != 3 || len(got.Marks) != 2 {
		t.Fatalf("snap = %+v, want delta 3 with two gap marks", got)
	}
}

func TestEqualSpacingSnapIgnoresFarAndOtherRows(t *testing.T) {
	if got := equalSpacingSnap(rect(610, 0, 100, 100), row3, true, 6); got.OK {
		t.Errorf("snapped 10 away with tolerance 6: %+v", got)
	}
	below := rect(603, 300, 100, 100) // not in the siblings' row
	if got := equalSpacingSnap(below, row3, true, 6); got.OK {
		t.Errorf("snapped against a different row: %+v", got)
	}
	if got := equalSpacingSnap(rect(603, 0, 100, 100), row3[:1], true, 6); got.OK {
		t.Errorf("snapped with no existing gap: %+v", got)
	}
}

func TestHoverDistances(t *testing.T) {
	// inside the parent: the four paddings
	got := hoverDistances(rect(20, 30, 100, 50), rect(0, 0, 200, 150))
	want := map[[3]any]bool{}
	for _, m := range got {
		want[[3]any{m.Horizontal, m.From, m.To}] = true
	}
	for _, k := range [][3]any{{true, 0.0, 20.0}, {true, 120.0, 200.0}, {false, 0.0, 30.0}, {false, 80.0, 150.0}} {
		if !want[k] {
			t.Errorf("missing padding %v in %+v", k, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("got %d marks, want 4: %+v", len(got), got)
	}

	// disjoint, side by side: one horizontal gap at the shared middle
	got = hoverDistances(rect(0, 0, 100, 100), rect(160, 20, 100, 40))
	var h []spacingMark
	for _, m := range got {
		if m.Horizontal {
			h = append(h, m)
		}
	}
	if len(h) != 1 || h[0].From != 100 || h[0].To != 160 || h[0].At != 40 {
		t.Errorf("horizontal = %+v, want 100..160 at y 40", h)
	}

	// overlapping: offsets between matching edges, nothing for equal edges
	got = hoverDistances(rect(0, 0, 100, 100), rect(50, 0, 100, 100))
	if len(got) != 2 || got[0].Value() != 50 || got[1].Value() != 50 {
		t.Errorf("overlap = %+v, want the two 50 offsets along X", got)
	}
}

func TestPlacementRoundingAndLabels(t *testing.T) {
	snap := appPrefs.SnapPixel
	t.Cleanup(func() { appPrefs.SnapPixel = snap })
	appPrefs.SnapPixel = false
	for in, want := range map[float64]float64{12.2: 12, 12.3: 12.5, 12.74: 12.5, 12.8: 13, -0.3: -0.5} {
		if got := pixelRound(in); got != want {
			t.Errorf("pixelRound(%v) = %v, want %v", in, got, want)
		}
	}
	appPrefs.SnapPixel = true
	if got := pixelRound(12.3); got != 12 {
		t.Errorf("pixelRound(12.3) with Snap to pixel = %v, want 12", got)
	}
	for in, want := range map[float64]string{12: "12", 12.5: "12.5", 12.504: "12.5", 0.333: "0.33"} {
		if got := formatNumber(in); got != want {
			t.Errorf("formatNumber(%v) = %q, want %q", in, got, want)
		}
	}
}

const spacingFixture = `{"version":"1","children":[
 {"id":"a","type":"frame","x":0,"y":0,"width":100,"height":100},
 {"id":"b","type":"frame","x":200,"y":0,"width":100,"height":100},
 {"id":"c","type":"frame","x":400,"y":0,"width":100,"height":100},
 {"id":"d","type":"frame","x":700,"y":0,"width":100,"height":100}]}`

func spacingSession(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(spacingFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	return s
}

func TestDraggingNodeSnapsToEqualSpacing(t *testing.T) {
	s := spacingSession(t)
	from := ble.Point{X: s.panX + 750*s.zoom, Y: s.panY + 50*s.zoom}
	s.press(from, ui.InputEvent{})
	s.dragMove(ble.Point{X: from.X - 97*s.zoom, Y: from.Y}, ui.InputEvent{})
	if n := len(s.drag.spacing); n != 3 {
		t.Errorf("%d spacing marks while dragging, want 3", n)
	}
	s.drop(from, ui.InputEvent{})
	s.InvalidateLayout()
	if x := s.Doc.Find("d").NumOr("x", -1); x != 600 {
		t.Errorf("x = %v, want 600 (a 100 gap after c)", x)
	}
	if s.drag != nil {
		t.Error("gesture still running")
	}
}

func TestDraggingFarFromEqualSpacingStaysPut(t *testing.T) {
	s := spacingSession(t)
	from := ble.Point{X: s.panX + 750*s.zoom, Y: s.panY + 50*s.zoom}
	s.press(from, ui.InputEvent{})
	s.dragMove(ble.Point{X: from.X - 90*s.zoom, Y: from.Y}, ui.InputEvent{})
	if len(s.drag.spacing) != 0 {
		t.Errorf("spacing marks 10 away: %+v", s.drag.spacing)
	}
	s.drop(from, ui.InputEvent{})
	s.InvalidateLayout()
	if x := s.Doc.Find("d").NumOr("x", -1); x != 610 {
		t.Errorf("x = %v, want 610", x)
	}
}

func TestDragWithoutPixelSnapLandsOnHalfPixels(t *testing.T) {
	saved := appPrefs
	defer func() { appPrefs = saved }()
	appPrefs.SnapPixel = false
	s := spacingSession(t)
	s.snapOn = false
	from := ble.Point{X: s.panX + 750*s.zoom, Y: s.panY + 50*s.zoom}
	s.press(from, ui.InputEvent{})
	s.dragMove(ble.Point{X: from.X - 20.3*s.zoom, Y: from.Y + 7.8*s.zoom}, ui.InputEvent{})
	s.drop(from, ui.InputEvent{})
	s.InvalidateLayout()
	d := s.Doc.Find("d")
	if d.NumOr("x", -1) != 679.5 || d.NumOr("y", -1) != 8 {
		t.Errorf("position = %v,%v, want 679.5,8", d.NumOr("x", -1), d.NumOr("y", -1))
	}

	appPrefs.SnapPixel = true
	s.press(from, ui.InputEvent{})
	s.dragMove(ble.Point{X: from.X - 20.3*s.zoom, Y: from.Y + 7.8*s.zoom}, ui.InputEvent{})
	s.drop(from, ui.InputEvent{})
}

func TestHoverMeasureTargetNeedsAltAndAnotherLayer(t *testing.T) {
	s := spacingSession(t)
	s.Sel = []string{"a"}
	at := func(x float64) ble.Point { return ble.Point{X: s.panX + x*s.zoom, Y: s.panY + 50*s.zoom} }
	s.trackHover(at(250), false)
	if _, _, ok := s.hoverMeasureTarget(); ok {
		t.Error("measured without Alt")
	}
	if !s.trackHover(at(250), true) {
		t.Error("pressing Alt did not request a redraw")
	}
	if _, target, ok := s.hoverMeasureTarget(); !ok || target.X != 200 {
		t.Errorf("target = %+v ok=%v, want frame b", target, ok)
	}
	s.trackHover(at(50), true)
	if _, _, ok := s.hoverMeasureTarget(); ok {
		t.Error("measured the selection against itself")
	}
}
