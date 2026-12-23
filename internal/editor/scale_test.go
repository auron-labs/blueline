package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"maps"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

const scaleFixture = `{"version":"1","children":[
 {"id":"card","type":"frame","x":0,"y":0,"width":200,"height":100,"cornerRadius":8,"stroke":"#000000","strokeWidth":2,
  "effect":{"type":"shadow","offset":{"x":0,"y":4},"blur":10,"color":"#00000040"},"children":[
   {"id":"title","type":"text","x":10,"y":10,"content":"Hi","fontSize":20}]}]}`

func scaleSession(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(scaleFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.Sel = []string{"card"}
	return s
}

func dragHandle(cv *canvas, h int, dx, dy float64, mods ui.Modifiers) {
	b, _ := cv.SelBox()
	hp := boxHandle(b, h)
	from := ble.Point{X: hp.X*cv.zoom + cv.panX, Y: hp.Y*cv.zoom + cv.panY}
	cv.press(from, ui.InputEvent{})
	cv.dragMove(ble.Point{X: from.X + dx*cv.zoom, Y: from.Y + dy*cv.zoom}, ui.InputEvent{Mods: mods})
	cv.drop(from, ui.InputEvent{})
	cv.InvalidateLayout()
}

func TestScaleToolScalesEverythingFromTheOppositeCorner(t *testing.T) {
	s := scaleSession(t)
	s.Tool = session.ToolScale
	dragHandle(s, 4, 200, 20, 0) // bottom-right: width doubles, the dominant axis

	card := s.Doc.Find("card")
	if card.NumOr("width", 0) != 400 || card.NumOr("height", 0) != 200 {
		t.Errorf("size = %vx%v, want 400x200", card.NumOr("width", 0), card.NumOr("height", 0))
	}
	if card.NumOr("x", -1) != 0 || card.NumOr("y", -1) != 0 {
		t.Errorf("anchor moved: %v", maps.Collect(card.Props()))
	}
	if card.NumOr("cornerRadius", 0) != 16 || card.NumOr("strokeWidth", 0) != 4 {
		t.Errorf("radius/stroke = %v/%v", card.NumOr("cornerRadius", 0), card.NumOr("strokeWidth", 0))
	}
	title := s.Doc.Find("title")
	if title.NumOr("fontSize", 0) != 40 || title.NumOr("x", 0) != 20 {
		t.Errorf("child = %v", maps.Collect(title.Props()))
	}
	if s.WS.UndoDepth() != 1 {
		t.Fatalf("undo depth = %d, want the drag to be one step", s.WS.UndoDepth())
	}
	s.WS.Undo()
	if s.Doc.Find("card").NumOr("width", 0) != 200 || s.Doc.Find("title").NumOr("fontSize", 0) != 20 {
		t.Errorf("undo did not restore the card")
	}
}

func TestScaleToolFromCentreAndShrink(t *testing.T) {
	s := scaleSession(t)
	s.Tool = session.ToolScale
	dragHandle(s, 2, -50, 0, ui.Alt) // top-right pulled in, about the centre (100,50)

	card := s.Doc.Find("card")
	if card.NumOr("width", 0) != 100 || card.NumOr("x", 0) != 50 || card.NumOr("y", 0) != 25 {
		t.Errorf("card = %v, want 100 wide centred at (100,50)", maps.Collect(card.Props()))
	}
	if card.NumOr("strokeWidth", 0) != 1 {
		t.Errorf("strokeWidth = %v", card.NumOr("strokeWidth", 0))
	}
}

func TestSelectToolHandleStillResizesWithoutScalingContents(t *testing.T) {
	s := scaleSession(t)
	dragHandle(s, 4, 200, 0, 0)
	if s.Doc.Find("card").NumOr("cornerRadius", 0) != 8 || s.Doc.Find("title").NumOr("fontSize", 0) != 20 {
		t.Errorf("resize changed contents")
	}
}

func TestKeyKSelectsScaleTool(t *testing.T) {
	s := scaleSession(t)
	s.key(ui.InputEvent{Key: ui.KeyK})
	if s.Tool != session.ToolScale {
		t.Errorf("tool = %v, want scale", s.Tool)
	}
}
