package ble

import (
	"slices"
	"testing"
)

func TestIDAllocatorNeverRepeats(t *testing.T) {
	d := NewDocument()
	d.AddChild(nil, &Node{ID: "p-1", Type: "frame"})
	next := d.IDAllocator()
	got := []string{next("p"), next("p"), next("p")}
	if got[0] != "p-2" || got[1] != "p-3" || got[2] != "p-4" {
		t.Fatalf("ids = %v", got)
	}
}

func TestGeneratedIDMatchesAllocatedIDs(t *testing.T) {
	d := NewDocument()
	next := d.IDAllocator()
	for _, typ := range []string{"frame", "text", "rectangle"} {
		if id := next(typ); !generatedID.MatchString(id) {
			t.Errorf("%s not recognised as generated", id)
		}
	}
	if generatedID.MatchString("hero-1") {
		t.Error("hero-1 recognised as generated")
	}
}

func TestMergeDesignRenamesTakenIDs(t *testing.T) {
	d := NewDocument()
	d.AddChild(nil, &Node{ID: "card", Type: "frame"})
	d.AddChild(nil, &Node{ID: "card-2", Type: "frame"})
	d.Blueline = &BluelineMetadata{SchemaVersion: 1, Comments: []Comment{{ID: "c1", Text: "a", Author: "person", Created: "2026-01-01T00:00:00Z"}}}
	src := NewDocument()
	src.AddChild(nil, &Node{ID: "card", Type: "frame"})
	src.Blueline = &BluelineMetadata{SchemaVersion: 1, Comments: []Comment{{ID: "c1", Text: "b", Author: "person", Created: "2026-01-01T00:00:00Z"}, {ID: "c2", Text: "c", Author: "person", Created: "2026-01-01T00:00:00Z"}}}

	renamed, _, err := d.MergeDesign(src)
	if err != nil {
		t.Fatal(err)
	}
	if renamed["card"] != "card-3" {
		t.Errorf("renamed = %v", renamed)
	}
	ids := make([]string, 0, len(d.Blueline.Comments))
	for _, c := range d.Blueline.Comments {
		ids = append(ids, c.ID)
	}
	if want := []string{"c1", "c2", "c3"}; !slices.Equal(ids, want) {
		t.Errorf("comment ids = %v", ids)
	}
}
