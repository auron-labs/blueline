package pen

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func (w *Workspace) SetProp(n *Node, key string, v any, label string) error {
	return w.Edit(label, func(d *Document) error {
		n.Set(key, v)
		return nil
	})
}

func historyDoc(t *testing.T) (*Workspace, func() []byte) {
	t.Helper()
	d, err := Parse(strings.NewReader(`{"version":"2.22","children":[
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
	states := [][]byte{bytesNow()}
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

func TestEditAfterTheDocumentIsReplacedUsesTheNewDocument(t *testing.T) {
	ws, _ := historyDoc(t)
	if err := ws.SetProp(ws.Doc.Find("a"), "x", 5.0, "Move"); err != nil {
		t.Fatal(err)
	}
	replacement, err := Parse(strings.NewReader(`{"version":"2.22","children":[{"id":"c","type":"rectangle","x":0,"y":0,"width":1,"height":1}]}`), t.TempDir())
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
