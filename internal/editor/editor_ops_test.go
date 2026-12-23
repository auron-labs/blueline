package editor

import (
	"blueline/internal/ble"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

// TestEditorOps exercises arrange/clipboard/align/flip/rotate/select
// operations on a session.
func TestEditorOps(t *testing.T) {
	d := parseFixture(t, "nested-frame.ble")
	s := newCanvas(d)

	// select the outer frame then everything at top level
	var top string
	for _, e := range s.layout().Roots {
		top = e.Path()
		break
	}
	s.Sel = []string{top}
	s.selectAll()
	if len(s.Sel) != len(s.layout().Roots) {
		t.Fatalf("selectAll: %d sel, want %d", len(s.Sel), len(s.layout().Roots))
	}

	raw, n, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}
	before := d.NodeCount()
	s.Sel = []string{top}
	s.pasteRaw(raw, false)
	if d.NodeCount() <= before || d.NodeCount()-before < n {
		t.Fatalf("paste: %d nodes (was %d, payload %d)", d.NodeCount(), before, n)
	}
	if !s.WS.Undo() || d.NodeCount() != before {
		t.Fatal("undo did not restore node count after paste")
	}

	s.Sel = []string{top}
	s.flip(true)
	e := s.FindPath(top)
	if v, _ := d.EvalBool(e.Node, "flipX", s.Doc.ThemeAt(e)); !v {
		t.Fatal("flip did not set flipX")
	}
	s.WS.Undo()
	s.InvalidateLayout() // a "frame": undo restores fresh nodes

	// align moves the node to the union's left edge (itself → no-op-ish but no error)
	s.alignSelection("hcenter")
	s.InvalidateLayout()
	if s.Status != "" {
		t.Fatalf("align status: %s", s.Status)
	}

	s.Sel = []string{top}
	s.beginRotate(ble.Point{X: 50, Y: 50})
	if s.drag == nil {
		t.Fatal("beginRotate did not start a gesture")
	}
	s.applyRotate(s.drag, ble.Point{X: 50, Y: 90}, false)
	s.drop(ble.Point{X: 50, Y: 90}, ui.InputEvent{})
	s.InvalidateLayout()
	e = s.FindPath(top)
	rot, _ := d.EvalNum(e.Node, "rotation", s.Doc.ThemeAt(e))
	if rot == 0 {
		t.Fatal("rotation not applied")
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("doc invalid after rotate: %v", err)
	}
	if !s.WS.Undo() {
		t.Fatal("rotate undo missing")
	}
}

// TestCrossDocClipboard pastes a component ref + variables from one
// document into another and verifies defs/vars travel and conflicts
// keep both values.
func TestCrossDocClipboard(t *testing.T) {
	src := parseFixture(t, "components.ble")
	s := newCanvas(src)

	// copy an instance node if any ref exists, else the origin
	var target *ble.Expanded
	var visit func(list []*ble.Expanded)
	visit = func(list []*ble.Expanded) {
		for _, e := range list {
			if target == nil && (e.Node.Type == "ref" || e.Node.Reusable()) {
				target = e
			}
			visit(e.Children)
		}
	}
	visit(s.Layout().Roots)
	if target == nil {
		t.Fatal("no component in fixture")
	}
	// source doc gets a variable the copy needs
	src.Variables = map[string]*ble.Variable{"brand": {Type: "color", Value: "#FF0000"}}
	target.Node.Set("fill", "$brand")
	s.Sel = []string{target.Path()}
	raw, _, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}

	dst := ble.NewDocument()
	// conflicting variable of a different value stays; incoming renames
	dst.Variables = map[string]*ble.Variable{"brand": {Type: "color", Value: "#0000FF"}}
	s2 := newCanvas(dst)
	s2.pasteRaw(raw, false)

	if dst.Variables["brand"].Value != "#0000FF" {
		t.Fatal("existing variable was clobbered")
	}
	if len(dst.Variables) != 2 {
		t.Fatalf("conflicting var not kept both: %v", dst.Variables)
	}
	// if the copied node was a ref, its origin must have been imported
	if target.Node.Type == "ref" && dst.Reusable(target.Node.RefID()) == nil {
		t.Fatal("ref origin was not carried into destination doc")
	}
	if err := dst.Validate(); err != nil {
		t.Fatalf("destination invalid after paste: %v", err)
	}
}
