package editor

import (
	"blueline/internal/ble"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/auron-labs/mygo/apptest"
	"github.com/auron-labs/mygo/ui"
)

func canvasMenuTester(t *testing.T) (*ui.Tester, *editorApp, ui.Rect) {
	t.Helper()
	s := multiSession(t)
	a := &editorApp{cv: s}
	tt := newTester(func() { a.view() }, 1440, 900)
	settle(tt)
	r, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatalf("no canvas: %v", tt.Texts())
	}
	// the canvas shows the document origin at its own corner
	s.panX, s.panY = 0, 0
	return tt, a, r
}

func TestRightClickOnAFrameOpensItsMenuAndDeleteIsOneUndoStep(t *testing.T) {
	tt, a, r := canvasMenuTester(t)
	x, y := r.X+150, r.Y+50 // on rectangle b, inside frame one
	tt.RightClickAt(pt(x, y))
	tt.Advance(200 * time.Millisecond)
	if !slices.Equal(a.cv.Sel, []string{"one"}) {
		t.Fatalf("selection = %v, want the frame under the click", a.cv.Sel)
	}
	for _, item := range []string{"Cut", "Copy", "Paste", "Duplicate", "Group", "Delete"} {
		if !tt.HasText(item) {
			t.Fatalf("menu lacks %q: %v", item, tt.Texts())
		}
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if a.cv.Doc.Find("one") != nil {
		t.Fatal("frame survived Delete")
	}
	if a.canvasMenu.open {
		t.Fatal("menu stayed open after a choice")
	}
	a.cv.WS.Undo()
	if a.cv.Doc.Find("one") == nil {
		t.Fatal("one undo did not restore the frame")
	}
}

func TestCanvasMenuOpensAtTheClick(t *testing.T) {
	tt, _, r := canvasMenuTester(t)
	for _, dx := range []float32{150, 500} {
		x, y := r.X+dx, r.Y+50
		tt.RightClickAt(pt(x, y))
		tt.Advance(200 * time.Millisecond)
		cut, ok := tt.Find("Cut")
		if !ok || cut.X < x || cut.X > x+20 || cut.Y < y || cut.Y > y+20 {
			t.Fatalf("menu at %v, want it at the click (%v, %v)", cut, x, y)
		}
		tt.ClickAt(pt(r.X+800, r.Y+700))
		tt.Advance(200 * time.Millisecond)
	}
}

// rightClickB right-clicks the middle of rectangle b, inside frame one.
func rightClickB(t *testing.T, tt *ui.Tester, a *editorApp, r ui.Rect) {
	t.Helper()
	box := a.cv.layout().Boxes.At(a.cv.FindPath("one/b"))
	p := a.cv.toScreen(ble.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
	tt.RightClickAt(pt(r.X+float32(p.X), r.Y+float32(p.Y)))
	tt.Advance(200 * time.Millisecond)
}

func TestRightClickOnASelectedFramesContentKeepsTheFrame(t *testing.T) {
	tt, a, r := canvasMenuTester(t)
	a.cv.Sel = []string{"one"}
	rightClickB(t, tt, a, r)
	if !slices.Equal(a.cv.Sel, []string{"one"}) || a.canvasMenu.id != "one" {
		t.Fatalf("menu on %q with selection %v, want the selected frame", a.canvasMenu.id, a.cv.Sel)
	}
}

func TestRightClickInAnEnteredFrameTargetsTheChild(t *testing.T) {
	tt, a, r := canvasMenuTester(t)
	a.cv.Enter, a.cv.Sel = "one", []string{"one"}
	rightClickB(t, tt, a, r)
	if !slices.Equal(a.cv.Sel, []string{"one/b"}) {
		t.Fatalf("selection = %v, want the child of the entered frame", a.cv.Sel)
	}
}

func TestRightDragStillPansWithoutOpeningTheMenu(t *testing.T) {
	tt, a, r := canvasMenuTester(t)
	px, py := a.cv.panX, a.cv.panY
	tt.PressButton(pt(r.X+150, r.Y+50), 1, 1)
	tt.MoveTo(pt(r.X+190, r.Y+80))
	tt.ReleaseButton(pt(r.X+190, r.Y+80), 1)
	tt.Advance(200 * time.Millisecond)
	if a.cv.panX != px+40 || a.cv.panY != py+30 {
		t.Fatalf("pan = (%v, %v), want it moved by the drag", a.cv.panX-px, a.cv.panY-py)
	}
	if a.canvasMenu.open || tt.HasText("Delete") {
		t.Fatal("a drag opened the menu")
	}
}

func TestExportFromAFramesMenuTargetsThatFrame(t *testing.T) {
	tt, a, r := canvasMenuTester(t)
	apptest.Reset()
	out := filepath.Join(t.TempDir(), "frame.png")
	apptest.AnswerSave(out)
	posted := make(chan func(), 1)
	a.cv.runOnMain = func(f func()) { posted <- f }
	tt.RightClickAt(pt(r.X+150, r.Y+50))
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("Export…"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.cv.Sel, []string{"one"}) {
		t.Fatalf("selection %v, want the frame one", a.cv.Sel)
	}
	select {
	case write := <-posted:
		write()
	case <-time.After(5 * time.Second):
		t.Fatalf("nothing to export; dialogs %+v", apptest.Dialogs())
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	size, _, err := image.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if size.Width != 800 || size.Height != 600 {
		t.Fatalf("exported %dx%d, want the 400x300 frame one at 2x", size.Width, size.Height)
	}
}
