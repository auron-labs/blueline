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
		{"id":"c","type":"frame","x":900,"width":50,"height":50},
		{"id":"outer","type":"frame","reusable":true,"x":1200,"layout":"vertical","children":[{"id":"nested","type":"ref","ref":"comp"}]},
		{"id":"f","type":"frame","x":1500,"layout":"vertical","children":[{"id":"inst2","type":"ref","ref":"outer"}]},
		{"id":"plain","type":"frame","reusable":true,"x":2100,"layout":"vertical","children":[{"id":"spot","type":"frame","width":10,"height":10}]},
		{"id":"g","type":"frame","x":1800,"layout":"vertical","children":[{"id":"inst3","type":"ref","ref":"plain","descendants":{"spot":{"type":"ref","ref":"comp"}}}]}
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
		paths := func(l *LaidOut) []string { return slices.Sorted(maps.Keys(maps.Collect(l.Paths()))) }
		if !slices.Equal(paths(relaid), paths(fresh)) {
			t.Fatalf("%s: paths %v, a full layout has %v", name, paths(relaid), paths(fresh))
		}
		if relaid.Boxes.Len() != fresh.Boxes.Len() {
			t.Fatalf("%s: %d boxes, a full layout has %d", name, relaid.Boxes.Len(), fresh.Boxes.Len())
		}
		for _, path := range paths(fresh) {
			if got, want := relaid.Boxes.At(relaid.ByPath(path)), fresh.Boxes.At(fresh.ByPath(path)); got != want {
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
	step("edit the component", func(d *Document) { d.Find("label").Set("content", "Hello there") }, false)
	// Only the component's layer and the layers that show it, directly or
	// through another component, are laid out again.
	layers, _ := w.EditedLayers()
	ids := make([]string, 0, len(layers))
	for _, n := range layers {
		ids = append(ids, n.ID)
	}
	slices.Sort(ids)
	if want := []string{"a", "comp", "f", "g", "outer"}; !slices.Equal(ids, want) {
		t.Fatalf("edit the component: edited %v, want %v", ids, want)
	}
	step("move a layer back", func(d *Document) { d.Find("b").Set("x", 10.) }, false)
	// Removing a layer that others follow shifts them, but edits none of them.
	if err := w.EditSimple("delete a middle layer", func(d *Document) { d.Find("a").Remove() }); err != nil {
		t.Fatal(err)
	}
	if layers, all := w.EditedLayers(); all || len(layers) != 0 {
		t.Fatalf("delete a middle layer: edited %d layers, all = %v", len(layers), all)
	}
}

func TestEstimateMeasurerCountsCharactersAndLines(t *testing.T) {
	d := NewDocument()
	n := &Node{ID: "t", Type: "text", doc: d}
	ascii, _ := EstimateMeasurer{}.MeasureText(n, d, nil, "abcd", -1, "auto")
	cjk, _ := EstimateMeasurer{}.MeasureText(n, d, nil, "日本語字", -1, "auto")
	if cjk != ascii {
		t.Errorf("four CJK characters are %v wide, four ASCII ones %v", cjk, ascii)
	}
	_, one := EstimateMeasurer{}.MeasureText(n, d, nil, "abcd", -1, "auto")
	w, two := EstimateMeasurer{}.MeasureText(n, d, nil, "ab\ncd", -1, "auto")
	if two != 2*one || w >= ascii {
		t.Errorf("two lines measure %v by %v; one line of both is %v by %v", w, two, ascii, one)
	}
}
