package editor

import (
	"blueline/internal/ble"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

// responsiveDoc has two screens with breakpoints: home stacks its cards on
// mobile, and holds an instance of a component.
const responsiveDoc = `{"version":"1",
 "blueline":{"schemaVersion":1,"responsive":{
  "home":{"breakpoints":[
   {"id":"tablet","name":"Tablet","maxWidth":1023,"previewWidth":768,"previewHeight":1024},
   {"id":"mobile","name":"Mobile","maxWidth":767,"previewWidth":390,"previewHeight":844,"overrides":{"cards":{"layout":"vertical","height":200}}}]},
  "other":{"breakpoints":[{"id":"mobile","name":"Mobile","maxWidth":767,"previewWidth":300,"previewHeight":500}]}}},
 "children":[
 {"type":"frame","id":"home","name":"Home","x":0,"y":0,"width":1200,"height":900,"layout":"vertical","gap":20,"padding":20,"children":[
  {"type":"frame","id":"cards","name":"Cards","width":"fill_container","height":100,"gap":10,"children":[
   {"type":"rectangle","id":"a","width":50,"height":50,"fill":"#111111"},
   {"type":"rectangle","id":"b","width":50,"height":50,"fill":"#222222"}]},
  {"type":"rectangle","id":"panel","width":200,"height":80,"fill":"#333333"},
  {"type":"rectangle","id":"float","name":"Float","layoutPosition":"absolute","x":100,"y":500,"width":40,"height":40,"fill":"#444444"},
  {"type":"ref","id":"chip1","ref":"chip"}]},
 {"type":"frame","id":"other","name":"Other","x":1400,"y":0,"width":500,"height":400},
 {"type":"frame","id":"chip","name":"Chip","reusable":true,"x":2100,"y":0,"width":80,"height":20,"layout":"none","children":[
  {"type":"rectangle","id":"dot","width":10,"height":10}]}]}`

func responsiveCanvas(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(responsiveDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.panX, s.panY = 0, 100
	s.InvalidateLayout()
	return s
}

// desktopLayers is the layer tree as saved: the desktop design.
func desktopLayers(t *testing.T, s *canvas) string {
	t.Helper()
	b, err := json.Marshal(s.Doc.Children)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func boxOf(t *testing.T, s *canvas, path string) ble.Rect {
	t.Helper()
	e := s.FindPath(path)
	if e == nil {
		t.Fatalf("no layer %q", path)
	}
	return s.layout().Boxes.At(e)
}

func mobileOverrides(s *canvas, layer string) map[string]any {
	for _, b := range s.Doc.Breakpoints("home") {
		if b.ID == "mobile" {
			return b.Overrides[layer]
		}
	}
	return nil
}

// dragBetween presses at one document point and releases at another.
func dragBetween(s *canvas, from, to ble.Point) {
	a, b := s.toScreen(from), s.toScreen(to)
	s.press(a, ui.InputEvent{})
	s.dragMove(b, ui.InputEvent{})
	s.drop(b, ui.InputEvent{})
}

// pullHandle drags handle h of the selection by d.
func pullHandle(t *testing.T, s *canvas, h int, dx, dy float64) {
	t.Helper()
	handles, ok := s.handlePoints()
	if !ok {
		t.Fatal("nothing selected has handles")
	}
	from := s.toDoc(handles[h])
	dragBetween(s, from, ble.Point{X: from.X + dx, Y: from.Y + dy})
}

func TestEditsAtABreakpointLeaveTheDesktopDesignAlone(t *testing.T) {
	s := responsiveCanvas(t)
	base := desktopLayers(t, s)
	responsive, _ := json.Marshal(s.Doc.Blueline.Responsive)
	s.showBreakpoint("home", "mobile")

	// Move: arrow keys on a layer placed absolutely.
	s.Sel = []string{"home/float"}
	s.key(ui.InputEvent{Key: ui.KeyRight})
	if got := mobileOverrides(s, "float")["x"]; got != 101.0 {
		t.Errorf("nudged x override = %v, want 101", got)
	}
	// Resize: one edge overrides only its own axis.
	s.Sel = []string{"home/panel"}
	pullHandle(t, s, 3, 40, 0)
	if got := mobileOverrides(s, "panel"); got["width"] != 240.0 || got["height"] != nil {
		t.Errorf("resized panel overrides = %v, want width 240 only", got)
	}
	// Reorder: a command, then a drag back.
	s.Sel = []string{"home/cards/a"}
	s.reorder(1)
	if got := boxOf(t, s, "home/cards/b"); got.Y >= boxOf(t, s, "home/cards/a").Y {
		t.Errorf("b did not move above a: overrides %v", mobileOverrides(s, "cards"))
	}
	a, b := boxOf(t, s, "home/cards/a"), boxOf(t, s, "home/cards/b")
	s.Sel = []string{"home/cards/a"}
	dragBetween(s, a.Centre(), ble.Point{X: a.Centre().X, Y: b.Y + 1})
	if boxOf(t, s, "home/cards/a").Y >= boxOf(t, s, "home/cards/b").Y {
		t.Errorf("dragging a above b did not reorder: overrides %v", mobileOverrides(s, "cards"))
	}
	// Hide.
	s.showError(s.editProps("Set visible", func() { s.setProp(s.FindPath("home/panel"), "enabled", false) }))
	if got := mobileOverrides(s, "panel")["enabled"]; got != false {
		t.Errorf("panel enabled override = %v, want false", got)
	}
	// The screen's own height.
	s.Sel = []string{"home"}
	pullHandle(t, s, 5, 0, 50)
	if got := mobileOverrides(s, "home")["height"]; got != 894.0 {
		t.Errorf("screen height override = %v, want 894", got)
	}

	if got := desktopLayers(t, s); got != base {
		t.Fatalf("desktop design changed:\n%s\nwant\n%s", got, base)
	}
	if err := s.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
	// Each edit is one ordinary step, and they all come undone.
	edited, _ := json.Marshal(s.Doc.Blueline.Responsive)
	if depth := s.WS.UndoDepth(); depth != 6 {
		t.Errorf("undo depth = %d, want 6", depth)
	}
	for s.WS.Undo() {
	}
	if got, _ := json.Marshal(s.Doc.Blueline.Responsive); string(got) != string(responsive) {
		t.Errorf("undone breakpoints = %s, want %s", got, responsive)
	}
	for s.WS.Redo() {
	}
	if got, _ := json.Marshal(s.Doc.Blueline.Responsive); string(got) != string(edited) {
		t.Errorf("redone breakpoints = %s, want %s", got, edited)
	}
}

func TestSharedPropertiesAndInstanceContentsAtABreakpoint(t *testing.T) {
	s := responsiveCanvas(t)
	s.showBreakpoint("home", "mobile")
	s.showError(s.editProps("Fill", func() { s.setProp(s.FindPath("home/panel"), "fill", "#ABCDEF") }))
	if got := s.Doc.Find("panel").Value("fill"); got != "#ABCDEF" {
		t.Errorf("fill = %v, want the shared value to change", got)
	}
	before := desktopLayers(t, s)
	s.showError(s.editProps("Width", func() { s.setProp(s.FindPath("home/chip1/dot"), "width", 30.0) }))
	if desktopLayers(t, s) != before || s.Status != instanceSizesStatus {
		t.Errorf("resizing inside an instance at a breakpoint: status %q", s.Status)
	}
}

func TestEachScreenKeepsItsOwnPreview(t *testing.T) {
	s := responsiveCanvas(t)
	saved, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	s.showBreakpoint("home", "mobile")
	if home, other := boxOf(t, s, "home").W, boxOf(t, s, "other").W; home != 390 || other != 500 {
		t.Fatalf("widths = %v, %v; want 390, 500", home, other)
	}
	s.showBreakpoint("other", "mobile")
	s.showBreakpoint("home", "tablet")
	if home, other := boxOf(t, s, "home").W, boxOf(t, s, "other").W; home != 768 || other != 300 {
		t.Fatalf("widths = %v, %v; want 768, 300", home, other)
	}
	if now, _ := s.Doc.Bytes(); string(now) != string(saved) || s.WS.UndoDepth() != 0 {
		t.Error("previewing changed the design or added an undo step")
	}
}

func TestDraggingAPreviewedScreensWidthGoesThroughItsBreakpoints(t *testing.T) {
	s := responsiveCanvas(t)
	s.showBreakpoint("home", "mobile")
	s.Sel = []string{"home"}
	for _, step := range []struct {
		dx         float64
		width      float64
		breakpoint string
		cards      float64
	}{
		{400, 790, "tablet", 100},
		{500, 1290, "", 100},
		{-890, 400, "mobile", 200},
	} {
		pullHandle(t, s, 3, step.dx, 0)
		bp, _ := s.Doc.ActiveBreakpoint("home")
		if got := boxOf(t, s, "home").W; got != step.width || bp.ID != step.breakpoint || boxOf(t, s, "home/cards").H != step.cards {
			t.Fatalf("after %v: width %v, breakpoint %q, cards %v; want %v, %q, %v",
				step.dx, got, bp.ID, boxOf(t, s, "home/cards").H, step.width, step.breakpoint, step.cards)
		}
	}
	if w, _ := s.Doc.Find("home").Num("width"); w != 1200 || s.WS.UndoDepth() != 0 {
		t.Fatalf("base width %v, undo depth %d; want 1200 and no step", w, s.WS.UndoDepth())
	}
}

func TestPressesFollowTheShownLayoutAndTheSwitcher(t *testing.T) {
	s := responsiveCanvas(t)
	s.Sel = []string{"home"}
	choose := func(breakpoint string) {
		t.Helper()
		switchers := s.switchers()
		if len(switchers) != 1 {
			t.Fatalf("%d switchers shown, want the selected screen's", len(switchers))
		}
		for _, seg := range switchers[0].segments {
			if seg.breakpoint == breakpoint {
				s.press(bleRect(seg.at).Centre(), ui.InputEvent{})
				s.drop(bleRect(seg.at).Centre(), ui.InputEvent{})
				return
			}
		}
		t.Fatalf("no segment for %q", breakpoint)
	}
	choose("mobile")
	if got := boxOf(t, s, "home").W; got != 390 {
		t.Fatalf("width = %v, want 390", got)
	}
	// Where b stacks under a, past where the desktop row would have it.
	at := s.toScreen(boxOf(t, s, "home/cards/b").Centre())
	clickAt(s, at.X, at.Y)
	clickAt(s, at.X, at.Y)
	if len(s.Sel) != 1 || s.Sel[0] != "home/cards" && s.Sel[0] != "home/cards/b" {
		t.Fatalf("selected %v, want into the stacked cards", s.Sel)
	}
	s.Sel = []string{"home/cards/b"}
	choose("")
	if got := boxOf(t, s, "home").W; got != 1200 {
		t.Fatalf("width = %v, want the desktop's 1200", got)
	}

	// Pointing at a screen shows its switcher too, and keeps it on the way up.
	s.Sel = nil
	other := s.toScreen(boxOf(t, s, "other").Centre())
	s.trackHover(other, false)
	switchers := s.switchers()
	if len(switchers) != 1 || switchers[0].screen != "other" {
		t.Fatalf("switchers while pointing at other = %v", switchers)
	}
	s.trackHover(bleRect(switchers[0].box).Centre(), false)
	if got := s.switchers(); len(got) != 1 || got[0].screen != "other" {
		t.Fatalf("switcher gone while pointing at it")
	}
}

func TestResetAndAddingBreakpointsFromTheInspector(t *testing.T) {
	s := responsiveCanvas(t)
	s.showBreakpoint("home", "mobile")
	s.Sel = []string{"home/cards"}
	a := &editorApp{cv: s}
	tt := newTester(func() { a.inspector() }, 384, 1600)

	click(t, tt, "Reset Direction")
	if got := mobileOverrides(s, "cards"); got["layout"] != nil || got["height"] == nil {
		t.Fatalf("overrides after reset = %v", got)
	}
	if boxOf(t, s, "home/cards/a").Y != boxOf(t, s, "home/cards/b").Y {
		t.Error("cards did not return to a row")
	}
	s.WS.Undo()
	settle(tt)
	if got := mobileOverrides(s, "cards")["layout"]; got != "vertical" {
		t.Fatalf("layout after undo = %v", got)
	}
	click(t, tt, "Reset all")
	if got := mobileOverrides(s, "cards"); got != nil {
		t.Fatalf("overrides after reset all = %v", got)
	}

	s.Sel = []string{"other"}
	settle(tt)
	click(t, tt, "Add breakpoint")
	click(t, tt, "Tablet")
	bp, _ := s.Doc.ActiveBreakpoint("other")
	if bp.ID != "tablet" || bp.MaxWidth != 1023 || bp.PreviewWidth != 768 || bp.PreviewHeight != 1024 {
		t.Fatalf("added breakpoint shown = %+v", bp)
	}
	click(t, tt, "Remove Tablet")
	click(t, tt, "Remove Mobile")
	if got := s.Doc.Breakpoints("other"); len(got) != 0 {
		t.Fatalf("breakpoints = %v, want none", got)
	}
	if got := boxOf(t, s, "other").W; got != 500 {
		t.Errorf("width with no breakpoints left = %v, want 500", got)
	}
	s.WS.Undo()
	if got := s.Doc.Breakpoints("other"); len(got) != 1 || got[0].ID != "mobile" {
		t.Errorf("breakpoints after undo = %v", got)
	}
}

func TestDuplicatedAndPastedScreensKeepTheirBreakpoints(t *testing.T) {
	for _, tc := range []struct {
		name string
		copy func(t *testing.T, s *canvas)
	}{
		{"duplicate", func(_ *testing.T, s *canvas) { s.duplicate() }},
		{"copy and paste", func(t *testing.T, s *canvas) {
			raw, _, err := s.clipboardString()
			if err != nil {
				t.Fatal(err)
			}
			s.pasteRaw(raw, false)
		}},
		{"cut and paste", func(t *testing.T, s *canvas) {
			raw, _, err := s.clipboardString()
			if err != nil {
				t.Fatal(err)
			}
			s.deleteSelection()
			s.pasteRaw(raw, false)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := responsiveCanvas(t)
			s.showBreakpoint("home", "mobile")
			s.Sel = []string{"home"}
			tc.copy(t, s)
			if len(s.Sel) != 1 {
				t.Fatalf("selected %v, status %q", s.Sel, s.Status)
			}
			id := s.Sel[0]
			copied := s.Doc.FindLocal(id)
			cards := copied.Children()[0]
			breakpoints := s.Doc.Breakpoints(id)
			if len(breakpoints) != 2 {
				t.Fatalf("copy has breakpoints %v", breakpoints)
			}
			mobile := breakpoints[1]
			if ids := slices.Sorted(maps.Keys(mobile.Overrides)); len(ids) != 1 || ids[0] != cards.ID || mobile.Overrides[cards.ID]["layout"] != "vertical" {
				t.Fatalf("copied overrides = %v, want them on %q", mobile.Overrides, cards.ID)
			}
			if err := s.Doc.Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
