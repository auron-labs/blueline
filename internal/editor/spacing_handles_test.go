package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

const handleFixture = `{"version":"1",
 "variables":{"space":{"type":"number","value":40}},
 "children":[
 {"id":"card","type":"frame","x":0,"y":0,"width":400,"height":200,"layout":"horizontal","padding":40,"gap":30,"children":[
   {"id":"a","type":"rectangle","width":80,"height":80},
   {"id":"b","type":"rectangle","width":80,"height":80},
   {"id":"c","type":"rectangle","width":80,"height":80}]},
 {"id":"comp","type":"frame","reusable":true,"x":0,"y":300,"width":400,"height":200,"layout":"horizontal","padding":40,"gap":30,"children":[
   {"id":"k1","type":"rectangle","width":80,"height":80},
   {"id":"k2","type":"rectangle","width":80,"height":80}]},
 {"id":"inst","type":"ref","ref":"comp","x":500,"y":300}]}`

func handleSession(t *testing.T, mutate func(*ble.Node)) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(handleFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(doc.Find("card"))
	}
	s := newCanvas(doc)
	s.zoom, s.panX, s.panY = 1, 0, 0
	s.InvalidateLayout()
	s.Sel = []string{"card"}
	return s
}

func padding(s *canvas, id string) any {
	raw := s.Doc.Find(id).Value("padding")
	list, ok := raw.([]any)
	if !ok {
		f, _ := ble.Number(raw)
		if _, isStr := raw.(string); isStr {
			return raw
		}
		return f
	}
	out := make([]any, len(list))
	for i, v := range list {
		if f, ok := ble.Number(v); ok {
			v = f
		}
		out[i] = v
	}
	return out
}

func dragFrom(cv *canvas, from ble.Point, dx, dy float64, mods ui.Modifiers) {
	cv.press(from, ui.InputEvent{})
	cv.dragMove(ble.Point{X: from.X + dx, Y: from.Y + dy}, ui.InputEvent{Mods: mods})
	cv.drop(ble.Point{X: from.X + dx, Y: from.Y + dy}, ui.InputEvent{})
	cv.InvalidateLayout()
}

var (
	topGrip  = ble.Point{X: 200, Y: 20}  // middle of the 40px top padding band
	leftGrip = ble.Point{X: 20, Y: 100}  // middle of the left band
	gapGrip  = ble.Point{X: 135, Y: 100} // between the first two children
)

func TestPaddingDragChangesOneSideAndWidensTheForm(t *testing.T) {
	s := handleSession(t, nil)
	dragFrom(s, topGrip, 0, 20, 0)
	want := []any{60.0, 40.0, 40.0, 40.0}
	if got := padding(s, "card"); !reflect.DeepEqual(got, want) {
		t.Fatalf("padding = %v, want %v", got, want)
	}
	if s.WS.UndoDepth() != 1 {
		t.Fatalf("undo depth = %d, want one step", s.WS.UndoDepth())
	}
	s.WS.Undo()
	if got := padding(s, "card"); got != 40.0 {
		t.Errorf("undo left padding %v", got)
	}
}

func TestPaddingDragFromEachSide(t *testing.T) {
	s := handleSession(t, nil)
	dragFrom(s, leftGrip, 10, 0, 0)
	if got := padding(s, "card"); !reflect.DeepEqual(got, []any{40.0, 40.0, 40.0, 50.0}) {
		t.Errorf("left drag: padding = %v", got)
	}
	s = handleSession(t, nil)
	dragFrom(s, ble.Point{X: 200, Y: 180}, 0, -10, 0) // bottom band: dragging up grows it
	if got := padding(s, "card"); !reflect.DeepEqual(got, []any{40.0, 40.0, 50.0, 40.0}) {
		t.Errorf("bottom drag: padding = %v", got)
	}
}

func TestPaddingAltPairsAndShiftEveryside(t *testing.T) {
	s := handleSession(t, nil)
	dragFrom(s, topGrip, 0, 20, ui.Alt)
	if got := padding(s, "card"); !reflect.DeepEqual(got, []any{60.0, 40.0}) {
		t.Errorf("Alt: padding = %v, want the vertical pair in two-value form", got)
	}
	s = handleSession(t, nil)
	dragFrom(s, topGrip, 0, 20, ui.Shift)
	if got := padding(s, "card"); got != 60.0 {
		t.Errorf("Shift: padding = %v, want one value", got)
	}
}

func TestPaddingFormIsKeptWhenWideEnough(t *testing.T) {
	s := handleSession(t, func(n *ble.Node) { n.Set("padding", []any{40.0, 40.0, 40.0, 40.0}) })
	dragFrom(s, topGrip, 0, 20, ui.Shift)
	if got := padding(s, "card"); !reflect.DeepEqual(got, []any{60.0, 60.0, 60.0, 60.0}) {
		t.Errorf("padding = %v, want the four-value form kept", got)
	}
}

func TestPaddingClampsAtZeroAndSnaps(t *testing.T) {
	s := handleSession(t, nil)
	dragFrom(s, topGrip, 0, -100, 0)
	if got := padding(s, "card"); !reflect.DeepEqual(got, []any{0.0, 40.0, 40.0, 40.0}) {
		t.Errorf("padding = %v, want the top side clamped at 0", got)
	}
	old := appPrefs.SnapPixel
	defer func() { appPrefs.SnapPixel = old }()
	for snap, want := range map[bool]float64{true: 53, false: 52.5} {
		appPrefs.SnapPixel = snap
		s = handleSession(t, nil)
		dragFrom(s, topGrip, 0, 12.6, 0) // 52.6
		if got := padding(s, "card").([]any)[0]; got != want {
			t.Errorf("snap pixel %v: top = %v, want %v", snap, got, want)
		}
	}
}

func TestGapDragChangesGapInOneStep(t *testing.T) {
	s := handleSession(t, nil)
	dragFrom(s, gapGrip, 10, 0, 0)
	if got := gapOf(s); got != 40.0 {
		t.Fatalf("gap = %v, want 40", got)
	}
	if s.WS.UndoDepth() != 1 {
		t.Errorf("undo depth = %d, want one step", s.WS.UndoDepth())
	}
	dragFrom(s, ble.Point{X: 140, Y: 100}, -500, 0, 0)
	if got := gapOf(s); got != 0.0 {
		t.Errorf("gap = %v, want it clamped at 0", got)
	}
}

func TestBoundSpacingIsNotOverwritten(t *testing.T) {
	s := handleSession(t, func(n *ble.Node) { n.Set("padding", "$space"); n.Set("gap", "$space") })
	dragFrom(s, topGrip, 0, 20, ui.Shift)
	dragFrom(s, gapGrip, 10, 0, 0)
	card := s.Doc.Find("card")
	if card.Value("padding") != "$space" || card.Value("gap") != "$space" {
		t.Errorf("bound spacing changed: padding %v gap %v", card.Value("padding"), card.Value("gap"))
	}
	if s.WS.UndoDepth() != 0 {
		t.Errorf("undo depth = %d, want no edit", s.WS.UndoDepth())
	}
}

func TestShiftDragLeavesBoundSidesAlone(t *testing.T) {
	s := handleSession(t, func(n *ble.Node) { n.Set("padding", []any{40.0, "$space", 40.0, 40.0}) })
	dragFrom(s, topGrip, 0, 20, ui.Shift)
	want := []any{60.0, "$space", 60.0, 60.0}
	if got := padding(s, "card"); !reflect.DeepEqual(got, want) {
		t.Errorf("padding = %v, want %v", got, want)
	}
}

func TestNoGapHandleWhenJustificationComputesTheGap(t *testing.T) {
	s := handleSession(t, func(n *ble.Node) { n.Set("justifyContent", "space_between") })
	s.press(ble.Point{X: 200, Y: 100}, ui.InputEvent{})
	if s.drag == nil || s.drag.kind == gestSpacing {
		t.Fatalf("press between children started %+v", s.drag)
	}
}

func TestSpacingHandlesStayOutOfTheWay(t *testing.T) {
	s := handleSession(t, nil)
	dragHandle(s, 1, 0, 30, 0) // top-middle resize handle, which sits on the top band
	card := s.Doc.Find("card")
	if card.NumOr("y", 0) != 30 || padding(s, "card") != 40.0 {
		t.Errorf("resize handle drag changed %v", maps.Collect(card.Props()))
	}

	s = handleSession(t, nil)
	s.press(ble.Point{X: 80, Y: 100}, ui.InputEvent{}) // a child beside a grip
	s.drop(ble.Point{X: 80, Y: 100}, ui.InputEvent{})
	if !reflect.DeepEqual(s.Sel, []string{"card/a"}) && !reflect.DeepEqual(s.Sel, []string{"a"}) {
		t.Errorf("selection = %v, want the child", s.Sel)
	}

	s = handleSession(t, nil)
	s.zoom = 0.2
	if hs := s.spacingHandles(ble.Point{X: 20, Y: 20}); len(hs) != 0 {
		t.Errorf("%d handles at low zoom", len(hs))
	}
	s.zoom = 1
	s.Sel = []string{"a"}
	if hs := s.spacingHandles(ble.Point{X: 20, Y: 20}); len(hs) != 0 {
		t.Errorf("%d handles for a non-container selection", len(hs))
	}
	s.Sel = []string{"card"}
	s.Tool = session.ToolScale
	if hs := s.spacingHandles(ble.Point{X: 20, Y: 20}); len(hs) != 0 {
		t.Errorf("%d handles under the scale tool", len(hs))
	}
}

func TestSpacingDragInInstanceWritesOverride(t *testing.T) {
	s := handleSession(t, nil)
	s.Sel = []string{"inst"}
	dragFrom(s, ble.Point{X: 700, Y: 320}, 0, 20, 0) // the instance's top padding band
	if !reflect.DeepEqual(padding(s, "inst"), []any{60.0, 40.0, 40.0, 40.0}) {
		t.Errorf("instance padding = %v", padding(s, "inst"))
	}
	if padding(s, "comp") != 40.0 {
		t.Errorf("component padding changed to %v", padding(s, "comp"))
	}
}

func gapOf(s *canvas) float64 {
	f, _ := ble.Number(s.Doc.Find("card").Value("gap"))
	return f
}
