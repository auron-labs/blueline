package ble

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// An edit through the workspace names the layers it touched, and laying out
// only those again gives the layout a full pass does.
func TestRelayoutOfEditedLayersMatchesFullLayout(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"comp","type":"frame","reusable":true,"layout":"vertical","children":[{"id":"label","type":"text","content":"Hi"}]},
		{"id":"a","type":"frame","x":300,"layout":"horizontal","gap":8,"children":[{"id":"inst","type":"ref","ref":"comp"},{"id":"note","type":"text","content":"note"}]},
		{"id":"b","type":"frame","x":600,"width":200,"height":100,"children":[{"id":"box","type":"rectangle","width":40,"height":40}]},
		{"id":"c","type":"frame","x":900,"width":50,"height":50}
	]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(d)
	laid := d.Layout(nil)
	step := func(name string, fn func(d *Document), wantAll bool) {
		t.Helper()
		if err := w.EditSimple(name, fn); err != nil {
			t.Fatal(err)
		}
		layers, all := w.EditedLayers()
		if all != wantAll {
			t.Fatalf("%s: all = %v", name, all)
		}
		if all {
			laid = d.Layout(nil)
			return
		}
		edited := map[*Node]bool{}
		for _, n := range layers {
			edited[n] = true
		}
		relaid, fresh := d.Relayout(nil, laid, edited), d.Layout(nil)
		paths := func(l *LaidOut) []string { return slices.Sorted(maps.Keys(l.byPath)) }
		if !slices.Equal(paths(relaid), paths(fresh)) {
			t.Fatalf("%s: paths %v, a full layout has %v", name, paths(relaid), paths(fresh))
		}
		if len(relaid.Boxes) != len(fresh.Boxes) {
			t.Fatalf("%s: %d boxes, a full layout has %d", name, len(relaid.Boxes), len(fresh.Boxes))
		}
		for _, path := range paths(fresh) {
			if got, want := relaid.Boxes[relaid.ByPath(path)], fresh.Boxes[fresh.ByPath(path)]; got != want {
				t.Fatalf("%s: %s at %+v, a full layout puts it at %+v", name, path, got, want)
			}
		}
		for i, r := range fresh.Roots {
			if relaid.Roots[i].Path() != r.Path() {
				t.Fatalf("%s: root %d is %s, a full layout has %s", name, i, relaid.Roots[i].Path(), r.Path())
			}
		}
		laid = relaid
	}
	step("resize a child", func(d *Document) { d.Find("box").Set("width", 120.) }, false)
	step("delete a layer", func(d *Document) { d.Find("c").Remove() }, false)
	step("add a layer", func(d *Document) { d.AddChild(nil, &Node{ID: "e", Type: "frame", props: map[string]any{"width": 10.}}) }, false)
	step("edit text beside an instance", func(d *Document) { d.Find("note").Set("content", "a longer note") }, false)
	step("edit the component", func(d *Document) { d.Find("label").Set("content", "Hello there") }, true)
	step("move a layer back", func(d *Document) { d.Find("b").Set("x", 10.) }, false)
	// Removing a layer that others follow shifts them, but edits none of them.
	if err := w.EditSimple("delete a middle layer", func(d *Document) { d.Find("a").Remove() }); err != nil {
		t.Fatal(err)
	}
	if layers, all := w.EditedLayers(); all || len(layers) != 0 {
		t.Fatalf("delete a middle layer: edited %d layers, all = %v", len(layers), all)
	}
}
