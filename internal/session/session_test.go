package session

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"strings"
	"testing"
)

func TestEditAfterRejectedEditUsesTheRestoredNodes(t *testing.T) {
	s := plainSession(t)
	_ = s.WS.EditSimple("Add", func(d *ble.Document) {
		d.AddChild(nil, ble.NewNode("a", "frame", map[string]any{"width": 100.0, "height": 50.0}))
	})
	stale := s.Layout().ByPath("a").Node

	if err := s.WS.EditSimple("Break", func(d *ble.Document) {
		d.AddChild(nil, ble.NewNode("a", "frame", nil))
	}); err == nil {
		t.Fatal("a duplicate id should be rejected")
	}
	node := s.Layout().ByPath("a").Node
	if node == stale {
		t.Fatal("layout still points at nodes the rejected edit discarded")
	}
	if err := s.WS.EditSimple("Widen", func(*ble.Document) { node.Set("width", 200.0) }); err != nil {
		t.Fatal(err)
	}
	if w, _ := s.Doc.Find("a").Num("width"); w != 200 {
		t.Fatalf("width = %g, want 200", w)
	}
}

// An edit that leaves the document as it was, as a drag step that moves
// nothing does, is not a change to lay out or paint for.
func TestEditThatChangesNothingKeepsTheLayout(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
	 {"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":400,"height":300,"children":[
	  {"id":"a","type":"rectangle","x":10,"y":10,"width":100,"height":80,"fill":"#3366FF"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	s.UseMeasurer(render.Measurer{})
	laid, gen, relaid := s.Layout(), s.LayoutGen(), s.RelaidGen()
	edits := 0
	s.AfterEdit = func() { edits++ }
	if err := s.WS.EditSimple("Move", func(d *ble.Document) { d.Find("a").Set("x", 10.) }); err != nil {
		t.Fatal(err)
	}
	// The canvas gives the session its measurer every frame, which lays
	// everything out again when the document has changed behind its back.
	s.UseMeasurer(render.Measurer{})
	if edits != 0 || s.LayoutGen() != gen || s.RelaidGen() != relaid || s.Layout() != laid {
		t.Fatalf("an edit that changed nothing: %d edits announced, layout generation %d to %d, in full %d to %d", edits, gen, s.LayoutGen(), relaid, s.RelaidGen())
	}
	if err := s.WS.EditSimple("Move", func(d *ble.Document) { d.Find("a").Set("x", 20.) }); err != nil {
		t.Fatal(err)
	}
	s.UseMeasurer(render.Measurer{})
	if edits != 1 || s.LayoutGen() == gen || s.RelaidGen() != relaid {
		t.Fatalf("an edit that moved a layer: %d edits announced, layout generation %d to %d, in full %d to %d", edits, gen, s.LayoutGen(), relaid, s.RelaidGen())
	}
	touched, ok := s.TouchedSince(gen)
	if !ok || len(touched) != 1 || touched[doc.Find("a")] != ble.TouchMoved {
		t.Fatalf("touched since then: %v, told node by node: %v", touched, ok)
	}
	// A change made outside an edit is still laid out for, in full.
	doc.Find("a").Set("width", 50.)
	s.UseMeasurer(render.Measurer{})
	if s.RelaidGen() == relaid {
		t.Fatal("a change behind the session's back was not laid out for")
	}
	if touched, _ := s.TouchedSince(gen); len(touched) != 0 {
		t.Fatalf("after a layout in full, %d nodes are still told as touched", len(touched))
	}
}
