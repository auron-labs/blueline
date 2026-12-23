package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

// selectionDoc is a hugging board holding two fixed-size screens side by side;
// the first has a sidebar (flex child) and an absolutely placed badge.
const selectionDoc = `{"version":"1","children":[
 {"type":"frame","id":"board","name":"Board","x":0,"y":0,"gap":100,"children":[
  {"type":"frame","id":"one","name":"One","width":400,"height":300,"layout":"none","fill":"#111111","children":[
   {"type":"frame","id":"side","name":"Side","x":20,"y":20,"width":100,"height":200,"layout":"vertical","gap":10,"padding":10,"fill":"#222222","children":[
    {"type":"rectangle","id":"item1","width":80,"height":30,"fill":"#333333"},
    {"type":"rectangle","id":"item2","width":80,"height":30,"fill":"#444444"}]},
   {"type":"rectangle","id":"badge","name":"Badge","x":200,"y":50,"width":40,"height":40,"fill":"#555555"},
   {"type":"rectangle","id":"ghost","name":"Ghost","x":300,"y":50,"width":40,"height":40,"enabled":false}]},
  {"type":"frame","id":"two","name":"Two","width":400,"height":300,"fill":"#111111","children":[
   {"type":"rectangle","id":"other","width":100,"height":100}]}]}]}`

func selectionSession(t *testing.T) *canvas {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	doc, err := ble.Parse(strings.NewReader(selectionDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.panX, s.panY = 0, 0
	s.InvalidateLayout()
	return s
}

func clickAt(cv *canvas, x, y float64) {
	cv.press(ble.Point{X: x, Y: y}, ui.InputEvent{})
	cv.drop(ble.Point{X: x, Y: y}, ui.InputEvent{})
	cv.updateHover()
}

func TestClicksReachTheScreenThenWhatIsInsideIt(t *testing.T) {
	s := selectionSession(t)
	s.trackHover(ble.Point{X: 220, Y: 70}, false)
	if s.hover != "board/one" {
		t.Fatalf("hover before any selection = %q, want the screen", s.hover)
	}
	clickAt(s, 220, 70)
	if len(s.Sel) != 1 || s.Sel[0] != "board/one" {
		t.Fatalf("first click selected %v, want the screen", s.Sel)
	}
	s.trackHover(ble.Point{X: 220, Y: 70}, false)
	if s.hover != "board/one/badge" {
		t.Fatalf("hover in the selected screen = %q, want the element under the pointer", s.hover)
	}
	clickAt(s, 220, 70)
	if len(s.Sel) != 1 || s.Sel[0] != "board/one/badge" {
		t.Fatalf("second click selected %v, want the element", s.Sel)
	}
	clickAt(s, 40, 40) // the sidebar's own padding
	if len(s.Sel) != 1 || s.Sel[0] != "board/one/side/item1" && s.Sel[0] != "board/one/side" {
		t.Fatalf("click on a sibling selected %v, want it directly", s.Sel)
	}
	clickAt(s, 520, 100) // the other screen
	if len(s.Sel) != 1 || s.Sel[0] != "board/two" {
		t.Fatalf("click on another screen selected %v, want that screen", s.Sel)
	}
}

func TestDraggingASelectedScreenMovesItNotItsContent(t *testing.T) {
	s := selectionSession(t)
	clickAt(s, 220, 70)
	s.press(ble.Point{X: 220, Y: 70}, ui.InputEvent{})
	s.dragMove(ble.Point{X: 240, Y: 70}, ui.InputEvent{})
	s.drop(ble.Point{X: 240, Y: 70}, ui.InputEvent{})
	if len(s.Sel) != 1 || s.Sel[0] != "board/one" {
		t.Fatalf("selection after drag = %v, want the screen", s.Sel)
	}
}

func TestHiddenLayersAreNotHit(t *testing.T) {
	s := selectionSession(t)
	if e := s.hitRaw(ble.Point{X: 320, Y: 70}); e == nil || e.Node.ID != "one" {
		t.Fatalf("hit %v, want the screen beneath the hidden layer", e)
	}
}

func TestMovingANestedLayerStaysRelativeToItsParent(t *testing.T) {
	s := selectionSession(t)
	s.snapOn = false
	clickAt(s, 220, 70)
	clickAt(s, 220, 70)
	s.press(ble.Point{X: 220, Y: 70}, ui.InputEvent{})
	s.dragMove(ble.Point{X: 235, Y: 80}, ui.InputEvent{})
	s.drop(ble.Point{X: 235, Y: 80}, ui.InputEvent{})
	n := s.Doc.FindLocal("badge")
	if x, _ := n.Num("x"); x != 215 {
		t.Fatalf("x = %v, want 215 relative to the screen", x)
	}
	if y, _ := n.Num("y"); y != 60 {
		t.Fatalf("y = %v, want 60 relative to the screen", y)
	}
}

const reorderDoc = `{"version":"1","children":[
 {"type":"frame","id":"row","x":0,"y":0,"width":400,"height":100,"gap":10,"children":[
  {"type":"rectangle","id":"a","width":50,"height":50},
  {"type":"rectangle","id":"b","width":50,"height":50},
  {"type":"rectangle","id":"x","layoutPosition":"absolute","x":300,"y":0,"width":20,"height":20},
  {"type":"rectangle","id":"h","enabled":false,"width":50,"height":50},
  {"type":"rectangle","id":"c","width":50,"height":50}]},
 {"type":"frame","id":"col","x":0,"y":200,"width":100,"height":400,"layout":"vertical","gap":10,"children":[
  {"type":"rectangle","id":"p","width":50,"height":50},
  {"type":"rectangle","id":"q","width":50,"height":50},
  {"type":"rectangle","id":"r","width":50,"height":50}]}]}`

func reorderSession(t *testing.T) *canvas {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	doc, err := ble.Parse(strings.NewReader(reorderDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.panX, s.panY = 0, 0
	s.InvalidateLayout()
	return s
}

func dragLayer(cv *canvas, id string, to ble.Point) {
	b := cv.layout().Boxes[cv.FindPath(id)]
	from := ble.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
	cv.Sel = []string{id}
	cv.press(from, ui.InputEvent{})
	cv.dragMove(ble.Point{X: from.X + 10, Y: from.Y + 10}, ui.InputEvent{})
	cv.dragMove(to, ui.InputEvent{})
	cv.drop(to, ui.InputEvent{})
	cv.InvalidateLayout()
}

func childOrder(s *canvas, id string) string {
	var out string
	var outSb147 strings.Builder
	for _, c := range s.FindPath(id).Children {
		outSb147.WriteString(c.Node.ID)
	}
	out += outSb147.String()
	return out
}

func TestDraggingAnAutoLayoutChildReorders(t *testing.T) {
	cases := []struct {
		name, parent, layer string
		to                  ble.Point
		want                string
	}{
		{"row forward", "row", "a", ble.Point{X: 145, Y: 25}, "baxhc"},
		{"row to the front", "row", "c", ble.Point{X: 5, Y: 25}, "cabxh"},
		{"row backward", "row", "c", ble.Point{X: 70, Y: 25}, "acbxh"},
		{"column forward", "col", "p", ble.Point{X: 25, Y: 460}, "qrp"},
		{"column backward", "col", "r", ble.Point{X: 25, Y: 205}, "rpq"},
		{"column middle", "col", "p", ble.Point{X: 25, Y: 320}, "qpr"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := reorderSession(t)
			dragLayer(s, tc.parent+"/"+tc.layer, tc.to)
			if got := childOrder(s, tc.parent); got != tc.want {
				t.Fatalf("order = %s, want %s", got, tc.want)
			}
			if len(s.Sel) != 1 || s.Sel[0] != tc.parent+"/"+tc.layer {
				t.Fatalf("selection = %v, want the dragged layer", s.Sel)
			}
		})
	}
}

func TestReorderIsOneUndoStepAndDropInPlaceWritesNothing(t *testing.T) {
	s := reorderSession(t)
	before, _ := s.Doc.Bytes()
	depth := s.WS.UndoDepth()
	dragLayer(s, "row/b", ble.Point{X: 60, Y: 30}) // still between a and c
	if after, _ := s.Doc.Bytes(); string(after) != string(before) || s.WS.UndoDepth() != depth {
		t.Fatal("dropping in the original position changed the document or history")
	}
	dragLayer(s, "row/a", ble.Point{X: 145, Y: 25})
	if s.WS.UndoDepth() != depth+1 {
		t.Fatalf("undo depth = %d, want %d", s.WS.UndoDepth(), depth+1)
	}
	s.WS.Undo()
	s.InvalidateLayout()
	if got := childOrder(s, "row"); got != "abxhc" {
		t.Fatalf("after undo order = %s", got)
	}
}

func TestReorderIgnoresAbsoluteAndHiddenSiblings(t *testing.T) {
	s := reorderSession(t)
	// Past c's midpoint: lands after c, not between the hidden or absolute layers.
	dragLayer(s, "row/b", ble.Point{X: 390, Y: 25})
	if got := childOrder(s, "row"); got != "axhcb" {
		t.Fatalf("order = %s, want axhcb", got)
	}
}

func TestDraggingSeveralAutoLayoutChildrenLeavesTheDocumentAlone(t *testing.T) {
	s := selectionSession(t)
	s.Sel = []string{"board/one", "board/two"}
	before, _ := s.Doc.Bytes()
	s.press(ble.Point{X: 220, Y: 70}, ui.InputEvent{}) // inside a selected screen: no re-selection
	s.dragMove(ble.Point{X: 700, Y: 70}, ui.InputEvent{})
	s.drop(ble.Point{X: 700, Y: 70}, ui.InputEvent{})
	if after, _ := s.Doc.Bytes(); string(before) != string(after) {
		t.Fatal("dragging a multi-selection changed the document")
	}
	if s.Status == "" {
		t.Fatal("the drag gave no explanation")
	}
}

func TestDraggingAHuggedScreenReordersItInsteadOfDrilling(t *testing.T) {
	s := selectionSession(t)
	s.Sel = []string{"board/one"}
	s.press(ble.Point{X: 220, Y: 70}, ui.InputEvent{})
	s.dragMove(ble.Point{X: 700, Y: 70}, ui.InputEvent{})
	s.drop(ble.Point{X: 700, Y: 70}, ui.InputEvent{})
	s.InvalidateLayout()
	if len(s.Sel) != 1 || s.Sel[0] != "board/one" {
		t.Fatalf("selection = %v, want the screen", s.Sel)
	}
	if got := childOrder(s, "board"); got != "twoone" {
		t.Fatalf("order = %s, want twoone", got)
	}
}

func TestEnterAndShiftEnterWalkTheHierarchy(t *testing.T) {
	s := selectionSession(t)
	s.Sel = []string{"board/one/side"}
	if !s.selectChildren() || len(s.Sel) != 2 || s.Sel[0] != "board/one/side/item1" {
		t.Fatalf("Enter selected %v", s.Sel)
	}
	if !s.selectParents() || len(s.Sel) != 1 || s.Sel[0] != "board/one/side" {
		t.Fatalf("Shift+Enter selected %v", s.Sel)
	}
}

func TestInspectorShowsComputedSizeAndDefaultOpacity(t *testing.T) {
	s := selectionSession(t)
	board := s.FindPath("board")
	if w, ok := s.computedNumber(board, "width", nil); !ok || w != 900 {
		t.Fatalf("hugging board width = %v, %v, want 900", w, ok)
	}
	if o, ok := s.computedNumber(board, "opacity", nil); !ok || o != 1 {
		t.Fatalf("default opacity = %v, %v, want 1", o, ok)
	}
}

func TestCanvasShowsDocumentChanges(t *testing.T) {
	s := selectionSession(t)
	a := &editorApp{doc: &harnessDocument{}, cv: s}
	s.showLayers, s.showInspector = false, false
	s.fitPending = false // sample a pixel at the 100% viewport
	tt := newTester(a.view, 800, 600)
	settle(tt)
	bounds, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("no canvas")
	}
	x, y := int(bounds.X)+220, int(bounds.Y)+70
	before := tt.Image().RGBAAt(x, y)

	_ = s.WS.EditSimple("Recolour", func(d *ble.Document) { d.FindLocal("badge").Set("fill", "#FF0000") })
	settle(tt)
	after := tt.Image().RGBAAt(x, y)
	if after == before || after.R != 255 {
		t.Fatalf("canvas pixel %v after edit, was %v", after, before)
	}
}

// nestedDoc places a free-layout frame away from the canvas origin so that
// parent-relative and document-space positions differ.
const nestedDoc = `{"version":"1","children":[
 {"type":"frame","id":"box","x":100,"y":50,"width":400,"height":300,"layout":"none","children":[
  {"type":"rectangle","id":"a","x":10,"y":10,"width":60,"height":40},
  {"type":"rectangle","id":"b","x":80,"y":10,"width":20,"height":20},
  {"type":"rectangle","id":"c","x":110,"y":10,"width":20,"height":20},
  {"type":"path","id":"p","x":10,"y":100,"width":50,"height":50,"geometry":"M0 0 L25 0 L50 50","stroke":"#000000"}]}]}`

func nestedSession(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(nestedDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.panX, s.panY = 0, 0
	return s
}

func childIDs(n *ble.Node) string {
	ids := make([]string, 0, len(n.Children()))
	for _, k := range n.Children() {
		ids = append(ids, k.ID)
	}
	return strings.Join(ids, ",")
}

func TestCreateActionsSelectTheirNestedResult(t *testing.T) {
	s := nestedSession(t)
	box := s.Doc.FindLocal("box")
	for _, tc := range []struct {
		name string
		sel  []string
		run  func()
	}{
		{"duplicate", []string{"box/a"}, s.duplicate},
		{"group", []string{"box/a", "box/b"}, s.groupSelection},
		{"wrap in frame", []string{"box/c"}, s.wrapFrame},
	} {
		s.Sel = tc.sel
		tc.run()
		if len(s.Sel) != 1 || !strings.HasPrefix(s.Sel[0], "box/") || s.FindPath(s.Sel[0]) == nil || slices.Contains(tc.sel, s.Sel[0]) {
			t.Errorf("%s selected %v, want the new layer inside box (%s)", tc.name, s.Sel, childIDs(box))
		}
	}
}

func TestOptionDragOfANestedLayerMovesTheCopy(t *testing.T) {
	s := nestedSession(t)
	s.snapOn = false
	s.Sel = []string{"box/a"}
	s.press(ble.Point{X: 140, Y: 80}, ui.InputEvent{Mods: ui.Alt})
	s.dragMove(ble.Point{X: 170, Y: 80}, ui.InputEvent{Mods: ui.Alt})
	s.drop(ble.Point{X: 170, Y: 80}, ui.InputEvent{Mods: ui.Alt})
	if x := s.Doc.FindLocal("a").NumOr("x", 0); x != 10 {
		t.Errorf("original moved to x %v, want 10", x)
	}
	if len(s.Sel) != 1 || s.Sel[0] == "box/a" {
		t.Fatalf("selection after ⌥-drag = %v, want the copy", s.Sel)
	}
	if x := s.FindPath(s.Sel[0]).Node.NumOr("x", 0); x != 52 {
		t.Errorf("copy at x %v, want 52 (offset 12 plus the 30px drag)", x)
	}
}

func TestReorderMovesAdjacentSelectedLayersTogether(t *testing.T) {
	s := nestedSession(t)
	box := s.Doc.FindLocal("box")
	steps := []struct {
		sel  []string
		dir  int
		want string
	}{
		{[]string{"box/a", "box/b"}, 1, "c,a,b,p"},
		{[]string{"box/a", "box/b"}, -1, "a,b,c,p"},
		{[]string{"box/a", "box/b"}, -1, "a,b,c,p"},
		{[]string{"box/c", "box/p"}, 1, "a,b,c,p"},
	}
	for _, step := range steps {
		s.Sel = step.sel
		s.reorder(step.dir)
		if got := childIDs(box); got != step.want {
			t.Errorf("reorder %v by %d = %s, want %s", step.sel, step.dir, got, step.want)
		}
	}
}

func TestDrawingInsideAnEnteredFrameIsParentRelative(t *testing.T) {
	s := nestedSession(t)
	s.Enter = "box"
	s.Tool = session.ToolRect
	s.finishDraw(&gesture{drawR: ble.Rect{X: 150, Y: 100, W: 40, H: 30}})
	if len(s.Sel) != 1 || !strings.HasPrefix(s.Sel[0], "box/") {
		t.Fatalf("selection after drawing = %v, want the new rectangle inside box", s.Sel)
	}
	n := s.FindPath(s.Sel[0]).Node
	if x, y := n.NumOr("x", -1), n.NumOr("y", -1); x != 50 || y != 50 {
		t.Errorf("rectangle at %v,%v, want 50,50 within box", x, y)
	}

	s.Tool = session.ToolText
	s.finishDraw(&gesture{drawR: ble.Rect{X: 120, Y: 60}})
	if n := s.FindPath(s.Sel[0]).Node; n.Str("width") != "fit_content" || n.Str("height") != "fit_content" {
		t.Errorf("text sizing = %v x %v, want fit_content", n.Value("width"), n.Value("height"))
	}
}
