package session

import (
	"blueline/internal/ble"
	"testing"
)

func TestEditAfterRejectedEditUsesTheRestoredNodes(t *testing.T) {
	s := plainSession(t)
	s.WS.EditSimple("Add", func(d *ble.Document) {
		d.AddChild(nil, &ble.Node{Type: "frame", ID: "a", Props: map[string]any{"width": 100.0, "height": 50.0}})
	})
	stale := s.Layout().ByPath("a").Node

	if err := s.WS.EditSimple("Break", func(d *ble.Document) {
		d.AddChild(nil, &ble.Node{Type: "frame", ID: "a"})
	}); err == nil {
		t.Fatal("a duplicate id should be rejected")
	}
	node := s.Layout().ByPath("a").Node
	if node == stale {
		t.Fatal("layout still points at nodes the rejected edit discarded")
	}
	if err := s.WS.EditSimple("Widen", func(d *ble.Document) { node.Set("width", 200.0) }); err != nil {
		t.Fatal(err)
	}
	if w, _ := s.Doc.Find("a").Num("width"); w != 200 {
		t.Fatalf("width = %g, want 200", w)
	}
}
