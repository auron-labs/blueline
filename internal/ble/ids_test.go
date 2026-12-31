package ble

import (
	"slices"
	"strings"
	"testing"
)

func TestIDAllocatorSkipsIDsInUse(t *testing.T) {
	d := NewDocument()
	d.AddChild(nil, &Node{ID: "frame-1", Type: "frame"})
	draws := []int{1, 2, 2, 1, 3}
	next := idAllocator(d.usedIDs(), func() int {
		n := draws[0]
		draws = draws[1:]
		return n
	})
	if got := []string{next("frame"), next("frame")}; !slices.Equal(got, []string{"frame-2", "frame-3"}) {
		t.Fatalf("ids = %v", got)
	}
}

func TestIDAllocatorNeverRepeats(t *testing.T) {
	next := NewDocument().IDAllocator()
	seen := map[string]bool{}
	for range 10_000 {
		id := next("frame")
		if seen[id] {
			t.Fatalf("%s returned twice", id)
		}
		seen[id] = true
	}
}

// Layers added to one file on two git branches end up in one file when the
// branches are merged.
func TestLayersAddedToTwoCopiesMerge(t *testing.T) {
	const src = `{"version":"1","children":[
		{"id":"left","type":"frame"},
		{"id":"right","type":"frame"},
		{"id":"text-1","type":"text","content":"a"}]}`
	parse := func(data string) *Document {
		d, err := Parse(strings.NewReader(data), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	const added = 20
	ours, theirs := parse(src), parse(src)
	for range added {
		ours.AddChild(ours.Find("left"), NewNode("", "text", map[string]any{"content": "ours"}))
		theirs.AddChild(theirs.Find("right"), NewNode("", "text", map[string]any{"content": "theirs"}))
	}
	for _, n := range theirs.Find("right").Children() {
		ours.AddChild(ours.Find("right"), n.Clone())
	}
	data, err := ours.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	merged := parse(string(data))
	for _, id := range []string{"left", "right"} {
		if got := len(merged.Find(id).Children()); got != added {
			t.Errorf("%s holds %d layers, want %d", id, got, added)
		}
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
	if !generatedID.MatchString("frame-3") {
		t.Error("frame-3, numbered in sequence, not recognised as generated")
	}
	for _, id := range []string{"hero-1", "text-title"} {
		if generatedID.MatchString(id) {
			t.Errorf("%s recognised as generated", id)
		}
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
