package ble

import (
	"encoding/json"
	"strings"
	"testing"
)

const scaleDoc = `{"version":"1","variables":{"radius":{"type":"number","value":6}},"children":[
 {"id":"chip","type":"frame","reusable":true,"width":80,"height":30,"cornerRadius":4,"strokeWidth":1,"stroke":"#000000","children":[
   {"id":"chip-label","type":"text","content":"Chip","fontSize":12}]},
 {"id":"screen","type":"frame","x":100,"y":50,"width":400,"height":300,"layout":"vertical","gap":8,"padding":[10,20],"children":[
   {"id":"card","type":"rectangle","width":"fill_container(120)","height":60,"cornerRadius":[4,4,0,0],
    "stroke":"#111111","strokeWidth":{"top":2,"bottom":1},
    "effect":[{"type":"shadow","offset":{"x":0,"y":4},"blur":10,"spread":2,"color":"#00000040"},{"type":"background_blur","radius":8},{"type":"noise","size":2,"density":0.3}]},
   {"id":"bound","type":"rectangle","width":50,"height":20,"cornerRadius":"$radius","strokeWidth":"$radius","stroke":"#222222"},
   {"id":"copy","type":"text","content":"Hello","fontSize":14,"letterSpacing":0.5,"lineHeight":1.4},
   {"id":"plain","type":"text","content":"Plain"},
   {"id":"pinned","type":"rectangle","layoutPosition":"absolute","x":30,"y":40,"width":10,"height":10},
   {"id":"tag","type":"ref","ref":"chip","width":100,"descendants":{"chip-label":{"fontSize":20}}}]}]}`

func parseScaleDoc(t *testing.T) *Workspace {
	t.Helper()
	d, err := Parse(strings.NewReader(scaleDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return NewWorkspace(d)
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestScaleNodesScalesLengthsAndContents(t *testing.T) {
	ws := parseScaleDoc(t)
	d := ws.Doc
	if err := ws.EditSimple("Scale", func(d *Document) {
		if err := d.ScaleNodes([]string{"screen"}, 2, Point{X: 100, Y: 50}, nil); err != nil {
			t.Fatal(err)
		}
	}); err != nil {
		t.Fatal(err)
	}

	screen := d.Find("screen")
	for key, want := range map[string]float64{"x": 100, "y": 50, "width": 800, "height": 600, "gap": 16} {
		if got := screen.NumOr(key, -1); got != want {
			t.Errorf("screen %s = %v, want %v", key, got, want)
		}
	}
	if got := marshal(t, screen.Value("padding")); got != "[20,40]" {
		t.Errorf("padding = %s", got)
	}

	card := d.Find("card")
	if got := card.Str("width"); got != "fill_container(240)" {
		t.Errorf("fill fallback = %q", got)
	}
	if got := marshal(t, card.Value("cornerRadius")); got != "[8,8,0,0]" {
		t.Errorf("cornerRadius = %s", got)
	}
	if got := marshal(t, card.Value("strokeWidth")); got != `{"bottom":2,"top":4}` {
		t.Errorf("strokeWidth = %s", got)
	}
	if got := marshal(t, card.Value("effect")); got !=
		`[{"blur":20,"color":"#00000040","offset":{"x":0,"y":8},"spread":4,"type":"shadow"},{"radius":16,"type":"background_blur"},{"density":0.3,"size":4,"type":"noise"}]` {
		t.Errorf("effect = %s", got)
	}

	copyNode := d.Find("copy")
	if got := copyNode.NumOr("fontSize", 0); got != 28 {
		t.Errorf("fontSize = %v", got)
	}
	if got := copyNode.NumOr("letterSpacing", 0); got != 1 {
		t.Errorf("letterSpacing = %v", got)
	}
	if got := copyNode.NumOr("lineHeight", 0); got != 1.4 {
		t.Errorf("lineHeight ratio changed to %v", got)
	}
	if got := d.Find("plain").NumOr("fontSize", 0); got != 32 {
		t.Errorf("default font size scaled to %v, want 32", got)
	}
	pinned := d.Find("pinned")
	if pinned.NumOr("x", 0) != 60 || pinned.NumOr("y", 0) != 80 || pinned.NumOr("width", 0) != 20 {
		t.Errorf("absolute child = %v", pinned.props)
	}
	if d.Find("card").Has("x") {
		t.Errorf("flow child gained a position: %v", d.Find("card").props)
	}
}

func TestScaleNodesLeavesBindingsAndComponentsAlone(t *testing.T) {
	ws := parseScaleDoc(t)
	d := ws.Doc
	if err := d.ScaleNodes([]string{"screen"}, 2, Point{}, nil); err != nil {
		t.Fatal(err)
	}
	bound := d.Find("bound")
	if bound.Str("cornerRadius") != "$radius" || bound.Str("strokeWidth") != "$radius" {
		t.Errorf("bindings changed: %v", bound.props)
	}
	if bound.NumOr("width", 0) != 100 {
		t.Errorf("bound node still scales its box: %v", bound.props)
	}
	chip := d.Find("chip")
	if chip.NumOr("cornerRadius", 0) != 4 || d.Find("chip-label").NumOr("fontSize", 0) != 12 {
		t.Errorf("component definition changed: %v %v", chip.props, d.Find("chip-label").props)
	}
}

func TestScaleNodesInstanceScalesThroughOverrides(t *testing.T) {
	ws := parseScaleDoc(t)
	d := ws.Doc
	if err := d.ScaleNodes([]string{"tag"}, 2, Point{}, nil); err != nil {
		t.Fatal(err)
	}
	tag := d.Find("tag")
	if tag.NumOr("width", 0) != 200 || tag.NumOr("height", 0) != 60 || tag.NumOr("cornerRadius", 0) != 8 || tag.NumOr("strokeWidth", 0) != 2 {
		t.Errorf("instance props = %v", tag.props)
	}
	if got := tag.Override("chip-label")["fontSize"]; got != 40.0 {
		t.Errorf("override fontSize = %v, want 40 (scaled from the overridden 20)", got)
	}
}

func TestScaleNodesRoundTripAndUndo(t *testing.T) {
	ws := parseScaleDoc(t)
	before, _ := ws.Doc.Bytes()
	anchor := Point{X: 100, Y: 50}

	ws.BeginGesture()
	for _, f := range []float64{2, 1.5, 0.5} {
		if err := ws.EditSimple("Scale", func(d *Document) {
			if err := d.ScaleNodes([]string{"screen", "tag"}, f, anchor, nil); err != nil {
				t.Fatal(err)
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	ws.EndGesture()
	if ws.UndoDepth() != 1 {
		t.Fatalf("undo depth = %d, want one step for the gesture", ws.UndoDepth())
	}
	if got := ws.Doc.Find("screen").NumOr("gap", 0); got != 12 {
		t.Errorf("gap after x2, x1.5, x0.5 = %v, want 12", got)
	}
	if !ws.Undo() {
		t.Fatal("undo failed")
	}
	if after, _ := ws.Doc.Bytes(); string(after) != string(before) {
		t.Errorf("undo did not restore the document")
	}
}

func TestScaleNodesRejectsBadInput(t *testing.T) {
	ws := parseScaleDoc(t)
	if err := ws.Doc.ScaleNodes([]string{"screen"}, 0, Point{}, nil); err == nil {
		t.Error("zero factor accepted")
	}
	if err := ws.Doc.ScaleNodes([]string{"missing"}, 2, Point{}, nil); err == nil {
		t.Error("missing node accepted")
	}
}

func TestRestoreNodeRescalesFromTheStart(t *testing.T) {
	ws := parseScaleDoc(t)
	base := ws.Doc.Find("screen").Clone()
	for _, f := range []float64{3, 1.25} {
		if err := ws.Doc.RestoreNode(base); err != nil {
			t.Fatal(err)
		}
		if err := ws.Doc.ScaleNodes([]string{"screen"}, f, Point{X: 100, Y: 50}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := ws.Doc.Find("screen").NumOr("width", 0); got != 500 {
		t.Errorf("width = %v, want 500", got)
	}
	if ws.Doc.Find("card").Parent() != ws.Doc.Find("screen") {
		t.Error("restored children are detached from their parent")
	}
}
