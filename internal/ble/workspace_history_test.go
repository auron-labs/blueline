package ble

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (w *Workspace) SetProp(n *Node, key string, v any, label string) error {
	return w.Edit(label, func(_ *Document) error {
		n.Set(key, v)
		return nil
	})
}

func historyDoc(t *testing.T) (*Workspace, func() []byte) {
	t.Helper()
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"a","type":"rectangle","x":0,"y":0,"width":10,"height":10},
		{"id":"b","type":"rectangle","x":20,"y":0,"width":10,"height":10}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return NewWorkspace(d), func() []byte {
		b, err := d.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
}

func TestUndoRedoRestoreEveryStateByteForByte(t *testing.T) {
	ws, bytesNow := historyDoc(t)
	states := make([][]byte, 0, 4)
	states = append(states, bytesNow())
	for _, x := range []float64{5, 15, 25} {
		if err := ws.SetProp(ws.Doc.Find("a"), "x", x, "Move"); err != nil {
			t.Fatal(err)
		}
		states = append(states, bytesNow())
	}
	for i := len(states) - 2; i >= 0; i-- {
		if !ws.Undo() || !bytes.Equal(bytesNow(), states[i]) {
			t.Fatalf("undo to state %d did not restore its bytes", i)
		}
	}
	for i := 1; i < len(states); i++ {
		if !ws.Redo() || !bytes.Equal(bytesNow(), states[i]) {
			t.Fatalf("redo to state %d did not restore its bytes", i)
		}
	}
}

func TestPreparedTextTakesInChangesMadeBeforeTheFirstEdit(t *testing.T) {
	ws, bytesNow := historyDoc(t)
	if err := ws.Doc.PrepareText(); err != nil {
		t.Fatal(err)
	}
	ws.Doc.Find("a").Set("x", 7.0)
	want := bytesNow()
	if got := ws.Commit(); !bytes.Equal(got, want) {
		t.Fatalf("committed text\n%s\nwant\n%s", got, want)
	}
}

func TestEditAfterUndoStartsFromTheRestoredState(t *testing.T) {
	ws, bytesNow := historyDoc(t)
	start := bytesNow()
	if err := ws.SetProp(ws.Doc.Find("a"), "x", 5.0, "Move"); err != nil {
		t.Fatal(err)
	}
	ws.Undo()
	if err := ws.SetProp(ws.Doc.Find("b"), "x", 99.0, "Move b"); err != nil {
		t.Fatal(err)
	}
	if !ws.Undo() || !bytes.Equal(bytesNow(), start) {
		t.Fatal("undoing the edit made after an undo did not return to the start")
	}
}

func TestRejectedEditRollsBackAndLaterEditsStillUndo(t *testing.T) {
	ws, bytesNow := historyDoc(t)
	if err := ws.SetProp(ws.Doc.Find("a"), "x", 5.0, "Move"); err != nil {
		t.Fatal(err)
	}
	committed := bytesNow()
	err := ws.Edit("duplicate id", func(d *Document) error {
		d.Find("b").ID = "a"
		return nil
	})
	if err == nil {
		t.Fatal("expected a validation error")
	}
	failure := errors.New("refused")
	if err := ws.Edit("fails", func(d *Document) error { d.Find("a").Set("x", 7.0); return failure }); !errors.Is(err, failure) {
		t.Fatalf("error = %v", err)
	}
	if !bytes.Equal(bytesNow(), committed) {
		t.Fatal("a rejected edit left changes behind")
	}
	if got := ws.UndoDepth(); got != 1 {
		t.Fatalf("rejected edits added undo steps: depth %d", got)
	}
	if err := ws.SetProp(ws.Doc.Find("b"), "x", 40.0, "Move b"); err != nil {
		t.Fatal(err)
	}
	if !ws.Undo() || !bytes.Equal(bytesNow(), committed) {
		t.Fatal("undo after a rejected edit did not return to the last committed state")
	}
}

func TestNoOpEditLeavesNoStepAfterEarlierEdits(t *testing.T) {
	ws, _ := historyDoc(t)
	if err := ws.SetProp(ws.Doc.Find("a"), "x", 5.0, "Move"); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetProp(ws.Doc.Find("a"), "x", 5.0, "Same"); err != nil {
		t.Fatal(err)
	}
	if got := ws.UndoDepth(); got != 1 {
		t.Fatalf("no-op edit recorded a step: depth %d", got)
	}
}

// Restoring the version a design already matches replaces every node with an
// identical one; that is not a change.
func TestReplacingWithIdenticalContentLeavesNoStep(t *testing.T) {
	ws, _ := historyDoc(t)
	changed := 0
	ws.OnChange = func() { changed++ }
	if err := ws.EditSimple("Restore version", func(d *Document) { d.ReplaceWith(d.Clone()) }); err != nil {
		t.Fatal(err)
	}
	if ws.UndoDepth() != 0 || ws.Dirty || changed != 0 {
		t.Fatalf("identical replacement made a step: depth %d, dirty %v, changes announced %d", ws.UndoDepth(), ws.Dirty, changed)
	}
}

func TestEditAfterTheDocumentIsReplacedUsesTheNewDocument(t *testing.T) {
	ws, _ := historyDoc(t)
	if err := ws.SetProp(ws.Doc.Find("a"), "x", 5.0, "Move"); err != nil {
		t.Fatal(err)
	}
	replacement, err := Parse(strings.NewReader(`{"version":"1","children":[{"id":"c","type":"rectangle","x":0,"y":0,"width":1,"height":1}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws.Doc = replacement
	if err := ws.SetProp(replacement.Find("c"), "x", 3.0, "Move c"); err != nil {
		t.Fatal(err)
	}
	if !ws.Undo() || replacement.Find("c") == nil || ws.Doc.Find("c").NumOr("x", -1) != 0 {
		t.Fatal("undo did not restore the replacement document's prior state")
	}
	if ws.Doc.Find("a") != nil {
		t.Fatal("undo resurrected the replaced document")
	}
}

func TestGestureIsOneStepWithItsFirstBeforeState(t *testing.T) {
	ws, bytesNow := historyDoc(t)
	start := bytesNow()
	ws.BeginGesture()
	for _, x := range []float64{1, 2, 3} {
		if err := ws.SetProp(ws.Doc.Find("a"), "x", x, "Drag"); err != nil {
			t.Fatal(err)
		}
	}
	ws.EndGesture()
	if ws.UndoDepth() != 1 {
		t.Fatalf("gesture recorded %d steps", ws.UndoDepth())
	}
	if !ws.Undo() || !bytes.Equal(bytesNow(), start) {
		t.Fatal("undo did not revert the whole gesture")
	}
}

func TestEditSerializesTouchedLayersOnly(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"comp","type":"frame","reusable":true,"children":[{"id":"label","type":"text","content":"Hi"}]},
		{"id":"a","type":"frame","children":[{"id":"inner","type":"frame","children":[{"id":"leaf","type":"rectangle","width":4}]}]},
		{"id":"b","type":"rectangle","width":10}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorkspace(d)
	steps := []struct {
		name    string
		fn      func()
		layers  []string
		wantAll bool
	}{
		{"nested", func() { d.Find("leaf").Set("width", 8) }, []string{"a"}, false},
		{"top level", func() { d.Find("b").Set("name", "Box") }, []string{"b"}, false},
		{"again", func() { d.Find("leaf").Set("name", "Leaf") }, []string{"a"}, false},
		{"component", func() { d.Find("label").Set("content", "Hello") }, []string{"comp"}, false},
		{"detached node", func() { NewNode("other", "rectangle", nil).Set("width", 1); d.Find("b").Set("width", 12) }, []string{"b"}, false},
	}
	for _, s := range steps {
		if err := w.Edit(s.name, func(*Document) error { s.fn(); return nil }); err != nil {
			t.Fatal(err)
		}
		want, err := d.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(w.text.bytes(), want) {
			t.Fatalf("%s: serialized\n%s\nwant\n%s", s.name, w.text.bytes(), want)
		}
		layers, all := w.EditedLayers()
		ids := make([]string, 0, len(layers))
		for _, n := range layers {
			ids = append(ids, n.ID)
		}
		if all != s.wantAll || !slices.Equal(ids, s.layers) {
			t.Errorf("%s: edited %v, all %v; want %v, all %v", s.name, ids, all, s.layers, s.wantAll)
		}
	}
	if !w.Undo() {
		t.Fatal("nothing to undo")
	}
	if got := d.Find("b").NumOr("width", 0); got != 10 {
		t.Errorf("undo left width %v, want 10", got)
	}
}

func TestEditRejectsNonFiniteGeometry(t *testing.T) {
	w, bytesNow := historyDoc(t)
	before := bytesNow()
	a := w.Doc.Find("a")
	if err := w.Edit("Resize", func(*Document) error { a.Set("width", math.Inf(1)); return nil }); err == nil {
		t.Fatal("an infinite width was accepted")
	}
	if !bytes.Equal(bytesNow(), before) {
		t.Error("the rejected edit changed the document")
	}
}

func TestEditRecordsChangesToInsertedSubtree(t *testing.T) {
	w, bytesNow := historyDoc(t)
	card := NewNode("card", "frame", nil)
	card.AppendChild(NewNode("label", "text", map[string]any{"content": "Hi"}))
	if err := w.EditSimple("Add", func(d *Document) { d.AddChild(nil, card) }); err != nil {
		t.Fatal(err)
	}
	// The descendant was attached with its subtree, so a later change to it is
	// recorded.
	if err := w.EditSimple("Rename", func(d *Document) { d.Find("label").Set("content", "Bye") }); err != nil {
		t.Fatal(err)
	}
	want := bytesNow()
	if !bytes.Equal(w.text.bytes(), want) || !bytes.Contains(want, []byte("Bye")) {
		t.Fatalf("incremental text\n%s\nwant\n%s", w.text.bytes(), want)
	}
	if layers, all := w.EditedLayers(); all || len(layers) != 1 || layers[0].ID != "card" {
		t.Errorf("edited %v, all %v; want only card", layers, all)
	}
}

func TestEditFoldsChangesMadeOutsideAnEdit(t *testing.T) {
	w, _ := historyDoc(t)
	if err := w.EditSimple("Warm", func(d *Document) { d.Find("a").Set("x", 1.0) }); err != nil {
		t.Fatal(err)
	}
	depth := w.UndoDepth()
	w.Doc.Find("a").Set("name", "Outside")
	w.Doc.Version = "1"
	w.Doc.Blueline = &BluelineMetadata{SchemaVersion: 1, Fonts: []string{"f.ttf"}}
	if err := w.EditSimple("Edit", func(d *Document) { d.Find("a").Set("y", 2.0) }); err != nil {
		t.Fatal(err)
	}
	if w.UndoDepth() != depth+1 {
		t.Fatalf("undo depth %d, want %d", w.UndoDepth(), depth+1)
	}
	if !w.Undo() {
		t.Fatal("nothing to undo")
	}
	// The outside change is part of the state before the edit, not of the step.
	if got := w.Doc.Find("a").Str("name"); got != "Outside" {
		t.Errorf("undo reverted an outside change: name %q", got)
	}
	if w.Doc.Find("a").NumOr("y", 0) != 0 {
		t.Error("undo kept the edit")
	}
	if w.Doc.Blueline == nil || len(w.Doc.Blueline.Fonts) != 1 {
		t.Error("undo reverted an outside document-level change")
	}
}

const stepsDoc = `{"version":"1","themes":{"mode":["light","dark"]},"variables":{"gap":{"type":"number","value":8}},"children":[
	{"id":"comp","type":"frame","reusable":true,"width":100,"height":40,"children":[{"id":"label","type":"text","content":"Hi"}]},
	{"id":"s1","type":"frame","x":0,"y":0,"width":300,"height":300,"children":[
		{"id":"card","type":"frame","width":100,"height":100,"children":[
			{"id":"t1","type":"text","content":"A"},
			{"id":"r1","type":"rectangle","width":4,"height":4,"meta":{"a":{"b":1}}}]},
		{"id":"inst","type":"ref","ref":"comp","x":5,"y":5}]},
	{"id":"s2","type":"frame","x":400,"y":0,"width":300,"height":300,"children":[
		{"id":"r2","type":"rectangle","width":10,"height":10},
		{"id":"group","type":"group","children":[{"id":"r3","type":"rectangle","width":3,"height":3}]}]}],
	"blueline":{"schemaVersion":1}}`

func stepsWorkspace(t *testing.T) (*Workspace, func() []byte) {
	t.Helper()
	d, err := Parse(strings.NewReader(stepsDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return NewWorkspace(d), func() []byte {
		b, err := d.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
}

// checkRoundTrip makes each edit as one undo step, then undoes and redoes
// them all, comparing the design with Bytes at every state. UndoBefore must
// show the state before each step too.
func checkRoundTrip(t *testing.T, ws *Workspace, bytesNow func() []byte, edits ...func()) {
	t.Helper()
	states := append(make([][]byte, 0, 1+len(edits)), bytesNow())
	for i, edit := range edits {
		edit()
		if ws.UndoDepth() != i+1 {
			t.Fatalf("edit %d left %d undo steps", i, ws.UndoDepth())
		}
		states = append(states, bytesNow())
	}
	for back := range edits {
		_, doc, err := ws.UndoBefore(back)
		if err != nil {
			t.Fatalf("UndoBefore(%d): %v", back, err)
		}
		got, err := doc.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if want := states[len(edits)-1-back]; !bytes.Equal(got, want) {
			t.Fatalf("UndoBefore(%d) differs from the state before the step:\n%s\nwant\n%s", back, got, want)
		}
	}
	if !bytes.Equal(bytesNow(), states[len(edits)]) {
		t.Fatal("UndoBefore changed the design")
	}
	for i := range slices.Backward(edits) {
		if !ws.Undo() || !bytes.Equal(bytesNow(), states[i]) {
			t.Fatalf("undo to state %d:\n%s\nwant\n%s", i, bytesNow(), states[i])
		}
	}
	for i := 1; i <= len(edits); i++ {
		if !ws.Redo() || !bytes.Equal(bytesNow(), states[i]) {
			t.Fatalf("redo to state %d:\n%s\nwant\n%s", i, bytesNow(), states[i])
		}
	}
	for i := range slices.Backward(edits) {
		if !ws.Undo() || !bytes.Equal(bytesNow(), states[i]) {
			t.Fatalf("second undo to state %d did not restore its bytes", i)
		}
	}
}

func TestStepsRoundTripNodeEdits(t *testing.T) {
	ws, bytesNow := stepsWorkspace(t)
	d := ws.Doc
	edit := func(label string, fn func(d *Document)) func() {
		return func() {
			t.Helper()
			if err := ws.EditSimple(label, fn); err != nil {
				t.Fatalf("%s: %v", label, err)
			}
		}
	}
	checkRoundTrip(t, ws, bytesNow,
		edit("property", func(d *Document) { d.Find("r2").Set("width", 11.0) }),
		edit("nested value, cloned", func(d *Document) {
			meta := CloneValue(d.Find("r1").Value("meta")).(map[string]any)
			meta["a"].(map[string]any)["b"] = 2.0
			d.Find("r1").Set("meta", meta)
		}),
		// The live value is changed before Set, so only the committed text
		// still has the earlier one.
		edit("nested value, in place", func(d *Document) {
			d.Find("r1").Value("meta").(map[string]any)["a"].(map[string]any)["b"] = 3.0
			d.Find("r1").Set("meta", d.Find("r1").Value("meta"))
		}),
		edit("delete property", func(d *Document) { d.Find("r1").Set("meta", nil) }),
		edit("add top level", func(d *Document) {
			d.AddChild(nil, NewNode("s3", "frame", map[string]any{"width": 10.0, "height": 10.0}))
		}),
		edit("add nested", func(d *Document) {
			d.AddChild(d.Find("card"), NewNode("r4", "rectangle", map[string]any{"width": 1.0}))
			d.Insert(d.Find("s3"), 0, NewNode("r5", "rectangle", nil))
		}),
		edit("remove nested", func(d *Document) { d.Find("t1").Remove() }),
		edit("remove top level", func(d *Document) { d.Find("s3").Remove() }),
		edit("reorder", func(d *Document) { d.Move(d.Find("r4"), d.Find("card"), 0) }),
		edit("reorder layers", func(d *Document) { d.Move(d.Find("s2"), nil, 0) }),
		edit("reparent", func(d *Document) { d.Move(d.Find("r3"), d.Find("card"), 1) }),
		edit("between layers", func(d *Document) { d.Move(d.Find("r2"), d.Find("s1"), 0) }),
		edit("move edited node between layers", func(d *Document) {
			d.Find("r1").Set("width", 40.0)
			d.Move(d.Find("r1"), d.Find("s2"), 0)
			d.Find("r1").Set("height", 41.0)
		}),
		edit("remove an edited subtree", func(d *Document) {
			d.Find("card").Set("name", "Card")
			d.Find("r4").Set("width", 9.0)
			d.Find("card").Remove()
		}),
		edit("add, edit and remove one node", func(d *Document) {
			d.AddChild(d.Find("s1"), NewNode("tmp", "rectangle", nil))
			d.Find("tmp").Set("width", 1.0)
			d.Find("tmp").Remove()
			d.Find("s1").Set("name", "One")
		}),
	)
	if d.Find("r4") != nil {
		t.Fatal("undo left a node the steps removed")
	}
}

func TestStepsRoundTripComponents(t *testing.T) {
	ws, bytesNow := stepsWorkspace(t)
	checkRoundTrip(t, ws, bytesNow,
		func() {
			if err := ws.EditSimple("component", func(d *Document) { d.Find("label").Set("content", "Hello") }); err != nil {
				t.Fatal(err)
			}
			layers, all := ws.EditedLayers()
			if all || !slices.ContainsFunc(layers, func(n *Node) bool { return n.ID == "s1" }) {
				t.Error("a component edit did not report the layer with its instance")
			}
		},
		// The layer holds a component whose instance is in another layer.
		func() {
			if err := ws.Delete(ws.Doc.Find("comp"), ws.Doc.Find("inst")); err != nil {
				t.Fatal(err)
			}
		},
	)
}

func TestStepsRoundTripDocumentLevelState(t *testing.T) {
	ws, bytesNow := stepsWorkspace(t)
	lib := NewDesignSystem("Lib")
	libPath := filepath.Join(t.TempDir(), "lib.lib.ble")
	writeDoc(t, libPath, lib)
	edit := func(label string, fn func(d *Document)) func() {
		return func() {
			t.Helper()
			if err := ws.EditSimple(label, fn); err != nil {
				t.Fatalf("%s: %v", label, err)
			}
		}
	}
	checkRoundTrip(t, ws, bytesNow,
		edit("variable", func(d *Document) { d.Variables["gap"].Value = 16.0 }),
		edit("new variable", func(d *Document) { d.Variables["tone"] = &Variable{Type: "color", Value: "#fff"} }),
		edit("theme", func(d *Document) { d.Themes["density"] = []string{"cozy", "tight"} }),
		edit("metadata", func(d *Document) { d.SetMetadata("owner", "me") }),
		edit("import", func(d *Document) {
			d.Imports = map[string]string{"lib": libPath}
			_ = d.loadLibraries(map[string]bool{})
		}),
		edit("import and layer", func(d *Document) {
			d.Imports = nil
			_ = d.loadLibraries(map[string]bool{})
			d.Find("r2").Set("width", 12.0)
		}),
		func() {
			if _, err := ws.AddComment(CommentByPerson, "Check this", "r2", nil); err != nil {
				t.Fatal(err)
			}
		},
		func() {
			if err := ws.EditSimple("restore", func(d *Document) {
				d.Blueline = nil
				d.Version = "1"
			}); err != nil {
				t.Fatal(err)
			}
		},
	)
	if len(ws.Doc.Imports) != 0 || ws.Doc.Library("lib") != nil {
		t.Fatal("undo left an import")
	}
	ws.Redo()
	ws.Redo()
	ws.Redo()
	ws.Redo()
	ws.Redo()
	if ws.Doc.Imports["lib"] == "" || ws.Doc.Library("lib") == nil {
		t.Fatal("redo did not load the import's library")
	}
}

func TestStepsRoundTripRestoringAVersion(t *testing.T) {
	ws, bytesNow := stepsWorkspace(t)
	other, err := Parse(strings.NewReader(`{"version":"1","variables":{"gap":{"type":"number","value":2}},"children":[
		{"id":"s1","type":"frame","width":50,"height":50,"children":[{"id":"x1","type":"rectangle","width":1}]},
		{"id":"s9","type":"frame","width":5,"height":5}]}`), ws.Doc.Dir())
	if err != nil {
		t.Fatal(err)
	}
	checkRoundTrip(t, ws, bytesNow,
		func() {
			if err := ws.EditSimple("Edit", func(d *Document) { d.Find("r2").Set("width", 2.0) }); err != nil {
				t.Fatal(err)
			}
		},
		func() {
			if err := ws.EditSimple("Restore version", func(d *Document) { d.ReplaceWith(other.Clone()) }); err != nil {
				t.Fatal(err)
			}
			// The replacing nodes are edited after they were put in.
			if err := ws.EditSimple("Edit", func(d *Document) { d.Find("x1").Set("width", 3.0) }); err != nil {
				t.Fatal(err)
			}
			ws.Undo()
		},
	)
}

func TestStepRecordsOnlyWhatTheEditTouched(t *testing.T) {
	ws, bytesNow := stepsWorkspace(t)
	before := bytesNow()
	if err := ws.EditSimple("Resize", func(d *Document) { d.Find("r3").Set("width", 30.0) }); err != nil {
		t.Fatal(err)
	}
	s := ws.undo[0]
	if len(s.nodes) != 1 || len(s.lists) != 0 || len(s.removed) != 0 || s.head != nil {
		t.Fatalf("step = %+v", s)
	}
	if got, want := string(s.nodes["r3"]), `{"id":"r3","type":"rectangle","height":3,"width":3}`; got != want {
		t.Fatalf("line = %s, want %s", got, want)
	}
	if !ws.Undo() {
		t.Fatal("nothing to undo")
	}
	if layers, all := ws.EditedLayers(); all || len(layers) != 1 || layers[0].ID != "s2" {
		t.Fatalf("undo edited %v, all %v; want only s2", layers, all)
	}
	if !bytes.Equal(bytesNow(), before) {
		t.Fatal("undo did not restore the design")
	}
	// A parent's line leaves out its children.
	if err := ws.EditSimple("Rename", func(d *Document) { d.Find("card").Set("name", "Card") }); err != nil {
		t.Fatal(err)
	}
	if got, want := string(ws.undo[0].nodes["card"]), `{"id":"card","type":"frame","height":100,"width":100}`; got != want {
		t.Fatalf("line = %s, want %s", got, want)
	}
}

func TestGestureThatAddsAndEditsANodeLeavesNoEntryForIt(t *testing.T) {
	ws, bytesNow := stepsWorkspace(t)
	start := bytesNow()
	ws.BeginGesture()
	for _, f := range []func(*Document){
		func(d *Document) {
			d.AddChild(d.Find("s1"), NewNode("fresh", "rectangle", map[string]any{"width": 1.0}))
		},
		func(d *Document) { d.Find("fresh").Set("width", 2.0) },
		func(d *Document) { d.Find("r2").Set("width", 20.0) },
		func(d *Document) { d.Find("fresh").Set("width", 3.0) },
	} {
		if err := ws.EditSimple("Draw", f); err != nil {
			t.Fatal(err)
		}
	}
	ws.EndGesture()
	if ws.UndoDepth() != 1 {
		t.Fatalf("gesture made %d steps", ws.UndoDepth())
	}
	s := ws.undo[0]
	if _, ok := s.nodes["fresh"]; ok || len(s.nodes) != 1 {
		t.Errorf("nodes = %v, want only r2", slices.Collect(maps.Keys(s.nodes)))
	}
	if slices.Contains(s.lists["s1"], "fresh") || len(s.lists["s1"]) != 2 {
		t.Errorf("s1 list = %v", s.lists["s1"])
	}
	if !ws.Undo() || !bytes.Equal(bytesNow(), start) || ws.Doc.Find("fresh") != nil {
		t.Fatal("undo did not remove the added node")
	}
	if !ws.Redo() || ws.Doc.Find("fresh").NumOr("width", 0) != 3 {
		t.Fatal("redo did not restore the node as the gesture left it")
	}
}

func TestCoalescedTypingAcrossTwoLayersIsOneStep(t *testing.T) {
	ws, bytesNow := stepsWorkspace(t)
	start := bytesNow()
	for _, e := range []struct{ id, text string }{{"t1", "B"}, {"label", "Hey"}, {"t1", "BC"}} {
		ws.Coalesce("typing")
		if err := ws.EditSimple("Type", func(d *Document) { d.Find(e.id).Set("content", e.text) }); err != nil {
			t.Fatal(err)
		}
	}
	// Adds a node, then types into it.
	ws.Coalesce("typing")
	if err := ws.EditSimple("Type", func(d *Document) { d.AddChild(d.Find("s2"), NewNode("note", "text", map[string]any{"content": "x"})) }); err != nil {
		t.Fatal(err)
	}
	ws.Coalesce("typing")
	if err := ws.EditSimple("Type", func(d *Document) { d.Find("note").Set("content", "xy") }); err != nil {
		t.Fatal(err)
	}
	if ws.UndoDepth() != 1 {
		t.Fatalf("typing made %d steps", ws.UndoDepth())
	}
	typed := bytesNow()
	if _, ok := ws.undo[0].nodes["note"]; ok {
		t.Error("the step records a node it created as existing before")
	}
	if !ws.Undo() || !bytes.Equal(bytesNow(), start) {
		t.Fatal("undo did not revert the typing")
	}
	if !ws.Redo() || !bytes.Equal(bytesNow(), typed) {
		t.Fatal("redo did not restore the typing")
	}
}

func TestNewEditAfterUndoDropsRedo(t *testing.T) {
	ws, bytesNow := stepsWorkspace(t)
	if err := ws.SetProp(ws.Doc.Find("r2"), "width", 11.0, "Resize"); err != nil {
		t.Fatal(err)
	}
	if !ws.Undo() || ws.RedoDepth() != 1 {
		t.Fatal("undo left no redo")
	}
	if err := ws.SetProp(ws.Doc.Find("r3"), "width", 5.0, "Resize r3"); err != nil {
		t.Fatal(err)
	}
	if ws.RedoDepth() != 0 || ws.Redo() {
		t.Fatal("an edit after undo kept redo")
	}
	if !ws.Undo() || ws.Doc.Find("r3").NumOr("width", 0) != 3 || ws.Doc.Find("r2").NumOr("width", 0) != 10 {
		t.Fatalf("undo after the new edit restored the wrong state:\n%s", bytesNow())
	}
}

func TestUndoTheCurrentLibrariesRejectLeavesTheDesignUnchanged(t *testing.T) {
	root := t.TempDir()
	libPath := filepath.Join(root, "lib.lib.ble")
	lib := NewDesignSystem("Lib")
	lib.Children = nil
	comp := NewNode("badge", "frame", map[string]any{"reusable": true, "width": 10.0, "height": 10.0})
	lib.AddChild(nil, comp)
	writeDoc(t, libPath, lib)
	d, err := Parse(strings.NewReader(`{"version":"1","imports":{"lib":"`+libPath+`"},"children":[
		{"id":"s1","type":"frame","width":100,"height":100,"children":[{"id":"use","type":"ref","ref":"lib:badge"}]}]}`), root)
	if err != nil {
		t.Fatal(err)
	}
	ws := NewWorkspace(d)
	if err := ws.EditSimple("Remove instance", func(d *Document) { d.Find("use").Remove() }); err != nil {
		t.Fatal(err)
	}
	ws.Doc.dropLibrary("lib")
	committed, err := ws.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var reported error
	ws.OnHistoryError = func(err error) { reported = err }
	if ws.Undo() {
		t.Fatal("undo succeeded without the library")
	}
	if reported == nil || !strings.Contains(reported.Error(), `Cannot undo "Remove instance" with the current libraries`) {
		t.Fatalf("error = %v", reported)
	}
	if now, _ := ws.Doc.Bytes(); !bytes.Equal(now, committed) {
		t.Fatal("the rejected undo changed the design")
	}
	if ws.UndoDepth() != 1 || ws.RedoDepth() != 0 {
		t.Fatalf("depths %d, %d", ws.UndoDepth(), ws.RedoDepth())
	}
	if err := ws.EditSimple("Resize", func(d *Document) { d.Find("s1").Set("width", 60.0) }); err != nil {
		t.Fatal(err)
	}
}

func TestClearHistoryForgetsEveryStep(t *testing.T) {
	ws, _ := stepsWorkspace(t)
	if err := ws.SetProp(ws.Doc.Find("r2"), "width", 11.0, "Resize"); err != nil {
		t.Fatal(err)
	}
	ws.Undo()
	ws.ClearHistory()
	if ws.UndoDepth() != 0 || ws.RedoDepth() != 0 || ws.Undo() || ws.Redo() {
		t.Fatal("history survived")
	}
}

func TestHistoryKeepsAtMost500Steps(t *testing.T) {
	ws, _ := historyDoc(t)
	for i := range 510 {
		if err := ws.SetProp(ws.Doc.Find("a"), "x", float64(i+1), "Move"); err != nil {
			t.Fatal(err)
		}
	}
	if ws.UndoDepth() != 500 {
		t.Fatalf("depth %d", ws.UndoDepth())
	}
}

// TestRandomEditsRoundTrip makes random tracked edits, some of them gestures,
// then undoes and redoes them all.
func TestRandomEditsRoundTrip(t *testing.T) {
	for seed := range 25 {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			rng := rand.New(rand.NewPCG(uint64(seed), 7)) //nolint:gosec // a seeded generator makes a failure repeatable
			ws, bytesNow := stepsWorkspace(t)
			// The component's instance stays out of the random edits.
			ws.Doc.Find("inst").Remove()
			ws.ClearHistory()
			states := [][]byte{bytesNow()}
			next := 0
			for len(states) < 60 {
				depth := ws.UndoDepth()
				gesture := rng.IntN(5) == 0
				if gesture {
					ws.BeginGesture()
				}
				for range 1 + rng.IntN(3)*b2i(gesture) {
					_ = ws.EditSimple("Edit", func(d *Document) { randomEdit(rng, d, &next) })
				}
				if gesture {
					ws.EndGesture()
				}
				if ws.UndoDepth() > depth {
					states = append(states, bytesNow())
				}
			}
			for i := len(states) - 2; i >= 0; i-- {
				if _, doc, err := ws.UndoBefore(0); err != nil {
					t.Fatalf("UndoBefore at %d: %v", i, err)
				} else if got, _ := doc.Bytes(); !bytes.Equal(got, states[i]) {
					t.Fatalf("UndoBefore before step %d differs", i+1)
				}
				if !ws.Undo() || !bytes.Equal(bytesNow(), states[i]) {
					t.Fatalf("undo to state %d differs:\n%s\nwant\n%s", i, bytesNow(), states[i])
				}
			}
			for i := 1; i < len(states); i++ {
				if !ws.Redo() || !bytes.Equal(bytesNow(), states[i]) {
					t.Fatalf("redo to state %d differs", i)
				}
			}
			for i := len(states) - 2; i >= 0; i-- {
				if !ws.Undo() || !bytes.Equal(bytesNow(), states[i]) {
					t.Fatalf("second undo to state %d differs", i)
				}
			}
		})
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// randomEdit makes one random change through the tracked operations.
func randomEdit(rng *rand.Rand, d *Document, next *int) {
	var nodes, frames []*Node
	d.EachNode(func(n *Node) bool {
		if n.Reusable() || n.componentOwner() != nil {
			return true
		}
		nodes = append(nodes, n)
		if n.Type == "frame" || n.Type == "group" {
			frames = append(frames, n)
		}
		return true
	})
	pick := func(list []*Node) *Node { return list[rng.IntN(len(list))] }
	*next++
	id := fmt.Sprintf("n-%d", *next)
	switch rng.IntN(9) {
	case 0, 1:
		n := pick(nodes)
		n.Set("width", float64(rng.IntN(100)))
	case 2:
		n := pick(nodes)
		meta := CloneValue(n.Value("meta"))
		m, _ := meta.(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		m["k"] = float64(rng.IntN(5))
		n.Set("meta", m)
	case 3:
		parent := pick(frames)
		sub := NewNode(id, "frame", map[string]any{"width": 5.0})
		sub.AppendChild(NewNode(id+"-child", "rectangle", nil))
		d.Insert(parent, rng.IntN(len(parent.Children())+1), sub)
	case 4:
		d.Insert(nil, rng.IntN(len(d.Children)+1), NewNode(id, "frame", map[string]any{"height": 5.0}))
	case 5:
		if n := pick(nodes); n.Parent() != nil || len(d.Children) > 3 {
			n.Remove()
		}
	case 6, 7:
		n, parent := pick(nodes), pick(frames)
		if err := d.MoveNode(n, parent, rng.IntN(len(parent.Children())+1)); err != nil {
			return
		}
	default:
		switch rng.IntN(3) {
		case 0:
			d.Variables["gap"].Value = float64(rng.IntN(30))
		case 1:
			d.SetMetadata("k", id)
		case 2:
			d.Themes["mode"] = append(d.Themes["mode"], id)
		}
	}
}

// Finding a node's line must cope with many nodes touched in one layer, ids
// that need escaping, and values holding what looks like another node.
func TestStepFindsLinesForManyNodesAndAwkwardIDs(t *testing.T) {
	ids := make([]string, 0, 16)
	ids = append(ids, `q"uote`, `back\slash`, "unicode-é", "plain")
	for i := range 12 {
		ids = append(ids, fmt.Sprintf("n%d", i))
	}
	kids := make([]string, 0, len(ids))
	for i, id := range ids {
		idJSON, _ := json.Marshal(id)
		kids = append(kids, fmt.Sprintf(`{"id":%s,"type":"rectangle","width":%d,"note":{"id":"plain","type":"rectangle"}}`, idJSON, i+1))
	}
	d, err := Parse(strings.NewReader(`{"version":"1","children":[{"id":"layer","type":"frame","children":[`+strings.Join(kids, ",")+`]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := NewWorkspace(d)
	start, _ := d.Bytes()
	if err := ws.EditSimple("Resize", func(d *Document) {
		for _, id := range ids {
			d.Find(id).Set("width", 99.0)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if got := len(ws.undo[0].nodes); got != len(ids) {
		t.Fatalf("step holds %d lines, want %d", got, len(ids))
	}
	if !ws.Undo() {
		t.Fatal("nothing to undo")
	}
	if now, _ := d.Bytes(); !bytes.Equal(now, start) {
		t.Fatalf("undo did not restore the design:\n%s\nwant\n%s", now, start)
	}
}

// Before: screen[frame-1[frame-2]]. One edit swaps the nesting. Undoing it
// puts each node under the other's current descendant before the other list
// is applied.
func TestUndoOfSwappedNestingFinishes(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"screen","type":"frame","width":100,"height":100,"children":[
			{"id":"frame-1","type":"frame","width":50,"height":50,"children":[
				{"id":"frame-2","type":"frame","width":20,"height":20}]}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := NewWorkspace(d)
	start, _ := d.Bytes()
	if err := ws.Edit("Swap", func(d *Document) error {
		if err := d.MoveNode(d.Find("frame-2"), d.Find("screen"), 0); err != nil {
			return err
		}
		return d.MoveNode(d.Find("frame-1"), d.Find("frame-2"), 0)
	}); err != nil {
		t.Fatal(err)
	}
	swapped, _ := d.Bytes()
	done := make(chan bool, 1)
	go func() {
		_, before, err := ws.UndoBefore(0)
		got, _ := before.Bytes()
		done <- err == nil && bytes.Equal(got, start) && ws.Undo()
	}()
	select {
	case ok := <-done:
		now, _ := d.Bytes()
		if !ok || !bytes.Equal(now, start) {
			t.Fatalf("undo ok=%v\n%s\nwant\n%s", ok, now, start)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("undo did not finish")
	}
	if !ws.Redo() {
		t.Fatal("redo")
	}
	if now, _ := d.Bytes(); !bytes.Equal(now, swapped) {
		t.Fatalf("redo:\n%s\nwant\n%s", now, swapped)
	}
}

// One edit takes a card out of its container, resizes it and deletes the
// container. Redo must give back the resized card.
func TestRedoKeepsAChangeToANodeRestoredIntoARemovedSubtree(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"screen","type":"frame","width":300,"height":300,"children":[
			{"id":"frame-1","type":"frame","width":200,"height":200,"children":[
				{"id":"card","type":"frame","width":50,"height":50}]}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := NewWorkspace(d)
	now := func() []byte { b, _ := d.Bytes(); return b }
	start := now()
	if err := ws.EditSimple("Edit", func(d *Document) {
		card := d.Find("card")
		d.Move(card, d.Find("screen"), 0)
		card.Set("width", 80.0)
		d.Find("frame-1").Remove()
	}); err != nil {
		t.Fatal(err)
	}
	after := now()
	if !ws.Undo() || !bytes.Equal(now(), start) {
		t.Fatalf("undo:\n%s", now())
	}
	if !ws.Redo() || !bytes.Equal(now(), after) {
		t.Fatalf("redo:\n%s\nwant\n%s", now(), after)
	}
}

// A node edited and removed with its parent, then a new node that reuses its
// ID created and removed later in the same coalesced step: undo must restore
// the original node.
func TestCoalescedStepRestoresANodeWhoseIDWasReused(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"screen","type":"frame","width":300,"height":300,"children":[
			{"id":"frame-1","type":"frame","width":200,"height":200,"children":[
				{"id":"rectangle-1","type":"rectangle","width":5,"height":5,"fill":"#000"}]}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := NewWorkspace(d)
	now := func() []byte { b, _ := d.Bytes(); return b }
	start := now()
	for _, f := range []func(d *Document){
		func(d *Document) { d.Find("rectangle-1").Set("fill", "#f00") },
		func(d *Document) { d.Find("frame-1").Remove() },
		func(d *Document) {
			d.AddChild(d.Find("screen"), NewNode(d.NewID("rectangle"), "rectangle", map[string]any{"width": 1.0}))
		},
		func(d *Document) { d.Find("rectangle-1").Remove() },
	} {
		ws.Coalesce("agent")
		if err := ws.EditSimple("Edit", f); err != nil {
			t.Fatal(err)
		}
	}
	if ws.UndoDepth() != 1 || !ws.Undo() || !bytes.Equal(now(), start) {
		t.Fatalf("undo:\n%s\nwant\n%s", now(), start)
	}
}

const reusedIDDoc = `{"version":"1","children":[
	{"id":"screen","type":"frame","width":100,"height":100,"children":[
		{"id":"rectangle-1","type":"rectangle","width":10,"height":10,"name":"Old"}]}]}`

// A coalesced step removes rectangle-1 and draws a new rectangle that reuses
// the ID. Once the step has been undone and redone, or another step has been
// pushed above it and undone, an edit with the same key must not merge into
// it: it can no longer tell the nodes it created from those it found.
func TestCoalescingDoesNotMergeIntoAStepThatForgotItsCreatedNodes(t *testing.T) {
	for name, between := range map[string]func(ws *Workspace){
		"undo and redo": func(ws *Workspace) {
			if !ws.Undo() || !ws.Redo() {
				t.Fatal("undo and redo")
			}
		},
		"undo of a later step": func(ws *Workspace) {
			if err := ws.EditSimple("User", func(d *Document) { d.Find("screen").Set("width", 120.0) }); err != nil {
				t.Fatal(err)
			}
			if !ws.Undo() {
				t.Fatal("undo")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, err := Parse(strings.NewReader(reusedIDDoc), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			ws := NewWorkspace(d)
			now := func() []byte { b, _ := d.Bytes(); return b }
			start := now()
			ws.Coalesce("agent")
			if err := ws.EditSimple("Edit", func(d *Document) {
				d.Find("rectangle-1").Remove()
				d.AddChild(d.Find("screen"), NewNode(d.NewID("rectangle"), "rectangle", map[string]any{"width": 50.0, "name": "New"}))
			}); err != nil {
				t.Fatal(err)
			}
			between(ws)
			depth := ws.UndoDepth()
			ws.Coalesce("agent")
			if err := ws.EditSimple("Edit", func(d *Document) { d.Find("rectangle-1").Set("width", 60.0) }); err != nil {
				t.Fatal(err)
			}
			for ws.UndoDepth() > 0 {
				if !ws.Undo() {
					t.Fatal("undo")
				}
			}
			if got := now(); !bytes.Equal(got, start) {
				t.Fatalf("undo (depth %d before the edit):\n%s\nwant\n%s", depth, got, start)
			}
		})
	}
}
