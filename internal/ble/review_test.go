package ble

import (
	"slices"
	"strings"
	"testing"
)

const reviewDoc = `{"version":"1","children":[
 {"id":"home","type":"frame","name":"Home","x":0,"y":0,"width":200,"height":300,"children":[
  {"id":"title","type":"text","content":"Home"}]},
 {"id":"gone","type":"frame","name":"Gone","x":300,"y":0,"width":200,"height":300,"children":[
  {"id":"body","type":"rectangle","width":200,"height":100}]},
 {"id":"same","type":"frame","name":"Same","x":600,"y":0,"width":200,"height":300},
 {"id":"s1","type":"section","name":"Flow","blueline":{"members":["home","gone"]}}],
 "blueline":{"schemaVersion":1,
  "layerMetadata":{"gone":{"route":{"by":"person","value":"/gone"}}},
  "responsive":{"gone":{"breakpoints":[{"id":"mobile","name":"Mobile","maxWidth":500,"previewWidth":390,"previewHeight":800,"overrides":{"body":{"width":390}}}]}}}}`

// Reverting each changed layer puts the design back, including what a removed
// screen took with it, and leaves the layers not reverted alone.
func TestRevertLayerPutsChangedAddedAndRemovedScreensBack(t *testing.T) {
	d, err := Parse(strings.NewReader(reviewDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(d)
	before := d.Clone()
	original, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Edit("Agent", func(d *Document) error {
		d.FindLocal("title").Set("content", "Start")
		gone := d.FindLocal("gone")
		gone.Remove()
		d.dropLayerMetadata(gone)
		d.AddChild(nil, NewNode("new", "frame", map[string]any{"name": "New", "x": 900., "y": 0., "width": 200., "height": 300.}))
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	changes, err := ChangedLayers(before, d)
	if err != nil {
		t.Fatal(err)
	}
	want := []LayerChange{{"home", "Home", LayerChanged}, {"new", "New", LayerAdded}, {"gone", "Gone", LayerRemoved}}
	if !slices.Equal(changes, want) {
		t.Fatalf("changes = %v, want %v", changes, want)
	}

	if err := w.RevertLayer(before, "gone"); err != nil {
		t.Fatal(err)
	}
	if got := d.FindLocal("title").Str("content"); got != "Start" {
		t.Fatalf("reverting one screen changed another: title = %q", got)
	}
	for _, id := range []string{"home", "new"} {
		if err := w.RevertLayer(before, id); err != nil {
			t.Fatal(err)
		}
	}
	got, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("reverted design differs:\n%s\nwant:\n%s", got, original)
	}

	w.Undo()
	if d.FindLocal("new") == nil {
		t.Fatal("undo did not bring back the reverted addition")
	}
}
