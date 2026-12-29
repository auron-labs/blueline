package editor

import (
	"blueline/internal/ble"
	"slices"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// everySize are the breakpoints home can be acted in at, "" the desktop design.
var everySize = []string{"", "tablet", "mobile"}

// copyOf is the layer at path in the copy of its screen at breakpoint.
func copyOf(t *testing.T, s *canvas, path, breakpoint string) *ble.Expanded {
	t.Helper()
	e := s.layout().ByPathAt(path, breakpoint)
	if e == nil || e.CopyBreakpoint() != breakpoint {
		t.Fatalf("no layer %q in the %q copy", path, breakpoint)
	}
	return e
}

func copyBox(t *testing.T, s *canvas, path, breakpoint string) ble.Rect {
	t.Helper()
	return s.layout().Boxes.At(copyOf(t, s, path, breakpoint))
}

// pick deep-selects whatever is at a document point.
func pick(s *canvas, p ble.Point) {
	at := s.toScreen(p)
	s.press(at, ui.InputEvent{Mods: ui.Cmd})
	s.drop(at, ui.InputEvent{Mods: ui.Cmd})
	s.updateHover()
}

func editedSize(s *canvas) string {
	bp, _ := s.Doc.ActiveBreakpoint("home")
	return bp.ID
}

// apartFrom fails if any copy of screen is over another copy of it or over
// another layer.
func apartFrom(t *testing.T, s *canvas, screen string) {
	t.Helper()
	laid := s.layout()
	for _, c := range laid.Copies(screen) {
		for _, e := range laid.Shown() {
			if e != c && laid.Boxes.At(c).Intersects(laid.Boxes.At(e)) {
				t.Errorf("copy %q of %s at %v is over %s at %v", c.CopyBreakpoint(), screen, laid.Boxes.At(c), e.Node.ID, laid.Boxes.At(e))
			}
		}
	}
}

func TestShowingAllSizesPutsCopiesInFreeSpaceAndSavesNothing(t *testing.T) {
	s := responsiveCanvas(t)
	saved, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	other, chip := boxOf(t, s, "other"), boxOf(t, s, "chip")
	s.showAllSizes("home")

	widths := make([]float64, 0, 3)
	for _, c := range s.layout().Copies("home") {
		widths = append(widths, s.layout().Boxes.At(c).W)
	}
	if !slices.Equal(widths, []float64{1200, 768, 390}) {
		t.Fatalf("copies are %v wide, want desktop and then widest first", widths)
	}
	if got := copyBox(t, s, "home", ""); got.X != 0 || got.Y != 0 {
		t.Errorf("desktop copy at %v, want the screen's own place", got)
	}
	// "other" stands to the right, so the copies go below.
	if tablet := copyBox(t, s, "home", "tablet"); tablet.Y <= 900 {
		t.Errorf("tablet copy at %v, want below the screen", tablet)
	}
	apartFrom(t, s, "home")
	if boxOf(t, s, "other") != other || boxOf(t, s, "chip") != chip {
		t.Error("showing all sizes moved other screens")
	}
	if b, ok := s.layout().Bounds(); !ok || !b.Contains(copyBox(t, s, "home", "mobile").Centre()) {
		t.Errorf("canvas bounds %v leave out a copy", b)
	}

	// Two screens shown so keep clear of each other too.
	s.showAllSizes("other")
	apartFrom(t, s, "home")
	apartFrom(t, s, "other")

	pick(s, copyBox(t, s, "home/panel", "mobile").Centre())
	if now, _ := s.Doc.Bytes(); string(now) != string(saved) || s.WS.UndoDepth() != 0 {
		t.Error("viewing changed the design or added an undo step")
	}
}

func TestCopiesStandToTheRightWhenItIsFree(t *testing.T) {
	s := responsiveCanvas(t)
	for _, id := range []string{"other", "chip"} {
		s.Doc.Find(id).Set("y", 5000.0)
	}
	s.InvalidateLayout()
	s.showAllSizes("home")
	tablet, mobile := copyBox(t, s, "home", "tablet"), copyBox(t, s, "home", "mobile")
	if tablet.Y != 0 || mobile.Y != 0 || tablet.X <= 1200 || mobile.X <= tablet.X+tablet.W {
		t.Errorf("copies at %v and %v, want in a row to the right", tablet, mobile)
	}
}

func TestEachCopyTakesThePressAndTheSelection(t *testing.T) {
	s := responsiveCanvas(t)
	s.showAllSizes("home")
	for _, size := range append(everySize, "") {
		at := copyBox(t, s, "home/cards/b", size).Centre()
		s.trackHover(s.toScreen(at), false)
		s.Sel = nil
		pick(s, at)
		if !slices.Equal(s.Sel, []string{"home/cards/b"}) || editedSize(s) != size {
			t.Fatalf("in the %q copy: selected %v at %q", size, s.Sel, editedSize(s))
		}
		// The selection is that copy's, so handles and the inspector are too.
		if got := boxOf(t, s, "home/cards/b"); got != copyBox(t, s, "home/cards/b", size) {
			t.Fatalf("selected box %v is not the %q copy's", got, size)
		}
	}

	// A plain click on the same layer elsewhere keeps it selected.
	at := copyBox(t, s, "home/cards/b", "mobile").Centre()
	s.trackHover(s.toScreen(at), false)
	if got := s.hoveredLayer(); got == nil || s.layout().Boxes.At(got) != copyBox(t, s, "home/cards/b", "mobile") {
		t.Errorf("hover over the mobile copy marks %v", got)
	}
	p := s.toScreen(at)
	clickAt(s, p.X, p.Y)
	if !slices.Equal(s.Sel, []string{"home/cards/b"}) || editedSize(s) != "mobile" {
		t.Errorf("after clicking it in the mobile copy: selected %v at %q", s.Sel, editedSize(s))
	}

	// The switcher goes back to one size, and to all of them.
	s.Sel = []string{"home"}
	for _, step := range []struct {
		label  string
		copies int
	}{{"Mobile", 0}, {"All", 3}} {
		switchers := s.switchers()
		if len(switchers) != 1 {
			t.Fatalf("%d switchers shown", len(switchers))
		}
		i := slices.IndexFunc(switchers[0].segments, func(seg switcherSegment) bool { return seg.label == step.label })
		at := bleRect(switchers[0].segments[i].at).Centre()
		clickAt(s, at.X, at.Y)
		if got := len(s.layout().Copies("home")); got != step.copies || editedSize(s) != "mobile" {
			t.Fatalf("after choosing %s: %d copies, edited %q", step.label, got, editedSize(s))
		}
	}
}

func TestEditsInABreakpointCopyLeaveTheDesktopDesignAlone(t *testing.T) {
	s := responsiveCanvas(t)
	s.showAllSizes("home")
	base := desktopLayers(t, s)
	desktopCards := copyBox(t, s, "home/cards/a", "").Y == copyBox(t, s, "home/cards/b", "").Y

	// Move.
	pick(s, copyBox(t, s, "home/float", "mobile").Centre())
	s.key(ui.InputEvent{Key: ui.KeyRight})
	if got := mobileOverrides(s, "float")["x"]; got != 101.0 {
		t.Errorf("nudged x override = %v, want 101", got)
	}
	// Resize.
	pick(s, copyBox(t, s, "home/panel", "mobile").Centre())
	pullHandle(t, s, 3, 40, 0)
	if got := mobileOverrides(s, "panel"); got["width"] != 240.0 || got["height"] != nil {
		t.Errorf("resized panel overrides = %v, want width 240 only", got)
	}
	// Reorder by dragging.
	s.Sel = []string{"home/cards/a"}
	a, b := boxOf(t, s, "home/cards/a"), boxOf(t, s, "home/cards/b")
	dragBetween(s, a.Centre(), ble.Point{X: a.Centre().X, Y: b.Y + b.H - 1})
	if copyBox(t, s, "home/cards/a", "mobile").Y <= copyBox(t, s, "home/cards/b", "mobile").Y {
		t.Errorf("dragging a below b did not reorder: overrides %v", mobileOverrides(s, "cards"))
	}
	// Hide, in that copy only.
	s.Sel = []string{"home/panel"}
	s.showError(s.editProps("Set visible", func() { s.setProp(s.FindPath("home/panel"), "enabled", false) }))
	for _, size := range []string{"", "tablet"} {
		if !copyOf(t, s, "home/panel", size).Node.BoolOr("enabled", true) {
			t.Errorf("panel hidden in the %q copy", size)
		}
	}
	// The screen: its height is the breakpoint's, its width stays.
	s.Sel = []string{"home"}
	handles, _ := s.handlePoints()
	if h := s.handleAt(handles[3]); h >= 0 {
		t.Errorf("a breakpoint copy of the screen offers handle %d", h)
	}
	pullHandle(t, s, 5, 0, 50)
	if got := mobileOverrides(s, "home")["height"]; got != 894.0 {
		t.Errorf("screen height override = %v, want 894", got)
	}
	s.showError(s.editProps("Width", func() { s.setProp(s.FindPath("home"), "width", 500.0) }))
	if got := copyBox(t, s, "home", "mobile").W; got != 390 || s.Status != copyWidthStatus {
		t.Errorf("width %v, status %q after setting the copy's width", got, s.Status)
	}

	if got := desktopLayers(t, s); got != base {
		t.Fatalf("desktop design changed:\n%s\nwant\n%s", got, base)
	}
	if got := copyBox(t, s, "home/cards/a", "").Y == copyBox(t, s, "home/cards/b", "").Y; got != desktopCards {
		t.Error("the desktop copy's cards changed")
	}
	if err := s.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestEditsShowInTheOtherCopiesAndUndo(t *testing.T) {
	s := responsiveCanvas(t)
	s.showAllSizes("home")
	gap := func(size string) float64 {
		return copyBox(t, s, "home/panel", size).Y - copyBox(t, s, "home/cards", size).Y - copyBox(t, s, "home/cards", size).H
	}
	fill := func(size string) any { return copyOf(t, s, "home/panel", size).Node.Value("fill") }
	each := func(what string, got func(string) any, want any) {
		t.Helper()
		for _, size := range everySize {
			if v := got(size); v != want {
				t.Errorf("%s in the %q copy = %v, want %v", what, size, v, want)
			}
		}
	}

	// A shared property set in a breakpoint copy.
	pick(s, copyBox(t, s, "home/panel", "mobile").Centre())
	s.showError(s.editProps("Fill", func() { s.setProp(s.FindPath("home/panel"), "fill", "#ABCDEF") }))
	each("fill", fill, "#ABCDEF")
	// A desktop edit reaches every size that does not override it.
	pick(s, copyBox(t, s, "home", "").Centre())
	s.showError(s.editProps("Gap", func() { s.setProp(s.FindPath("home"), "gap", 60.0) }))
	each("gap below the cards", func(size string) any { return gap(size) }, 60.0)

	s.WS.Undo()
	each("gap after undo", func(size string) any { return gap(size) }, 20.0)
	s.WS.Undo()
	each("fill after undo", fill, "#333333")
	s.WS.Redo()
	each("fill after redo", fill, "#ABCDEF")
}

func TestMovingAScreenByACopy(t *testing.T) {
	s := responsiveCanvas(t)
	s.showAllSizes("home")
	s.showBreakpoint("home", "mobile")
	s.Sel = []string{"home"}
	start := copyBox(t, s, "home", "mobile")
	// Below the content, where only the screen is.
	from := s.toScreen(ble.Point{X: start.X + 200, Y: start.Y + 700})
	to := ble.Point{X: from.X - 300, Y: from.Y + 40}
	s.press(from, ui.InputEvent{})
	s.dragMove(to, ui.InputEvent{})

	home := s.Doc.Find("home")
	x, y := home.NumOr("x", 0), home.NumOr("y", 0)
	if x == 0 && y == 0 {
		t.Fatal("dragging a copy did not move the screen")
	}
	// The dragged copy stays under the pointer.
	if got := copyBox(t, s, "home", "mobile"); got.X != start.X+x || got.Y != start.Y+y {
		t.Errorf("copy at %v while the screen moved by %v, %v from %v", got, x, y, start)
	}
	s.drop(to, ui.InputEvent{})
	if got := copyBox(t, s, "home", ""); got.X != x || got.Y != y {
		t.Errorf("desktop copy at %v, want the screen's new place %v, %v", got, x, y)
	}
	apartFrom(t, s, "home")
	if s.WS.UndoDepth() != 1 {
		t.Errorf("undo depth = %d, want 1", s.WS.UndoDepth())
	}
}

func TestRemovingBreakpointsAndScreensWhileShown(t *testing.T) {
	s := responsiveCanvas(t)
	s.showAllSizes("home")
	pick(s, copyBox(t, s, "home/cards/a", "mobile").Centre())
	s.trackHover(s.toScreen(copyBox(t, s, "home/panel", "mobile").Centre()), false)

	s.removeBreakpoint("home", "mobile")
	if got := len(s.layout().Copies("home")); got != 2 || editedSize(s) != "" {
		t.Fatalf("%d copies, edited %q; want desktop and tablet", got, editedSize(s))
	}
	if !slices.Equal(s.Sel, []string{"home/cards/a"}) || boxOf(t, s, "home/cards/a") != copyBox(t, s, "home/cards/a", "") {
		t.Errorf("selected %v", s.Sel)
	}
	if h := s.hoveredLayer(); h != nil && h.CopyBreakpoint() == "mobile" {
		t.Error("hover stayed in the removed copy")
	}
	s.WS.Undo()
	if got := len(s.layout().Copies("home")); got != 3 {
		t.Fatalf("%d copies after undo", got)
	}

	s.removeBreakpoint("home", "tablet")
	s.removeBreakpoint("home", "mobile")
	if got := s.layout().Shown(); len(got) != 3 || s.layout().Copies("home") != nil {
		t.Fatalf("%d trees shown with no breakpoints left", len(got))
	}

	s.WS.Undo()
	s.showAllSizes("home")
	s.Sel = []string{"home"}
	s.deleteSelection()
	if got := s.layout().Shown(); len(got) != 2 || len(s.Sel) != 0 {
		t.Fatalf("%d trees shown, selected %v after deleting the screen", len(got), s.Sel)
	}
}

// What leaves the editor shows each screen once, at the size being edited.
func TestExportingWithAllSizesShown(t *testing.T) {
	s := responsiveCanvas(t)
	s.showBreakpoint("home", "mobile")
	s.Sel = []string{"home"}
	want, err := s.SelectionPNG(1)
	if err != nil {
		t.Fatal(err)
	}
	s.showAllSizes("home")
	got, err := s.SelectionPNG(1)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("exporting with all sizes shown differs from exporting the edited size alone")
	}
	if len(s.layout().Copies("home")) != 3 {
		t.Error("exporting changed what the canvas shows")
	}
}

func TestCopiesAreRepaintedWhenTheyChange(t *testing.T) {
	a := &editorApp{doc: &stubDocument{}, cv: responsiveCanvas(t)}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	a.cv.showAllSizes("home")
	a.cv.showAllSizes("other")
	a.cv.zoom, a.cv.panX, a.cv.panY, a.cv.scene = 0.2, 40, 40, sceneCache{}
	tt.Advance(16 * time.Millisecond)
	settle(tt)
	edit := func(path, key string, v any) {
		t.Helper()
		tt.Advance(16 * time.Millisecond)
		e := a.cv.FindPath(path)
		if err := a.cv.WS.EditSimple("Edit", func(*ble.Document) { a.cv.setProp(e, key, v) }); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		matchesFullPaint(t, a, tt, "setting "+key+" of "+path)
		tt.Advance(16 * time.Millisecond)
		settle(tt)
	}
	edit("home/panel", "fill", "#FF0000")
	edit("other", "fill", "#00FF00")
	edit("other", "x", 1700.0)
	a.cv.showBreakpoint("home", "mobile")
	edit("home/panel", "height", 200.0)
}
