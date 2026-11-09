package pen

import (
	"bytes"
	"strings"
	"testing"
)

func TestCommentsAreUndoableAndSurviveSaveAndLoad(t *testing.T) {
	ws, _ := historyDoc(t)
	first, err := ws.AddComment(CommentByPerson, "  Tighten this up ", "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ws.AddComment(CommentByAgent, "Loose note", "", &CommentPoint{X: 40, Y: 12})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID || first.Text != "Tighten this up" {
		t.Fatalf("comments %+v %+v", first, second)
	}
	if err := ws.SetCommentResolved(first.ID, true); err != nil {
		t.Fatal(err)
	}

	saved, err := ws.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Parse(bytes.NewReader(saved), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.Comments()
	if len(got) != 2 || !got[0].Resolved || got[0].NodeID != "a" || got[1].Point == nil || got[1].Point.X != 40 {
		t.Fatalf("loaded comments %+v", got)
	}
	if again, _ := loaded.Bytes(); !bytes.Equal(again, saved) {
		t.Fatal("comments did not round trip byte for byte")
	}

	if err := ws.DeleteComment(second.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		ws.Undo()
	}
	if len(ws.Doc.Comments()) != 0 {
		t.Fatalf("undo left %+v", ws.Doc.Comments())
	}
	ws.Redo()
	if len(ws.Doc.Comments()) != 1 {
		t.Fatal("redo did not restore the comment")
	}
}

func TestCommentOnDeletedLayerStaysInTheFile(t *testing.T) {
	ws, _ := historyDoc(t)
	c, err := ws.AddComment(CommentByPerson, "Align with b", "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.Delete(ws.Doc.Find("a")); err != nil {
		t.Fatal(err)
	}
	if got, ok := ws.Doc.Comment(c.ID); !ok || got.NodeID != "a" {
		t.Fatalf("comment after deleting its layer: %+v %v", got, ok)
	}
}

func TestInvalidCommentsAreRejected(t *testing.T) {
	base := `{"version":"2.22","children":[],"penpoc":{"schemaVersion":1,"comments":[%s]}}`
	for name, comment := range map[string]string{
		"no text":         `{"id":"c1","text":" ","author":"person","created":"2026-01-02T03:04:05Z"}`,
		"unknown author":  `{"id":"c1","text":"x","author":"robot","created":"2026-01-02T03:04:05Z"}`,
		"bad time":        `{"id":"c1","text":"x","author":"person","created":"yesterday"}`,
		"layer and point": `{"id":"c1","text":"x","author":"person","created":"2026-01-02T03:04:05Z","nodeId":"a","point":{"x":1,"y":2}}`,
		"duplicate":       `{"id":"c1","text":"x","author":"person","created":"2026-01-02T03:04:05Z"},{"id":"c1","text":"y","author":"agent","created":"2026-01-02T03:04:05Z"}`,
	} {
		if _, err := Parse(strings.NewReader(strings.Replace(base, "%s", comment, 1)), t.TempDir()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ws, _ := historyDoc(t)
	if err := ws.SetCommentResolved("c9", true); err == nil {
		t.Error("resolved a missing comment")
	}
}
