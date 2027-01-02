package ble

import (
	"bytes"
	"strings"
	"testing"
)

const spliceDoc = `{"version":"1","children":[
 {"id":"board","type":"frame","layout":"none","x":0,"y":0,"width":400,"height":300,"children":[
  {"id":"first","type":"rectangle","x":10,"y":10,"width":100,"height":80,"fill":"#3366FF"},
  {"id":"part","type":"group","x":120,"y":40,"width":120,"height":100,"children":[
    {"id":"a","type":"path","x":0,"y":0,"width":60,"height":50,"geometry":"M0 0L60 0L30 50Z","fill":"#FF8800"},
    {"id":"b","type":"ellipse","x":40,"y":30,"width":80,"height":70,"fill":{"type":"color","color":"#22AA66"}}]},
  {"id":"last","type":"text","x":200,"y":180,"width":150,"height":20,"content":"a \"quoted\" line\nand {\"id\":\"a\",\"type\": in text"}]},
 {"id":"other","type":"frame","layout":"none","x":500,"y":0,"width":200,"height":200,"children":[
  {"id":"o","type":"rectangle","x":20,"y":20,"width":50,"height":50}]}]}`

func spliceWorkspace(t *testing.T) *Workspace {
	t.Helper()
	d, err := Parse(strings.NewReader(spliceDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return NewWorkspace(d)
}

// whole is the document serialized in full, which an edit's text must equal.
func whole(t *testing.T, d *Document) []byte {
	t.Helper()
	text, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// An edit that sets properties writes only the lines of the nodes it
// changed, and the text is the one writing the document in full gives.
func TestPropertyEditsSpliceTheLinesTheyChange(t *testing.T) {
	for name, edit := range map[string]func(d *Document){
		"a leaf":                 func(d *Document) { d.Find("a").Set("x", 12.5) },
		"a longer value":         func(d *Document) { d.Find("a").Set("geometry", "M0 0L60 0L60 50L0 50Z") },
		"a nested value":         func(d *Document) { d.Find("b").Set("fill", map[string]any{"type": "color", "color": "#000000"}) },
		"a layer with children":  func(d *Document) { d.Find("part").Set("x", 300.); d.Find("part").Set("y", -4.) },
		"the first of a list":    func(d *Document) { d.Find("first").Set("opacity", 0.5) },
		"the last of a list":     func(d *Document) { d.Find("last").Set("content", "shorter") },
		"a top-level layer":      func(d *Document) { d.Find("board").Set("clip", true) },
		"a property taken away":  func(d *Document) { d.Find("first").Set("fill", nil) },
		"all properties at once": func(d *Document) { d.Find("a").SetProps(map[string]any{"x": 1., "y": 2., "width": 3., "height": 4.}) },
		"several nodes": func(d *Document) {
			d.Find("a").Set("x", 1.)
			d.Find("last").Set("x", 2.)
			d.Find("part").Set("name", "Part")
		},
		"two layers":            func(d *Document) { d.Find("a").Set("x", 1.); d.Find("o").Set("x", 2.) },
		"a component made":      func(d *Document) { d.Find("part").Set("reusable", true) },
		"text like a node line": func(d *Document) { d.Find("first").Set("name", "{\"id\":\"a\",\"type\":") },
	} {
		t.Run(name, func(t *testing.T) {
			w := spliceWorkspace(t)
			before := w.committed()
			// The edit as apply records it.
			w.Doc.changes.rec = newRecording()
			edit(w.Doc)
			c := w.Doc.takeChanges()
			for i, layer := range w.Doc.Children {
				if !c.layers[layer] {
					continue
				}
				got, _, ok := spliced(before.chunks[i], componentUnknown, layer, c.rec)
				if !ok {
					t.Fatalf("layer %s was not spliced", layer.ID)
				}
				var want bytes.Buffer
				if err := writeNodeLine(newJSONWriter(&want), layer, 0); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want.Bytes()) {
					t.Fatalf("layer %s spliced is\n%s\nwritten whole it is\n%s", layer.ID, got, want.Bytes())
				}
			}
			// And through an edit, whose text is checked against the whole.
			w = spliceWorkspace(t)
			if err := w.EditSimple("Edit", edit); err != nil {
				t.Fatal(err)
			}
			if got, want := w.Commit(), whole(t, w.Doc); !bytes.Equal(got, want) {
				t.Fatalf("the edit's text is\n%s\nthe document is\n%s", got, want)
			}
			if !w.Undo() {
				t.Fatal("no undo")
			}
			if got, want := w.Commit(), whole(t, w.Doc); !bytes.Equal(got, want) || !bytes.Equal(got, before.bytes()) {
				t.Fatalf("undone, the text is\n%s\nthe document is\n%s", got, want)
			}
		})
	}
}

// An edit that adds, removes or moves nodes writes its layers whole.
func TestEditsOfTheTreeAreNotSpliced(t *testing.T) {
	for name, edit := range map[string]func(d *Document){
		"a node added":   func(d *Document) { d.AddChild(d.Find("part"), NewNode("new", "rectangle", map[string]any{"x": 0.})) },
		"a node removed": func(d *Document) { d.Find("a").Remove() },
		"a node moved":   func(d *Document) { d.Move(d.Find("a"), d.Find("board"), 0) },
	} {
		t.Run(name, func(t *testing.T) {
			w := spliceWorkspace(t)
			before := w.committed()
			w.Doc.changes.rec = newRecording()
			edit(w.Doc)
			// A property set in the same edit does not make it one of properties.
			w.Doc.Find("first").Set("x", 99.)
			c := w.Doc.takeChanges()
			if _, _, ok := spliced(before.chunks[0], componentUnknown, w.Doc.Children[0], c.rec); ok {
				t.Fatal("the layer was spliced")
			}
			w = spliceWorkspace(t)
			if err := w.EditSimple("Edit", edit); err != nil {
				t.Fatal(err)
			}
			if got, want := w.Commit(), whole(t, w.Doc); !bytes.Equal(got, want) {
				t.Fatalf("the edit's text is\n%s\nthe document is\n%s", got, want)
			}
		})
	}
}

// What a text knows of its layers holding components follows the lines
// spliced into them, so that a layer is not read through again for every edit.
func TestSplicedLayersKnowWhetherTheyHoldAComponent(t *testing.T) {
	w := spliceWorkspace(t)
	edit := func(fn func(d *Document)) {
		t.Helper()
		if err := w.EditSimple("Edit", fn); err != nil {
			t.Fatal(err)
		}
	}
	edit(func(d *Document) { d.Find("a").Set("x", 1.) })
	if w.EditedComponents() {
		t.Fatal("a design without components has one edited")
	}
	if mark := w.text.component(0); mark != componentNone {
		t.Fatalf("after an edit the layer's mark is %v, want that it holds none", mark)
	}
	edit(func(d *Document) { d.Find("a").Set("x", 2.) })
	if mark := w.text.component(0); mark != componentNone || w.EditedComponents() {
		t.Fatalf("a spliced layer without components has mark %v, components edited: %v", mark, w.EditedComponents())
	}
	edit(func(d *Document) { d.Find("part").Set("reusable", true) })
	if !w.EditedComponents() {
		t.Fatal("making a component is not an edit of one")
	}
	edit(func(d *Document) { d.Find("first").Set("x", 3.) })
	if !w.EditedComponents() || !w.text.holdsComponent(0) {
		t.Fatal("an edit in a layer that holds a component is not told as one")
	}
	edit(func(d *Document) { d.Find("part").Set("reusable", nil) })
	if !w.EditedComponents() {
		t.Fatal("unmaking a component is not an edit of one")
	}
	edit(func(d *Document) { d.Find("first").Set("x", 4.) })
	if w.EditedComponents() || w.text.holdsComponent(0) {
		t.Fatal("the layer still counts as holding a component")
	}
}

// Touched tells a move from any other change, node by node, and an edit of
// the tree from an edit of properties.
func TestTouchedTellsHowNodesChanged(t *testing.T) {
	w := spliceWorkspace(t)
	if err := w.EditSimple("Edit", func(d *Document) {
		d.Find("a").Set("x", 5.)
		d.Find("a").Set("y", 6.)
		d.Find("b").Set("x", 7.)
		d.Find("b").Set("fill", "#000000")
		d.Find("last").Set("content", "new")
	}); err != nil {
		t.Fatal(err)
	}
	nodes, all := w.Touched()
	want := map[string]Touch{"a": TouchMoved, "b": TouchMoved | TouchChanged, "last": TouchChanged}
	if all || len(nodes) != len(want) {
		t.Fatalf("touched %d nodes, the tree: %v", len(nodes), all)
	}
	for n, how := range nodes {
		if want[n.ID] != how {
			t.Errorf("%s was touched as %v, want %v", n.ID, how, want[n.ID])
		}
	}
	if err := w.EditSimple("Edit", func(d *Document) { d.Find("a").Remove() }); err != nil {
		t.Fatal(err)
	}
	if _, all := w.Touched(); !all {
		t.Error("a removal is told as an edit of properties")
	}
	w.Undo()
	if _, all := w.Touched(); !all {
		t.Error("undoing a removal is told as an edit of properties")
	}
	if err := w.EditSimple("Edit", func(d *Document) { d.Find("o").Set("x", 1.) }); err != nil {
		t.Fatal(err)
	}
	if nodes, all := w.Touched(); all || len(nodes) != 1 {
		t.Errorf("after an edit of one property, touched %d nodes, the tree: %v", len(nodes), all)
	}
}

// The text a workspace commits for later is the text of the edit it
// followed, put together when asked for.
func TestCommitLaterGivesTheCommittedText(t *testing.T) {
	w := spliceWorkspace(t)
	if err := w.EditSimple("Edit", func(d *Document) { d.Find("a").Set("x", 5.) }); err != nil {
		t.Fatal(err)
	}
	later := w.CommitLater()
	want := whole(t, w.Doc)
	if err := w.EditSimple("Edit", func(d *Document) { d.Find("a").Set("x", 6.) }); err != nil {
		t.Fatal(err)
	}
	if got := later(); !bytes.Equal(got, want) {
		t.Fatalf("the text committed is\n%s\nwant\n%s", got, want)
	}
}
