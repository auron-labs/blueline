package editor

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

var (
	red  = color.RGBA{255, 0, 0, 255}
	blue = color.RGBA{0, 0, 255, 255}
)

func newCompareEditor(t *testing.T) *editorApp {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	prefs := appPrefs
	t.Cleanup(func() { appPrefs = prefs })
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	return a
}

func addSwatch(d *ble.Document) {
	d.AddChild(d.Find("screen"), ble.NewNode("swatch", "rectangle", map[string]any{
		"name": "Swatch", "x": 24., "y": 24., "width": 300., "height": 200., "fill": "#ff0000",
	}))
}

func setSwatchBlue(d *ble.Document) { d.Find("swatch").Set("fill", "#0000ff") }

// compareSwatch opens the comparison on the swatch from its Layers menu and
// returns the tester, a point across the swatch, and the colour there.
func compareSwatch(t *testing.T, a *editorApp) (tt *ui.Tester, at func(float32) (float32, float32), colorAt func(float32) color.RGBA) {
	t.Helper()
	s := a.cv
	swatch := s.layout().Find("swatch").Path()
	s.Sel, s.reveal = []string{swatch}, swatch
	tt = newTester(a.view, 1440, 900)
	if err := tt.RightClick("Select layer Swatch"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Compare with Before"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !s.compare.active() {
		t.Fatalf("comparison not shown: %s", s.Status)
	}
	view, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("no canvas")
	}
	at = func(f float32) (float32, float32) {
		box := s.scrRect(s.layout().Boxes[s.FindPath(swatch)])
		return view.X + box.X + box.W*f, view.Y + box.Y + box.H/2
	}
	colorAt = func(f float32) color.RGBA {
		x, y := at(f)
		return tt.Image().RGBAAt(int(x), int(y))
	}
	return tt, at, colorAt
}

func TestCompareWithBeforeSplitsTheLayer(t *testing.T) {
	a := newCompareEditor(t)
	s := a.cv
	if err := s.WS.EditSimple("Add swatch", addSwatch); err != nil {
		t.Fatal(err)
	}
	if err := s.WS.EditSimple("Set fill", setSwatchBlue); err != nil {
		t.Fatal(err)
	}
	tt, at, colorAt := compareSwatch(t, a)
	if !tt.HasText("Before: Set fill") {
		t.Fatalf("missing the latest step: %v", tt.Texts())
	}
	if got := colorAt(.25); got != red {
		t.Errorf("before side = %v, want the fill before the change", got)
	}
	if got := colorAt(.75); got != blue {
		t.Errorf("after side = %v, want the current fill", got)
	}

	// Dragging the divider reveals more of before.
	tt.Press(pt(at(.5)), 0)
	tt.MoveTo(pt(at(.9)))
	tt.Release(pt(at(.9)))
	tt.Advance(time.Second)
	if got := colorAt(.75); got != red {
		t.Errorf("after dragging, %v under the divider's old side, want before", got)
	}

	// An earlier step shows the layer before it was added.
	if err := tt.Click("Earlier change"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("Before: Add swatch") {
		t.Fatalf("missing the earlier step: %v", tt.Texts())
	}
	if got := colorAt(.25); got == red || got == blue {
		t.Errorf("before the swatch was added, its area shows %v", got)
	}

	// Scrolling over the comparison still pans the canvas under it.
	panY := s.panY
	x, y := at(.5)
	tt.Scroll(pt(x, y), 0, 40)
	if s.panY == panY {
		t.Error("scrolling over the comparison did not pan the canvas")
	}

	tt.Key(0, ui.KeyEscape)
	if s.compare.active() {
		t.Fatal("Escape left the comparison open")
	}
	if got := colorAt(.25); got != blue {
		t.Errorf("after closing, the canvas shows %v", got)
	}
}

func TestCompareReachesTheVersionSavedBeforeOpening(t *testing.T) {
	a := newCompareEditor(t)
	s := a.cv
	path := a.doc.Path()
	// An earlier session: an agent turned the swatch blue, and the design was
	// saved, so the newest version is the design as it opens.
	addSwatch(s.Doc)
	before, _ := s.Doc.Bytes()
	recordVersion(path, before, history.BeforeAgent)
	setSwatchBlue(s.Doc)
	saved, _ := s.Doc.Bytes()
	recordVersion(path, saved, history.Autosaved)
	s.InvalidateLayout()
	s.savedVersion = versionBeforeOpening(a.doc, s.WS.Commit())

	tt, _, colorAt := compareSwatch(t, a)
	if label := s.compare.label; !strings.HasSuffix(label, string(history.BeforeAgent)) || !tt.HasText(label) {
		t.Fatalf("comparison shows %q, want the version before the agent's changes", label)
	}
	if got := colorAt(.25); got != red {
		t.Errorf("before side = %v, want the version before the agent's changes", got)
	}
	if got := colorAt(.75); got != blue {
		t.Errorf("after side = %v, want the current fill", got)
	}

	// An edit in this session comes first; the saved version is one step on.
	tt.Key(0, ui.KeyEscape)
	if err := s.WS.EditSimple("Set fill", func(d *ble.Document) { d.Find("swatch").Set("fill", "#00ff00") }); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	s.startCompare()
	settle(tt)
	if !tt.HasText("Before: Set fill") {
		t.Fatalf("missing this session's edit: %v", tt.Texts())
	}
	if err := tt.Click("Earlier change"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if got := colorAt(.25); got != red {
		t.Errorf("one step past this session's edits, before = %v, want the saved version", got)
	}
}
