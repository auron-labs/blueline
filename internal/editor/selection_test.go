package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// selectionDoc is a hugging board holding two fixed-size screens side by side;
// the first has a sidebar (flex child) and an absolutely placed badge.
const selectionDoc = `{"version":"2.22","children":[
 {"type":"frame","id":"board","name":"Board","x":0,"y":0,"gap":100,"children":[
  {"type":"frame","id":"one","name":"One","width":400,"height":300,"layout":"none","fill":"#111111","children":[
   {"type":"frame","id":"side","name":"Side","x":20,"y":20,"width":100,"height":200,"layout":"vertical","gap":10,"padding":10,"fill":"#222222","children":[
    {"type":"rectangle","id":"item1","width":80,"height":30,"fill":"#333333"},
    {"type":"rectangle","id":"item2","width":80,"height":30,"fill":"#444444"}]},
   {"type":"rectangle","id":"badge","name":"Badge","x":200,"y":50,"width":40,"height":40,"fill":"#555555"},
   {"type":"rectangle","id":"ghost","name":"Ghost","x":300,"y":50,"width":40,"height":40,"enabled":false}]},
  {"type":"frame","id":"two","name":"Two","width":400,"height":300,"fill":"#111111","children":[
   {"type":"rectangle","id":"other","width":100,"height":100}]}]}]}`

func selectionSession(t *testing.T) *session {
	t.Helper()
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prev })
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	doc, err := pen.Parse(strings.NewReader(selectionDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.panX, s.panY = 0, 0
	s.refresh()
	return s
}

func clickAt(s *session, x, y float64) {
	s.press(P{x, y}, ui.InputEvent{})
	s.drop(P{x, y}, ui.InputEvent{})
	s.updateHover()
}

func TestClicksReachTheScreenThenWhatIsInsideIt(t *testing.T) {
	s := selectionSession(t)
	s.trackHover(P{220, 70}, false)
	if s.hover != "board/one" {
		t.Fatalf("hover before any selection = %q, want the screen", s.hover)
	}
	clickAt(s, 220, 70)
	if len(s.sel) != 1 || s.sel[0] != "board/one" {
		t.Fatalf("first click selected %v, want the screen", s.sel)
	}
	s.trackHover(P{220, 70}, false)
	if s.hover != "board/one/badge" {
		t.Fatalf("hover in the selected screen = %q, want the element under the pointer", s.hover)
	}
	clickAt(s, 220, 70)
	if len(s.sel) != 1 || s.sel[0] != "board/one/badge" {
		t.Fatalf("second click selected %v, want the element", s.sel)
	}
	clickAt(s, 40, 40) // the sidebar's own padding
	if len(s.sel) != 1 || s.sel[0] != "board/one/side/item1" && s.sel[0] != "board/one/side" {
		t.Fatalf("click on a sibling selected %v, want it directly", s.sel)
	}
	clickAt(s, 520, 100) // the other screen
	if len(s.sel) != 1 || s.sel[0] != "board/two" {
		t.Fatalf("click on another screen selected %v, want that screen", s.sel)
	}
}

func TestDraggingASelectedScreenMovesItNotItsContent(t *testing.T) {
	s := selectionSession(t)
	clickAt(s, 220, 70)
	s.press(P{220, 70}, ui.InputEvent{})
	s.dragMove(P{240, 70}, ui.InputEvent{})
	s.drop(P{240, 70}, ui.InputEvent{})
	if len(s.sel) != 1 || s.sel[0] != "board/one" {
		t.Fatalf("selection after drag = %v, want the screen", s.sel)
	}
}

func TestHiddenLayersAreNotHit(t *testing.T) {
	s := selectionSession(t)
	if e := s.hitRaw(P{320, 70}); e == nil || e.Node.ID != "one" {
		t.Fatalf("hit %v, want the screen beneath the hidden layer", e)
	}
}

func TestMovingANestedLayerStaysRelativeToItsParent(t *testing.T) {
	s := selectionSession(t)
	s.snapOn = false
	clickAt(s, 220, 70)
	clickAt(s, 220, 70)
	s.press(P{220, 70}, ui.InputEvent{})
	s.dragMove(P{235, 80}, ui.InputEvent{})
	s.drop(P{235, 80}, ui.InputEvent{})
	n := s.doc.FindLocal("badge")
	if x, _ := n.Num("x"); x != 215 {
		t.Fatalf("x = %v, want 215 relative to the screen", x)
	}
	if y, _ := n.Num("y"); y != 60 {
		t.Fatalf("y = %v, want 60 relative to the screen", y)
	}
}

const reorderDoc = `{"version":"2.22","children":[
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

func reorderSession(t *testing.T) *session {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	doc, err := pen.Parse(strings.NewReader(reorderDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.panX, s.panY = 0, 0
	s.refresh()
	return s
}

// dragLayer drags the selected layer by its centre to the given point.
func dragLayer(s *session, id string, to P) {
	b := s.boxes[s.findPath(id)]
	from := P{b.X + b.W/2, b.Y + b.H/2}
	s.sel = []string{id}
	s.press(from, ui.InputEvent{})
	s.dragMove(P{from.X + 10, from.Y + 10}, ui.InputEvent{})
	s.dragMove(to, ui.InputEvent{})
	s.drop(to, ui.InputEvent{})
	s.refresh()
}

func childOrder(s *session, id string) string {
	var out string
	for _, c := range s.findPath(id).Children {
		out += c.Node.ID
	}
	return out
}

func TestDraggingAnAutoLayoutChildReorders(t *testing.T) {
	cases := []struct {
		name, parent, layer string
		to                  P
		want                string
	}{
		{"row forward", "row", "a", P{145, 25}, "baxhc"},
		{"row to the front", "row", "c", P{5, 25}, "cabxh"},
		{"row backward", "row", "c", P{70, 25}, "acbxh"},
		{"column forward", "col", "p", P{25, 460}, "qrp"},
		{"column backward", "col", "r", P{25, 205}, "rpq"},
		{"column middle", "col", "p", P{25, 320}, "qpr"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := reorderSession(t)
			dragLayer(s, tc.parent+"/"+tc.layer, tc.to)
			if got := childOrder(s, tc.parent); got != tc.want {
				t.Fatalf("order = %s, want %s", got, tc.want)
			}
			if len(s.sel) != 1 || s.sel[0] != tc.parent+"/"+tc.layer {
				t.Fatalf("selection = %v, want the dragged layer", s.sel)
			}
		})
	}
}

func TestReorderIsOneUndoStepAndDropInPlaceWritesNothing(t *testing.T) {
	s := reorderSession(t)
	before, _ := s.doc.Bytes()
	depth := s.ws.UndoDepth()
	dragLayer(s, "row/b", P{60, 30}) // still between a and c
	if after, _ := s.doc.Bytes(); string(after) != string(before) || s.ws.UndoDepth() != depth {
		t.Fatal("dropping in the original position changed the document or history")
	}
	dragLayer(s, "row/a", P{145, 25})
	if s.ws.UndoDepth() != depth+1 {
		t.Fatalf("undo depth = %d, want %d", s.ws.UndoDepth(), depth+1)
	}
	s.ws.Undo()
	s.refresh()
	if got := childOrder(s, "row"); got != "abxhc" {
		t.Fatalf("after undo order = %s", got)
	}
}

func TestReorderIgnoresAbsoluteAndHiddenSiblings(t *testing.T) {
	s := reorderSession(t)
	// Past c's midpoint: lands after c, not between the hidden or absolute layers.
	dragLayer(s, "row/b", P{390, 25})
	if got := childOrder(s, "row"); got != "axhcb" {
		t.Fatalf("order = %s, want axhcb", got)
	}
}

func TestDraggingSeveralAutoLayoutChildrenLeavesTheDocumentAlone(t *testing.T) {
	s := selectionSession(t)
	s.sel = []string{"board/one", "board/two"}
	before, _ := s.doc.Bytes()
	s.press(P{220, 70}, ui.InputEvent{}) // inside a selected screen: no re-selection
	s.dragMove(P{700, 70}, ui.InputEvent{})
	s.drop(P{700, 70}, ui.InputEvent{})
	if after, _ := s.doc.Bytes(); string(before) != string(after) {
		t.Fatal("dragging a multi-selection changed the document")
	}
	if s.status == "" {
		t.Fatal("the drag gave no explanation")
	}
}

func TestDraggingAHuggedScreenReordersItInsteadOfDrilling(t *testing.T) {
	s := selectionSession(t)
	s.sel = []string{"board/one"}
	s.press(P{220, 70}, ui.InputEvent{})
	s.dragMove(P{700, 70}, ui.InputEvent{})
	s.drop(P{700, 70}, ui.InputEvent{})
	s.refresh()
	if len(s.sel) != 1 || s.sel[0] != "board/one" {
		t.Fatalf("selection = %v, want the screen", s.sel)
	}
	if got := childOrder(s, "board"); got != "twoone" {
		t.Fatalf("order = %s, want twoone", got)
	}
}

func TestEnterAndShiftEnterWalkTheHierarchy(t *testing.T) {
	s := selectionSession(t)
	s.sel = []string{"board/one/side"}
	if !s.selectChildren() || len(s.sel) != 2 || s.sel[0] != "board/one/side/item1" {
		t.Fatalf("Enter selected %v", s.sel)
	}
	if !s.selectParents() || len(s.sel) != 1 || s.sel[0] != "board/one/side" {
		t.Fatalf("Shift+Enter selected %v", s.sel)
	}
}

func TestInspectorShowsComputedSizeAndDefaultOpacity(t *testing.T) {
	s := selectionSession(t)
	board := s.findPath("board")
	if w, ok := s.computedNumber(board, "width", nil); !ok || w != 900 {
		t.Fatalf("hugging board width = %v, %v, want 900", w, ok)
	}
	if o, ok := s.computedNumber(board, "opacity", nil); !ok || o != 1 {
		t.Fatalf("default opacity = %v, %v, want 1", o, ok)
	}
}

func TestCanvasShowsDocumentChanges(t *testing.T) {
	s := selectionSession(t)
	a := &editorApp{doc: &harnessDocument{}, sess: s}
	s.showLayers, s.showInspector = false, false
	s.fitPending = false // sample a pixel at the 100% viewport
	tt := ui.NewTester(a.view, 800, 600)
	tt.Frame()
	bounds, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("no canvas")
	}
	x, y := int(bounds.X)+220, int(bounds.Y)+70
	before := tt.Image().RGBAAt(x, y)

	s.ws.EditSimple("Recolour", func(d *pen.Document) { d.FindLocal("badge").Set("fill", "#FF0000") })
	tt.Frame()
	after := tt.Image().RGBAAt(x, y)
	if after == before || after.R != 255 {
		t.Fatalf("canvas pixel %v after edit, was %v", after, before)
	}
}
