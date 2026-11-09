package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// multiDoc has free-positioned rectangles (a, b, c), a vertical stack whose
// children are placed by auto layout, and a colour token.
const multiDoc = `{"version":"2.22","variables":{"brand":{"type":"color","value":"#112233"}},"children":[
 {"type":"frame","id":"one","x":0,"y":0,"width":400,"height":300,"layout":"none","children":[
  {"type":"rectangle","id":"a","x":20,"y":20,"width":60,"height":40,"opacity":0.5,"fill":"#111111"},
  {"type":"rectangle","id":"b","x":120,"y":20,"width":60,"height":60,"opacity":0.5,"fill":"#222222"},
  {"type":"rectangle","id":"c","x":220,"y":20,"width":60,"height":40,"opacity":0.5,"fill":"$brand"},
  {"type":"frame","id":"stack","x":20,"y":120,"width":100,"height":200,"layout":"vertical","children":[
   {"type":"rectangle","id":"f1","width":80,"height":30},
   {"type":"rectangle","id":"f2","width":80,"height":30}]}]}]}`

func multiSession(t *testing.T, ids ...string) *session {
	t.Helper()
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prev })
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	doc, err := pen.Parse(strings.NewReader(multiDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.panX, s.panY = 0, 0
	s.refresh()
	for _, id := range ids {
		s.sel = append(s.sel, "one/"+id)
	}
	return s
}

func multiNum(t *testing.T, s *session, id, key string) float64 {
	t.Helper()
	n, _ := pen.Number(s.doc.Find(id).Props[key])
	return n
}

func TestDraggingAMemberMovesTheWholeSelection(t *testing.T) {
	s := multiSession(t, "a", "b")
	s.press(P{150, 50}, ui.InputEvent{}) // on b
	s.dragMove(P{170, 60}, ui.InputEvent{})
	s.drop(P{170, 60}, ui.InputEvent{})
	if len(s.sel) != 2 {
		t.Fatalf("selection after drag = %v, want both layers", s.sel)
	}
	for _, id := range []string{"a", "b"} {
		if x := multiNum(t, s, id, "x"); x != map[string]float64{"a": 40, "b": 140}[id] {
			t.Fatalf("%s x = %v, want it moved by 20", id, x)
		}
	}
	if x := multiNum(t, s, "c", "x"); x != 220 {
		t.Fatalf("unselected layer moved to %v", x)
	}
}

func TestReleasingOnAMemberNarrowsTheSelection(t *testing.T) {
	s := multiSession(t, "a", "b")
	clickAt(s, 150, 50)
	if len(s.sel) != 1 || s.sel[0] != "one/b" {
		t.Fatalf("selection after click = %v, want the pressed layer", s.sel)
	}
}

func multiInspectorTester(s *session) (*ui.Tester, *editorApp) {
	a := &editorApp{sess: s}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.inspector(c) }, 288, 1600)
	return tt, a
}

// typeInField types into the input of a labelled inspector row, which sits to
// the right of the row's own text label.
func typeInField(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %q field in %v", label, tt.Texts())
	}
	tt.ClickAt(r.X+r.W+40, r.Y+r.H/2)
	tt.Key(ui.Ctrl, ui.KeyA)
	for _, r := range text { // one keystroke per frame, as a person types
		tt.Type(string(r))
		tt.Frame()
	}
}

func TestMultiInspectorShowsCommonValuesAndMixedOnes(t *testing.T) {
	s := multiSession(t, "a", "b")
	sel := s.selectionNodes()
	for _, tc := range []struct {
		property, kind, text string
		common               bool
	}{
		{"width", "number", "60", true},
		{"height", "number", "", false},
		{"opacity", "percent", "50", true},
		{"fill", "color", "", false},
	} {
		text, common, bound := s.multiValue(sel, tc.property, tc.kind)
		if common != tc.common || bound || common && text != tc.text {
			t.Errorf("%s: text=%q common=%v bound=%v, want %q common=%v", tc.property, text, common, bound, tc.text, tc.common)
		}
	}
}

func TestMultiInspectorEditAppliesToEveryLayerInOneUndoStep(t *testing.T) {
	s := multiSession(t, "a", "b")
	tt, _ := multiInspectorTester(s)
	typeInField(t, tt, "H", "75")
	for _, id := range []string{"a", "b"} {
		if h := multiNum(t, s, id, "height"); h != 75 {
			t.Fatalf("%s height = %v, want 75", id, h)
		}
	}
	typeInField(t, tt, "Opacity", "25")
	if o := multiNum(t, s, "a", "opacity"); o != 0.25 {
		t.Fatalf("opacity = %v, want a quarter", o)
	}
	s.ws.Undo()
	if o := multiNum(t, s, "b", "opacity"); o != 0.5 {
		t.Fatalf("opacity after undo = %v, want it restored on every layer", o)
	}
	if h := multiNum(t, s, "b", "height"); h != 75 {
		t.Fatalf("undo went past the opacity edit: height = %v", h)
	}
	s.ws.Undo()
	if h, h2 := multiNum(t, s, "a", "height"), multiNum(t, s, "b", "height"); h != 40 || h2 != 60 {
		t.Fatalf("heights after undo = %v, %v, want the originals", h, h2)
	}
}

func TestMultiInspectorLeavesTokenBoundValuesAlone(t *testing.T) {
	s := multiSession(t, "a", "c")
	tt, _ := multiInspectorTester(s)
	if !tt.HasText("Bound to tokens") {
		t.Fatalf("bound fill not marked read-only: %v", tt.Texts())
	}
	if _, ok := tt.Find("Color colour"); ok {
		t.Fatal("bound fill offers a colour picker")
	}
	if fill := s.doc.Find("c").Props["fill"]; fill != "$brand" {
		t.Fatalf("fill = %v, want the token kept", fill)
	}
	typeInField(t, tt, "W", "90")
	if fill, w := s.doc.Find("c").Props["fill"], multiNum(t, s, "c", "width"); fill != "$brand" || w != 90 {
		t.Fatalf("fill=%v width=%v, want other properties edited and the token kept", fill, w)
	}
}

func TestMultiInspectorOffersPositionOnlyForFreeLayers(t *testing.T) {
	s := multiSession(t, "a", "b")
	tt, _ := multiInspectorTester(s)
	if _, ok := tt.Find("X"); !ok {
		t.Fatalf("free layers have no X field: %v", tt.Texts())
	}
	s = multiSession(t, "a", "stack/f1")
	tt, _ = multiInspectorTester(s)
	if _, ok := tt.Find("X"); ok {
		t.Fatalf("X offered with a layer placed by auto layout: %v", tt.Texts())
	}
}

func TestMultiFieldsKeepPartialTyping(t *testing.T) {
	for _, c := range []struct {
		label, typed, property string
		want                   float64
	}{
		{"X", "12.5", "x", 12.5},
		{"Y", "-5", "y", -5},
		{"Radius", "2.5", "cornerRadius", 2.5},
	} {
		t.Run(c.label, func(t *testing.T) {
			s := multiSession(t, "a", "b")
			tt, _ := multiInspectorTester(s)
			typeInField(t, tt, c.label, c.typed)
			for _, id := range []string{"a", "b"} {
				if got := multiNum(t, s, id, c.property); got != c.want {
					t.Fatalf("%s %s = %v after typing %q, want %v", id, c.property, got, c.typed, c.want)
				}
			}
		})
	}
}

func TestMixedColourFieldAcceptsATypedHex(t *testing.T) {
	s := multiSession(t, "a", "b")
	tt, _ := multiInspectorTester(s)
	typeInField(t, tt, "Color", "#ff0000")
	for _, id := range []string{"a", "b"} {
		if got := s.doc.Find(id).Props["fill"]; got != "#FF0000" {
			t.Fatalf("%s fill = %v", id, got)
		}
	}
}
