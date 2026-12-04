package ble

import (
	"slices"
	"strings"
	"testing"
)

const sectionDoc = `{"version":"1","children":[
 {"id":"one","type":"frame","x":0,"y":0,"width":200,"height":300},
 {"id":"two","type":"frame","x":300,"y":0,"width":200,"height":300},
 {"id":"s1","type":"section","name":"Auth","blueline":{"members":["one","gone","one","two"]}},
 {"id":"s2","type":"section","name":"Later","x":900,"y":0,"width":320,"height":240,"blueline":{"members":["two","s1"]}}]}`

func parseSections(t *testing.T) *Document {
	t.Helper()
	d, err := Parse(strings.NewReader(sectionDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSectionsLoadCleanedFittedAndRoundTrip(t *testing.T) {
	d := parseSections(t)
	data, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d, err = Parse(strings.NewReader(string(data)), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Dangling and repeated ids and sections are dropped, and the first section
	// to name a layer keeps it.
	first, second := d.Section("s1"), d.Section("s2")
	if got := first.SectionMembers(); !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("members = %v", got)
	}
	if got := second.SectionMembers(); len(got) != 0 {
		t.Errorf("second section's members = %v", got)
	}
	want := Rect{X: -SectionPadding, Y: -SectionPadding - SectionTitleHeight, W: 500 + 2*SectionPadding, H: 300 + 2*SectionPadding + SectionTitleHeight}
	if got := first.SectionBox(); got != want {
		t.Errorf("box = %v, want %v", got, want)
	}
	if got := (Rect{X: 900, W: 320, H: 240}); second.SectionBox() != got {
		t.Errorf("empty section's box = %v, want it kept at %v", second.SectionBox(), got)
	}
	laid := d.Layout(nil)
	if len(laid.Roots) != 2 {
		t.Errorf("%d layers laid out, want the two screens only", len(laid.Roots))
	}
}

func TestSectionsAreTopLevelOnly(t *testing.T) {
	const nested = `{"version":"1","children":[{"id":"f","type":"frame","children":[{"id":"s","type":"section"}]}]}`
	if _, err := Parse(strings.NewReader(nested), t.TempDir()); err == nil {
		t.Error("a nested section was accepted")
	}
}

func TestSectionsRefitOnEditsAndUndo(t *testing.T) {
	d := parseSections(t)
	w := NewWorkspace(d)
	before := d.Section("s1").SectionBox()

	if err := w.EditSimple("Move", func(d *Document) { d.Find("two").Set("x", 1000.0) }); err != nil {
		t.Fatal(err)
	}
	if got := d.Section("s1").SectionBox(); got.W != before.W+700 {
		t.Errorf("box after move = %v, want %v wider by 700", got, before)
	}
	if !w.Undo() {
		t.Fatal("nothing to undo")
	}
	if got := d.Section("s1").SectionBox(); got != before || d.Find("two").NumOr("x", 0) != 300 {
		t.Errorf("box after undo = %v, want %v", got, before)
	}

	if err := w.Delete(d.Find("two")); err != nil {
		t.Fatal(err)
	}
	if got := d.Section("s1").SectionMembers(); !slices.Equal(got, []string{"one"}) {
		t.Errorf("members after delete = %v", got)
	}
	w.Undo()
	if got := d.Section("s1"); got.SectionBox() != before || !slices.Equal(got.SectionMembers(), []string{"one", "two"}) {
		t.Errorf("after undoing the delete: %v %v", got.SectionMembers(), got.SectionBox())
	}

	// A gesture's edits are fitted once, when it ends, within its undo step.
	depth := w.UndoDepth()
	w.BeginGesture()
	if err := w.EditSimple("Move", func(d *Document) { d.Find("two").Set("x", 2000.0) }); err != nil {
		t.Fatal(err)
	}
	if got := d.Section("s1").SectionBox(); got != before {
		t.Errorf("box during a gesture = %v, want %v", got, before)
	}
	w.EndGesture()
	if got := d.Section("s1").SectionBox(); got.W != before.W+1700 || w.UndoDepth() != depth+1 {
		t.Errorf("box after the gesture = %v, %d steps", got, w.UndoDepth()-depth)
	}
	w.Undo()
	if got := d.Section("s1").SectionBox(); got != before {
		t.Errorf("box after undoing the gesture = %v, want %v", got, before)
	}
	w.Redo()
	if got := d.Section("s1").SectionBox(); got.W != before.W+1700 {
		t.Errorf("box after redo = %v", got)
	}
}
