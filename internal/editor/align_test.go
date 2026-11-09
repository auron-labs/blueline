package editor

import (
	"strings"
	"testing"

	"penpoc/internal/pen"
)

// alignDoc nests the layers under offset parents, so a mix-up between
// document space and parent-relative x/y moves them to the wrong place.
// In document space: a 140..180 (w40), b 200..300 (w100), c 330..350 (w20);
// the stack's children are placed by auto layout.
const alignDoc = `{"version":"2.22","children":[
 {"type":"frame","id":"screen","x":100,"y":50,"width":500,"height":400,"layout":"none","children":[
  {"type":"frame","id":"box","x":30,"y":40,"width":300,"height":200,"layout":"none","children":[
   {"type":"rectangle","id":"b","x":70,"y":60,"width":100,"height":30},
   {"type":"rectangle","id":"a","x":10,"y":20,"width":40,"height":50},
   {"type":"rectangle","id":"c","x":200,"y":100,"width":20,"height":10},
   {"type":"frame","id":"stack","x":0,"y":150,"width":100,"height":50,"layout":"vertical","children":[
    {"type":"rectangle","id":"f1","width":80,"height":20}]}]}]}]}`

func alignSession(t *testing.T, ids ...string) *session {
	t.Helper()
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prev })
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	doc, err := pen.Parse(strings.NewReader(alignDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	for _, id := range ids {
		s.sel = append(s.sel, "screen/box/"+id)
	}
	return s
}

// pos reads a layer's x and y as the document stores them, relative to its parent.
func pos(t *testing.T, s *session, id string) (x, y float64) {
	t.Helper()
	return multiNum(t, s, id, "x"), multiNum(t, s, id, "y")
}

func TestAlignMultiSelectionToTheUnionBox(t *testing.T) {
	// Union box in the box's space: x 10..220, y 20..110.
	for _, tc := range []struct {
		kind   string
		ax, ay float64
		bx, by float64
		cx, cy float64
	}{
		{"left", 10, 20, 10, 60, 10, 100},
		{"hcenter", 95, 20, 65, 60, 105, 100},
		{"right", 180, 20, 120, 60, 200, 100},
		{"top", 10, 20, 70, 20, 200, 20},
		{"vcenter", 10, 40, 70, 50, 200, 60},
		{"bottom", 10, 60, 70, 80, 200, 100},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			s := alignSession(t, "a", "b", "c")
			s.alignSelection(tc.kind)
			for id, want := range map[string][2]float64{"a": {tc.ax, tc.ay}, "b": {tc.bx, tc.by}, "c": {tc.cx, tc.cy}} {
				if x, y := pos(t, s, id); x != want[0] || y != want[1] {
					t.Errorf("%s at %v,%v, want %v,%v", id, x, y, want[0], want[1])
				}
			}
		})
	}
}

func TestAlignLoneLayerWithinItsParent(t *testing.T) {
	for kind, want := range map[string][2]float64{
		"left": {0, 60}, "right": {200, 60}, "hcenter": {100, 60},
		"top": {70, 0}, "bottom": {70, 170}, "vcenter": {70, 85},
	} {
		s := alignSession(t, "b")
		s.alignSelection(kind)
		if x, y := pos(t, s, "b"); x != want[0] || y != want[1] {
			t.Errorf("%s: b at %v,%v, want %v,%v", kind, x, y, want[0], want[1])
		}
	}
}

func TestAlignIsOneUndoStep(t *testing.T) {
	s := alignSession(t, "a", "b", "c")
	s.alignSelection("left")
	s.ws.Undo()
	s.refresh()
	for id, want := range map[string][2]float64{"a": {10, 20}, "b": {70, 60}, "c": {200, 100}} {
		if x, y := pos(t, s, id); x != want[0] || y != want[1] {
			t.Errorf("%s at %v,%v after undoing, want %v,%v", id, x, y, want[0], want[1])
		}
	}
}

func TestDistributeEqualisesGapsAndKeepsTheOutermostLayers(t *testing.T) {
	s := alignSession(t, "c", "a", "b") // not in position order
	s.distributeSelection(true)
	// a 10..50 and c 200..220 stay; b (w100) gets gaps of 25.
	if x, _ := pos(t, s, "a"); x != 10 {
		t.Errorf("a x = %v, want it in place", x)
	}
	if x, _ := pos(t, s, "c"); x != 200 {
		t.Errorf("c x = %v, want it in place", x)
	}
	if x, y := pos(t, s, "b"); x != 75 || y != 60 {
		t.Errorf("b at %v,%v, want x 75 with y unchanged", x, y)
	}
	s.ws.Undo()
	s.refresh()
	if x, _ := pos(t, s, "b"); x != 70 {
		t.Errorf("b x = %v after one undo, want 70", x)
	}

	s.distributeSelection(false) // a 20..70, b 60..90, c 100..110 -> b between
	if _, y := pos(t, s, "b"); y != 70 {
		t.Errorf("b y = %v, want 70", y)
	}
}

func TestAlignLeavesAutoLayoutChildrenAlone(t *testing.T) {
	s := alignSession(t, "a", "c", "stack/f1")
	if _, ok := s.boxes[s.byPath["screen/box/stack/f1"]]; !ok {
		t.Fatal("auto layout child has no box")
	}
	s.alignSelection("right")
	// The union covers only a and c (x 10..220), not the stack child at x 30.
	if x, _ := pos(t, s, "a"); x != 180 {
		t.Errorf("a x = %v, want 180", x)
	}
	if got := s.doc.Find("f1").Props["x"]; got != nil {
		t.Errorf("auto layout child given x = %v", got)
	}

	s = alignSession(t, "stack/f1")
	if _, _, ok := s.alignTarget(); ok {
		t.Error("a lone auto layout child can be aligned")
	}
}

func TestAlignSnapsToWholePixels(t *testing.T) {
	s := alignSession(t, "b")
	appPrefs.SnapPixel = true
	s.setProp(s.byPath["screen/box/b"], "width", 101.0) // centre lands on x 99.5
	s.refresh()
	s.alignSelection("hcenter")
	if x, _ := pos(t, s, "b"); x != 100 {
		t.Errorf("b x = %v, want a whole pixel", x)
	}
}

func TestAlignmentButtonsInTheInspector(t *testing.T) {
	s := alignSession(t, "a", "b", "c")
	tt, _ := multiInspectorTester(s)
	if err := tt.Click("Align right"); err != nil {
		t.Fatal(err)
	}
	if x, _ := pos(t, s, "a"); x != 180 {
		t.Errorf("a x = %v after clicking Align right, want 180", x)
	}
	if err := tt.Click("Distribute horizontal spacing"); err != nil {
		t.Fatal(err)
	}

	s = alignSession(t, "a", "b")
	tt, _ = multiInspectorTester(s)
	if _, ok := tt.Find("Distribute horizontal spacing"); ok {
		t.Error("distribute offered for two layers")
	}

	s = alignSession(t, "b")
	tt, _ = multiInspectorTester(s)
	if err := tt.Click("Align top"); err != nil {
		t.Fatal(err)
	}
	if _, y := pos(t, s, "b"); y != 0 {
		t.Errorf("b y = %v, want it at the parent's top", y)
	}

	s = alignSession(t, "stack/f1")
	tt, _ = multiInspectorTester(s)
	if _, ok := tt.Find("Align left"); ok {
		t.Error("alignment offered for a layer placed by auto layout")
	}
}
