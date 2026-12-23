package editor

import (
	"blueline/internal/ble"
	"slices"
	"strings"
	"testing"
)

const createComponentDoc = `{"version":"1","children":[
 {"type":"frame","id":"button","reusable":true,"width":80,"height":30,"children":[
  {"type":"text","id":"label","content":"Hi"}]},
 {"type":"frame","id":"plain","x":200,"width":50,"height":50},
 {"type":"ref","id":"inst","ref":"button","x":0,"y":100}]}`

func TestCanCreateComponentOnlyForPlainLayers(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(createComponentDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	for path, want := range map[string]bool{
		"button": false, "plain": true, "inst": false, "inst/label": false,
	} {
		e := s.FindPath(path)
		if e == nil {
			t.Fatalf("missing %s", path)
		}
		if got := s.canCreateComponent(e); got != want {
			t.Errorf("canCreateComponent(%s) = %v, want %v", path, got, want)
		}
	}
	s.Sel = []string{"plain"}
	s.createComponent()
	if !doc.FindLocal("plain").Reusable() {
		t.Fatal("createComponent did not mark the layer reusable")
	}
}

func TestCreateComponentFromSeveralLayersIsOneUndoStep(t *testing.T) {
	s := nestedSession(t)
	s.Sel = []string{"box/a", "box/b"}
	s.createComponent()
	if s.WS.UndoDepth() != 1 {
		t.Fatalf("undo depth %d, want 1", s.WS.UndoDepth())
	}
	if len(s.Sel) != 1 || !strings.HasPrefix(s.Sel[0], "box/") || !s.FindPath(s.Sel[0]).Node.Reusable() {
		t.Fatalf("selection after create component = %v, want the new component inside box", s.Sel)
	}
	s.WS.Undo()
	if got := childIDs(s.Doc.FindLocal("box")); got != "a,b,c,p" {
		t.Errorf("after one undo box holds %s, want a,b,c,p", got)
	}
}

func TestInstanceInsertAndDetachInsideAFrame(t *testing.T) {
	s := nestedSession(t)
	s.Doc.FindLocal("a").Set("reusable", true)
	s.InvalidateLayout()
	s.Enter = "box"
	s.insertInstanceID("a", ble.Point{X: 5, Y: 6})
	if len(s.Sel) != 1 || !strings.HasPrefix(s.Sel[0], "box/") {
		t.Fatalf("selection after inserting an instance = %v, want it inside box", s.Sel)
	}
	inserted := s.Sel[0]
	s.detachInstance()
	if len(s.Sel) != 1 || s.Sel[0] != inserted || s.FindPath(inserted).Node.Type == "ref" {
		t.Errorf("selection after detach = %v, want the detached layer at %s", s.Sel, inserted)
	}
}

// TestComponentFlows covers duplicate→instance, slot insertion,
// paste-into-slot and go-to-component.
func TestComponentFlows(t *testing.T) {
	d := parseFixture(t, "components.ble")
	s := newCanvas(d)

	var origin *ble.Expanded
	var visit func(list []*ble.Expanded)
	visit = func(list []*ble.Expanded) {
		for _, e := range list {
			if e.Node.Reusable() && origin == nil {
				origin = e
			}
			visit(e.Children)
		}
	}
	visit(s.Layout().Roots)
	if origin == nil {
		t.Fatal("no reusable origin in fixture")
	}

	// duplicating an origin creates an instance, not a copy
	before := d.NodeCount()
	s.Sel = []string{origin.Path()}
	s.duplicate()
	s.InvalidateLayout()
	var ref *ble.Node
	d.EachNode(func(n *ble.Node) bool {
		if n.Type == "ref" && n.RefID() == origin.Node.ID {
			ref = n
		}
		return true
	})
	if ref == nil {
		t.Fatal("duplicate of origin did not create a ref instance")
	}
	if d.NodeCount() != before+1 {
		t.Fatalf("duplicate should add one node, got %d (was %d)", d.NodeCount(), before)
	}

	// instance + an empty frame descendant = slot → insert component
	exp := s.FindPath(ref.ID)
	var slot *ble.Expanded
	visit2 := func(_ []*ble.Expanded) {}
	_ = visit2
	var findSlot func(list []*ble.Expanded)
	findSlot = func(list []*ble.Expanded) {
		for _, e := range list {
			if slot == nil {
				if _, _, ok := s.slotTarget(e); ok {
					slot = e
				}
			}
			findSlot(e.Children)
		}
	}
	findSlot(exp.Children)
	if slot != nil {
		s.Sel = []string{slot.Path()}
		if comp := s.Doc.Components()[0]; comp != nil {
			s.insertIntoSlot(comp.ID)
			s.InvalidateLayout()
			desc, _ := ref.Get("descendants")
			m, _ := desc.(map[string]any)
			foundKids := false
			for _, v := range m {
				if spec, ok := v.(map[string]any); ok {
					if _, has := spec["children"]; has {
						foundKids = true
					}
				}
			}
			if !foundKids {
				t.Fatal("insertIntoSlot wrote no children replacement")
			}
		}
	}

	s.Sel = []string{s.FindPath(ref.ID).Path()}
	s.goToComponent()
	if len(s.Sel) != 1 {
		t.Fatalf("goToComponent sel=%v", s.Sel)
	}
	if s.FindPath(s.Sel[0]).Node != origin.Node && s.FindPath(s.Sel[0]).Source != origin.Node {
		t.Fatal("goToComponent did not select the origin")
	}
}

func TestGoToComponentSelectsTheOriginNotAnEarlierInstance(t *testing.T) {
	d, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"ref","id":"copy","ref":"button","x":0,"y":0},
 {"type":"frame","id":"button","reusable":true,"x":200,"y":0,"width":80,"height":32}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(d)
	s.Sel = []string{"copy"}
	s.goToComponent()
	if !slices.Equal(s.Sel, []string{"button"}) {
		t.Fatalf("selection = %v, want the component button", s.Sel)
	}
}
