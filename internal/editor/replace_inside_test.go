package editor

import (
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
