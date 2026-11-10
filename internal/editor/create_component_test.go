package editor

import (
	"strings"
	"testing"

	"penpoc/internal/pen"
)

const createComponentDoc = `{"version":"2.22","children":[
 {"type":"frame","id":"button","reusable":true,"width":80,"height":30,"children":[
  {"type":"text","id":"label","content":"Hi"}]},
 {"type":"frame","id":"plain","x":200,"width":50,"height":50},
 {"type":"ref","id":"inst","ref":"button","x":0,"y":100}]}`

func TestCanCreateComponentOnlyForPlainLayers(t *testing.T) {
	doc, err := pen.Parse(strings.NewReader(createComponentDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	for path, want := range map[string]bool{
		"button": false, "plain": true, "inst": false, "inst/label": false,
	} {
		e := s.FindPath(path)
		if e == nil {
			t.Fatalf("missing %s", path)
		}
		if got := s.canCreateComponent(e); got != want {
			t.Errorf("canCreateComponent(%s) = %v, want %v", path, got, want)
		}
	}
	s.Sel = []string{"plain"}
	s.createComponent()
	if !doc.FindLocal("plain").Reusable() {
		t.Fatal("createComponent did not mark the layer reusable")
	}
}
