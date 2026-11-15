package editor

import (
	"bytes"
	"strings"
	"testing"

	"maquette/internal/mqt"
)

func TestReplaceInsideInstanceIsUndoable(t *testing.T) {
	doc, err := mqt.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"card","type":"frame","reusable":true,"width":100,"height":50,"children":[
  {"id":"title","type":"text","content":"Title"}]},
 {"id":"icon","type":"frame","width":10,"height":10},
 {"id":"inst","type":"ref","ref":"card"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.Sel = []string{"inst/title"}
	s.replaceInsideInstance(`{"type":"maquette-clipboard","nodes":[{"id":"icon","type":"frame","width":10,"height":10}]}`)
	if spec := doc.FindLocal("inst").Override("title"); spec["type"] != "frame" {
		t.Fatalf("no replacement written: %v (%s)", spec, s.Status)
	}
	s.WS.Undo()
	if doc.FindLocal("inst").Override("title") != nil {
		t.Fatal("undo left the replacement")
	}
	s.Sel = []string{"inst"}
	s.replaceInsideInstance(`{}`)
	if s.Status == "" {
		t.Fatal("selecting the instance root should report an error")
	}
}

// TestInstanceFieldEditRecordsItsOverride checks that an inspector edit of a
// node inside an instance, nested in another layer, records the override the
// instance holds in undo, which serializes that layer alone.
func TestInstanceFieldEditRecordsItsOverride(t *testing.T) {
	doc, err := mqt.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"card","type":"frame","reusable":true,"width":100,"height":50,"children":[
  {"id":"title","type":"text","content":"Title"}]},
 {"id":"page","type":"frame","width":300,"height":200,"children":[{"id":"inst","type":"ref","ref":"card"}]},
 {"id":"other","type":"frame","width":10,"height":10}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	if err := s.editProps("Set Name", s.FindPath("page/inst/title"), func() {
		s.setProp(s.FindPath("page/inst/title"), "name", "Heading")
	}); err != nil {
		t.Fatal(err)
	}
	edited, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if spec := doc.FindLocal("inst").Override("title"); spec["name"] != "Heading" {
		t.Fatalf("no override written: %v", spec)
	}
	s.WS.Undo()
	if doc.FindLocal("inst").Override("title") != nil {
		t.Fatal("undo left the override")
	}
	s.WS.Redo()
	if redone, _ := doc.Bytes(); !bytes.Equal(redone, edited) {
		t.Fatalf("redo restored\n%s\nwant\n%s", redone, edited)
	}
}
