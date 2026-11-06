package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

const scaleFixture = `{"version":"2.22","children":[
 {"id":"card","type":"frame","x":0,"y":0,"width":200,"height":100,"cornerRadius":8,"stroke":"#000000","strokeWidth":2,
  "effect":{"type":"shadow","offset":{"x":0,"y":4},"blur":10,"color":"#00000040"},"children":[
   {"id":"title","type":"text","x":10,"y":10,"content":"Hi","fontSize":20}]}]}`

func scaleSession(t *testing.T) *session {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(scaleFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	s.sel = []string{"card"}
	return s
}

// dragHandle drags handle h of the selection by (dx, dy) document units.
func dragHandle(s *session, h int, dx, dy float64, mods ui.Modifiers) {
	b, _ := s.selBox()
	hp := boxHandle(b, h)
	from := P{hp.X*s.zoom + s.panX, hp.Y*s.zoom + s.panY}
	s.press(from, ui.InputEvent{})
	s.dragMove(P{from.X + dx*s.zoom, from.Y + dy*s.zoom}, ui.InputEvent{Mods: mods})
	s.drop(from, ui.InputEvent{})
	s.refresh()
}

func TestScaleToolScalesEverythingFromTheOppositeCorner(t *testing.T) {
	s := scaleSession(t)
	s.tool = toolScale
	dragHandle(s, 4, 200, 20, 0) // bottom-right: width doubles, the dominant axis

	card := s.doc.Find("card")
	if card.NumOr("width", 0) != 400 || card.NumOr("height", 0) != 200 {
		t.Errorf("size = %vx%v, want 400x200", card.NumOr("width", 0), card.NumOr("height", 0))
	}
	if card.NumOr("x", -1) != 0 || card.NumOr("y", -1) != 0 {
		t.Errorf("anchor moved: %v", card.Props)
	}
	if card.NumOr("cornerRadius", 0) != 16 || card.NumOr("strokeWidth", 0) != 4 {
		t.Errorf("radius/stroke = %v/%v", card.NumOr("cornerRadius", 0), card.NumOr("strokeWidth", 0))
	}
	title := s.doc.Find("title")
	if title.NumOr("fontSize", 0) != 40 || title.NumOr("x", 0) != 20 {
		t.Errorf("child = %v", title.Props)
	}
	if s.ws.UndoDepth() != 1 {
		t.Fatalf("undo depth = %d, want the drag to be one step", s.ws.UndoDepth())
	}
	s.ws.Undo()
	if s.doc.Find("card").NumOr("width", 0) != 200 || s.doc.Find("title").NumOr("fontSize", 0) != 20 {
		t.Errorf("undo did not restore the card")
	}
}

func TestScaleToolFromCentreAndShrink(t *testing.T) {
	s := scaleSession(t)
	s.tool = toolScale
	dragHandle(s, 2, -50, 0, ui.Alt) // top-right pulled in, about the centre (100,50)

	card := s.doc.Find("card")
	if card.NumOr("width", 0) != 100 || card.NumOr("x", 0) != 50 || card.NumOr("y", 0) != 25 {
		t.Errorf("card = %v, want 100 wide centred at (100,50)", card.Props)
	}
	if card.NumOr("strokeWidth", 0) != 1 {
		t.Errorf("strokeWidth = %v", card.NumOr("strokeWidth", 0))
	}
}

func TestSelectToolHandleStillResizesWithoutScalingContents(t *testing.T) {
	s := scaleSession(t)
	dragHandle(s, 4, 200, 0, 0)
	if s.doc.Find("card").NumOr("cornerRadius", 0) != 8 || s.doc.Find("title").NumOr("fontSize", 0) != 20 {
		t.Errorf("resize changed contents")
	}
}

func TestKeyKSelectsScaleTool(t *testing.T) {
	s := scaleSession(t)
	s.key(nil, ui.InputEvent{Key: ui.KeyK})
	if s.tool != toolScale {
		t.Errorf("tool = %v, want scale", s.tool)
	}
}
