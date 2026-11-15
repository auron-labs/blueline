package editor

import (
	"blueline/internal/ble"
	"testing"
)

func TestInsertStarterKitBringsItsModesAndAddsComponentsOnce(t *testing.T) {
	s := newCanvas(ble.NewDocument())
	s.insertStarterKit()
	n := len(s.Doc.Components())
	if n == 0 {
		t.Fatalf("no components after inserting the starter kit: %s", s.Status)
	}
	if len(s.Doc.Themes["mode"]) == 0 {
		t.Fatal("the starter kit's modes were not added")
	}
	s.insertStarterKit()
	if got := len(s.Doc.Components()); got != n {
		t.Errorf("inserting twice gave %d components, want %d", got, n)
	}
}
