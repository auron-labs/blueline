package editor

import (
	"blueline/internal/ble"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const fillsFixture = `{"version":"1","children":[
 {"id":"box","type":"rectangle","x":0,"y":0,"width":200,"height":100,"fill":"#FF0000"},
 {"id":"grad","type":"rectangle","x":0,"y":200,"width":200,"height":100,"fill":{"type":"gradient","gradientType":"linear","rotation":270,
   "colors":[{"color":"#FF0000","position":0},{"color":"#00FF00","position":0.5},{"color":"#0000FF","position":1}]}},
 {"id":"pic","type":"rectangle","x":0,"y":400,"width":100,"height":100,"fill":{"type":"image","url":"./two.png","mode":"cover"}}]}`

func fillsSession(t *testing.T) *canvas {
	t.Helper()
	dir := t.TempDir()
	writeTwoTonePNG(t, dir)
	doc, err := ble.Parse(strings.NewReader(fillsFixture), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	return s
}

func fillJSON(t *testing.T, s *canvas, id string) string {
	t.Helper()
	b, err := json.Marshal(s.Doc.Find(id).Value("fill"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// inspect shows the Fill section of a layer at the right of the window, with
// room beside it for a fill's choices.
func inspect(s *canvas, id string) *ui.Tester {
	s.Sel = []string{id}
	a := &editorApp{cv: s}
	tt := newTester(func() {
		s.InvalidateLayout()
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.End)).Children(func() {
			ui.ScrollView().Style(style.Width(288), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() {
				a.fillSection(s.FindPath(id))
			})
		})
	}, 640, 900)
	settle(tt)
	return tt
}

func TestFillListEditsAreOneUndoStepEach(t *testing.T) {
	s := fillsSession(t)
	tt := inspect(s, "box")
	if got := fillJSON(t, s, "box"); got != `"#FF0000"` || s.WS.UndoDepth() != 0 {
		t.Fatalf("showing the section changed the document: %s, undo %d", got, s.WS.UndoDepth())
	}
	steps := []struct {
		click string
		want  string
	}{
		{"Add fill", `["#FF0000","#D9D9D9"]`},
		{"Hide fill 2", `["#FF0000",{"color":"#D9D9D9","enabled":false,"type":"color"}]`},
		{"Show fill 2", `["#FF0000",{"color":"#D9D9D9","type":"color"}]`},
		{"Lower fill 2", `[{"color":"#D9D9D9","type":"color"},"#FF0000"]`},
		{"Remove fill 1", `["#FF0000"]`},
		{"Remove fill 1", `null`},
	}
	for n, step := range steps {
		if err := tt.Click(step.click); err != nil {
			t.Fatalf("%s: %v", step.click, err)
		}
		settle(tt)
		if got := fillJSON(t, s, "box"); got != step.want {
			t.Errorf("after %q: %s, want %s", step.click, got, step.want)
		}
		if s.WS.UndoDepth() != n+1 {
			t.Errorf("after %q: undo depth %d, want %d", step.click, s.WS.UndoDepth(), n+1)
		}
	}
	for n := len(steps) - 2; n >= 0; n-- {
		s.WS.Undo()
		if got := fillJSON(t, s, "box"); got != steps[n].want {
			t.Errorf("undo to step %d: %s, want %s", n, got, steps[n].want)
		}
	}
	s.WS.Undo()
	if got := fillJSON(t, s, "box"); got != `"#FF0000"` {
		t.Errorf("fully undone: %s", got)
	}
}

func TestFillListShowsEveryFillTopMostFirst(t *testing.T) {
	s := fillsSession(t)
	s.Doc.Find("box").Set("fill", []any{"#FF0000", map[string]any{"type": "gradient"}, map[string]any{"type": "image", "url": "./two.png"}})
	tt := inspect(s, "box")
	texts := strings.Join(tt.Texts(), "|")
	image, gradient, solid := strings.Index(texts, "Image"), strings.Index(texts, "Linear gradient"), strings.Index(texts, "#FF0000")
	if image < 0 || gradient < 0 || solid < 0 || (image >= gradient || gradient >= solid) {
		t.Errorf("rows are not top-most first: %v", tt.Texts())
	}
}

func TestTokenBoundFillColourKeepsItsBinding(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","variables":{"brand":{"type":"color","value":"#112233"}},
	 "children":[{"id":"box","type":"rectangle","x":0,"y":0,"width":50,"height":50,"fill":["$brand","#FF0000"]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	tt := inspect(s, "box")
	if err := tt.Click("Select fill 1, $brand"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Detach as #112233"); err != nil {
		t.Fatalf("%v: the bound colour is not offered for detaching", err)
	}
	if got := fillJSON(t, s, "box"); got != `["#112233","#FF0000"]` {
		t.Errorf("after unlinking: %s", got)
	}
	if s.WS.UndoDepth() != 1 {
		t.Errorf("undo depth %d", s.WS.UndoDepth())
	}
}

func TestInstanceFillRemovalOverridesWithAnEmptyList(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
	 {"id":"comp","type":"rectangle","reusable":true,"x":0,"y":0,"width":50,"height":50,"fill":"#FF0000"},
	 {"id":"inst","type":"ref","ref":"comp","x":100,"y":0}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	e := s.FindPath("inst")
	s.setFill(e, "Remove fill", ble.RemoveFill(e.Node.Value("fill"), 0))
	s.InvalidateLayout()
	if got := fillJSON(t, s, "inst"); got != `[]` {
		t.Errorf("instance fill = %s, want an empty override", got)
	}
	if got := fillJSON(t, s, "comp"); got != `"#FF0000"` {
		t.Errorf("component changed: %s", got)
	}
}

func TestFillTokenChosenFromTheSearchedList(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","variables":{
	 "color.surface.page":{"type":"color","value":"#112233"},"color.accent.default":{"type":"color","value":"#445566"}},
	 "children":[{"id":"box","type":"rectangle","x":0,"y":0,"width":50,"height":50,"fill":"#FF0000"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	tt := inspect(s, "box")
	if err := tt.Click("Select fill 1, #FF0000"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Search colour tokens"); err != nil {
		t.Fatal(err)
	}
	for _, r := range "accent" { // the field keeps the focus as the list narrows
		tt.Type(string(r))
		settle(tt)
	}
	if _, ok := tt.Find("$color.surface.page"); ok {
		t.Fatalf("the search does not narrow the tokens: %v", tt.Texts())
	}
	if err := tt.Click("$color.accent.default"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := fillJSON(t, s, "box"); got != `"$color.accent.default"` || s.WS.UndoDepth() != 1 {
		t.Fatalf("after choosing the token: %s, undo %d", got, s.WS.UndoDepth())
	}
	if _, ok := tt.Find("Detach as #445566"); !ok {
		t.Errorf("the choices closed as the token was chosen: %v", tt.Texts())
	}
}

// dragFillHandle presses the fill handle of the given kind and drags it to a
// document-space point.
func dragFillHandle(t *testing.T, cv *canvas, kind string, index int, to ble.Point) {
	t.Helper()
	handles, ok := cv.gradientHandles()
	if !ok {
		t.Fatal("no gradient handles")
	}
	for _, h := range handles {
		if h.Kind == kind && (kind != ble.HandleStop || h.Index == index) {
			cv.press(h.at, ui.InputEvent{})
			if cv.drag == nil || cv.drag.kind != gestFill {
				t.Fatalf("pressing the %s handle did not start a fill drag", kind)
			}
			cv.dragMove(ble.Point{X: h.at.X + 1, Y: h.at.Y}, ui.InputEvent{})
			cv.dragMove(cv.toScreen(to), ui.InputEvent{})
			cv.drop(cv.toScreen(to), ui.InputEvent{})
			cv.InvalidateLayout()
			return
		}
	}
	t.Fatalf("no %s handle in %v", kind, handles)
}

func gradientOf(t *testing.T, s *canvas, id string) map[string]any { //nolint:unparam // test helper kept general
	t.Helper()
	return ble.FillList(s.Doc.Find(id).Value("fill"))[0].(map[string]any)
}

func focusGradient(cv *canvas) {
	cv.Sel = []string{"grad"}
	cv.fillFocusFor(cv.FindPath("grad"))
}

func TestGradientHandlesFollowTheFillAndDragIsOneUndoStep(t *testing.T) {
	s := fillsSession(t)
	focusGradient(s)
	// rotation 270 runs left to right across the 200x100 box at y=200.
	handles, _ := s.gradientHandles()
	var start, end ble.Point
	for _, h := range handles {
		switch h.Kind {
		case ble.HandleStart:
			start = s.toDoc(h.at)
		case ble.HandleEnd:
			end = s.toDoc(h.at)
		}
	}
	if math.Abs(start.X) > 1e-6 || math.Abs(start.Y-250) > 1e-6 || math.Abs(end.X-200) > 1e-6 {
		t.Fatalf("line = %v -> %v, want (0,250) -> (200,250)", start, end)
	}

	dragFillHandle(t, s, ble.HandleEnd, 0, ble.Point{X: 200, Y: 300}) // end to the bottom-right corner
	g := ble.ReadGradient(gradientOf(t, s, "grad"))
	startAfter, endAfter := g.LinearLine(200, 100)
	if math.Abs(startAfter.X) > 0.01 || math.Abs(startAfter.Y-50) > 0.01 || math.Abs(endAfter.X-200) > 0.01 || math.Abs(endAfter.Y-100) > 0.01 {
		t.Errorf("line after the drag = %v -> %v, want (0,50) -> (200,100)", startAfter, endAfter)
	}
	if s.WS.UndoDepth() != 1 {
		t.Fatalf("undo depth %d, want one step for the drag", s.WS.UndoDepth())
	}
	if len(gradientOf(t, s, "grad")["colors"].([]any)) != 3 {
		t.Error("the drag changed the stops")
	}
	s.WS.Undo()
	if g := ble.ReadGradient(gradientOf(t, s, "grad")); g.Rotation != 270 {
		t.Errorf("undo left rotation %v", g.Rotation)
	}
}

func TestDraggingAMiddleStopMovesItAlongTheLine(t *testing.T) {
	s := fillsSession(t)
	focusGradient(s)
	dragFillHandle(t, s, ble.HandleStop, 1, ble.Point{X: 150, Y: 260}) // 75% along the line; off-line pointer projects onto it
	stops := ble.StopPositions(gradientOf(t, s, "grad"))
	if stops[0] != 0 || stops[2] != 1 || math.Abs(stops[1]-0.75) > 1e-6 {
		t.Errorf("stop positions = %v", stops)
	}
	if s.WS.UndoDepth() != 1 {
		t.Errorf("undo depth %d", s.WS.UndoDepth())
	}
}

func TestDraggingARadialCentreAndRadius(t *testing.T) {
	s := fillsSession(t)
	s.Doc.Find("grad").Set("fill", map[string]any{"type": "gradient", "gradientType": "radial", "colors": []any{
		map[string]any{"color": "#FFFFFF", "position": 0.0}, map[string]any{"color": "#000000", "position": 1.0},
	}})
	focusGradient(s)
	dragFillHandle(t, s, ble.HandleCenter, 0, ble.Point{X: 50, Y: 225})
	g := ble.ReadGradient(gradientOf(t, s, "grad"))
	if math.Abs(g.CenterX-0.25) > 1e-6 || math.Abs(g.CenterY-0.25) > 1e-6 {
		t.Errorf("centre = %v,%v", g.CenterX, g.CenterY)
	}
	dragFillHandle(t, s, ble.HandleRadiusX, 0, ble.Point{X: 100, Y: 225}) // 50 from the centre: half the 200 width
	if g := ble.ReadGradient(gradientOf(t, s, "grad")); math.Abs(g.SizeW-0.5) > 1e-6 || g.SizeH != 1 {
		t.Errorf("size = %v x %v", g.SizeW, g.SizeH)
	}
	if s.WS.UndoDepth() != 2 {
		t.Errorf("undo depth %d, want one step per drag", s.WS.UndoDepth())
	}
}

func TestNoGradientHandlesForOtherFills(t *testing.T) {
	s := fillsSession(t)
	s.Sel = []string{"box"}
	s.fillFocusFor(s.FindPath("box"))
	if _, ok := s.gradientHandles(); ok {
		t.Error("a solid fill shows gradient handles")
	}
	focusGradient(s)
	s.Doc.Find("grad").Set("fill", ble.SetPaintEnabled(s.Doc.Find("grad").Value("fill"), 0, false))
	s.InvalidateLayout()
	if _, ok := s.gradientHandles(); ok {
		t.Error("a hidden gradient shows handles")
	}
}

func focusCrop(cv *canvas) {
	cv.Sel = []string{"pic"}
	cv.fillFocusFor(cv.FindPath("pic"))
	cv.crop.on = true
}

func picRect(t *testing.T, s *canvas) ble.Rect {
	t.Helper()
	paint := ble.FillList(s.Doc.Find("pic").Value("fill"))[0].(map[string]any)
	r, _, ok := s.imageRect(s.FindPath("pic"), paint, s.layout().Boxes.At(s.FindPath("pic")))
	if !ok {
		t.Fatal("no image")
	}
	return r
}

func cropDrag(cv *canvas, from, to ble.Point) {
	cv.press(cv.toScreen(from), ui.InputEvent{})
	cv.dragMove(cv.toScreen(ble.Point{X: from.X + 1, Y: from.Y}), ui.InputEvent{})
	cv.dragMove(cv.toScreen(to), ui.InputEvent{})
	cv.drop(cv.toScreen(to), ui.InputEvent{})
	cv.InvalidateLayout()
}

func TestCropDragMovesTheImageInOneUndoStep(t *testing.T) {
	s := fillsSession(t)
	focusCrop(s)
	if r := picRect(t, s); math.Abs(r.X+50) > 1e-6 || math.Abs(r.W-200) > 1e-6 {
		t.Fatalf("start rect = %+v, want the 40x20 image covering the 100x100 box", r)
	}
	cropDrag(s, ble.Point{X: 50, Y: 450}, ble.Point{X: 20, Y: 450}) // 30 to the left, inside the image
	if r := picRect(t, s); math.Abs(r.X+80) > 1e-3 || math.Abs(r.Y) > 1e-3 || math.Abs(r.W-200) > 1e-3 {
		t.Errorf("rect after the move = %+v, want x -80", r)
	}
	if s.WS.UndoDepth() != 1 {
		t.Errorf("undo depth %d, want one step", s.WS.UndoDepth())
	}
	// Dragging further than the image allows stops where the box is still covered.
	cropDrag(s, ble.Point{X: 20, Y: 450}, ble.Point{X: -200, Y: 450})
	if r := picRect(t, s); math.Abs(r.X+100) > 1e-3 {
		t.Errorf("rect = %+v, want it stopped with its right edge on the box's", r)
	}
	s.WS.Undo()
	s.WS.Undo()
	if _, has := s.Doc.Find("pic").Value("fill").(map[string]any)["transform"]; has {
		t.Error("undo kept the crop")
	}
}

func TestCropDragScalesFromTheOppositeCorner(t *testing.T) {
	s := fillsSession(t)
	focusCrop(s)
	frame, _ := s.fillFrameOf(s.FindPath("pic"))
	corner := frame.screen(ble.Point{X: 150, Y: 100}) // bottom-right of the image frame
	to := s.toDoc(ble.Point{X: corner.X + 100, Y: corner.Y + 50})
	s.press(corner, ui.InputEvent{})
	if s.drag == nil || s.drag.fill.kind != "crop-scale" {
		t.Fatalf("pressing the image corner started %+v", s.drag)
	}
	s.dragMove(s.toScreen(to), ui.InputEvent{})
	s.drop(s.toScreen(to), ui.InputEvent{})
	s.InvalidateLayout()
	if r := picRect(t, s); math.Abs(r.X+50) > 1e-3 || math.Abs(r.Y) > 1e-3 || math.Abs(r.W-300) > 1e-3 || math.Abs(r.H-150) > 1e-3 {
		t.Errorf("rect = %+v, want 300x150 anchored at (-50,0)", r)
	}
	if s.WS.UndoDepth() != 1 {
		t.Errorf("undo depth %d", s.WS.UndoDepth())
	}
}

func TestCropModeEndsOnEscapeAndOnClickingAway(t *testing.T) {
	s := fillsSession(t)
	focusCrop(s)
	s.key(ui.InputEvent{Key: ui.KeyEscape})
	if s.crop.active() {
		t.Error("Esc left crop mode on")
	}
	focusCrop(s)
	s.press(s.toScreen(ble.Point{X: 600, Y: 600}), ui.InputEvent{}) // empty canvas
	s.drop(s.toScreen(ble.Point{X: 600, Y: 600}), ui.InputEvent{})
	if s.crop.active() {
		t.Error("clicking away left crop mode on")
	}
	if s.WS.UndoDepth() != 0 {
		t.Errorf("undo depth %d, want no edits", s.WS.UndoDepth())
	}
}

func TestRemovingAFillBelowTheFocusKeepsTheFocusedFill(t *testing.T) {
	s := fillsSession(t)
	s.Doc.Find("box").Set("fill", []any{"#FF0000", "#00FF00", "#0000FF", "#FFFFFF"})
	s.fillFocus = listFocus{path: "box", index: 2}
	tt := inspect(s, "box")
	if err := tt.Click("Remove fill 1"); err != nil {
		t.Fatal(err)
	}
	if s.fillFocus.index != 1 {
		t.Errorf("focus index %d, want 1 (still the blue fill)", s.fillFocus.index)
	}
}

func TestEveryBlendModeHasALabel(t *testing.T) {
	for _, mode := range ble.BlendModes {
		if blendLabels[mode] == "" {
			t.Errorf("blend mode %q has no label", mode)
		}
	}
}
