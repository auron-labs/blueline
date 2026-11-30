package ble

import (
	"slices"
	"strings"
	"testing"
)

func TestMergeClipDefsLeavesTheSystemsAxisToTheSystem(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	delete(d.Themes, "mode")
	notes, err := d.MergeClipDefs(nil, nil, nil, nil, map[string][]string{"mode": {"Dark", "Cabinet"}, "density": {"Compact"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if modes := d.Themes["mode"]; len(modes) != 0 {
		t.Errorf("pasted modes shadow the system's: %v", modes)
	}
	if !slices.Equal(d.Themes["density"], []string{"Compact"}) {
		t.Errorf("an axis the system lacks was not added: %v", d.Themes)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "mode Dark") {
		t.Errorf("notes: %v", notes)
	}
}
