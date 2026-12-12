package editor

import (
	"blueline/internal/ble"
	"slices"
	"strings"
	"testing"
)

const overridesFixture = `{"version":"1","children":[
 {"id":"card","type":"frame","reusable":true,"x":0,"y":0,"width":200,"height":100,"children":[
  {"id":"title","type":"text","name":"Title","content":"Hello"},
  {"id":"row","type":"rectangle","name":"Row","width":10,"height":10},
  {"id":"body","type":"frame","name":"Body","width":50,"height":50}]},
 {"id":"inst","type":"ref","ref":"card","x":300,"y":0,"descendants":{
  "body":{"children":[{"id":"extra","type":"rectangle","width":5,"height":5}]},
  "row":{"enabled":false},
  "title":{"content":"Welcome"},
  "gone":{"fill":"#FF0000","width":4}}}]}`

func overridesSession(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(overridesFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return newCanvas(doc)
}

func TestInstanceOverridesAreNamedInLayerOrder(t *testing.T) {
	s := overridesSession(t)
	got := instanceOverrides(s.Doc, s.Doc.Find("inst"))
	want := []instanceOverride{
		{"title", "Title", "Welcome"},
		{"row", "Row", "Hidden"},
		{"body", "Body", "1 layer in the slot"},
		{"gone", "gone", "Fill, Width"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("overrides = %v, want %v", got, want)
	}
}

func TestInstanceOverridesAreResetOneOrAllAtATime(t *testing.T) {
	s := overridesSession(t)
	s.Sel = []string{"inst"}
	a := &editorApp{cv: s}
	tt := newTester(func() { a.inspector() }, 384, 1600)
	overridden := func() []string {
		overrides := instanceOverrides(s.Doc, s.Doc.Find("inst"))
		paths := make([]string, 0, len(overrides))
		for _, o := range overrides {
			paths = append(paths, o.path)
		}
		return paths
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	click("Reset Row")
	if got := overridden(); !slices.Equal(got, []string{"title", "body", "gone"}) {
		t.Fatalf("after resetting Row: %v", got)
	}
	click("Reset all overrides")
	if got := overridden(); len(got) != 0 {
		t.Fatalf("after resetting all: %v", got)
	}
	s.WS.Undo()
	if got := overridden(); len(got) != 3 {
		t.Fatalf("resetting all is not one undo step: %v", got)
	}
}
