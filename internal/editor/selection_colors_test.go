package editor

import (
	"blueline/internal/ble"
	"strings"
	"testing"
)

const selectionColorsDoc = `{"version":"1","themes":{"mode":["Light","Dark"]},"variables":{
 "brand":{"type":"color","value":"#112233"},
 "accent":{"type":"color","value":[{"value":"#AAAAAA","theme":{"mode":"Light"}},{"value":"#222222","theme":{"mode":"Dark"}}]}},
"children":[
 {"type":"frame","id":"card","reusable":true,"width":100,"height":50,"fill":"#FF0000","children":[
  {"type":"text","id":"label","content":"Hi","fill":"#FF00FF"}]},
 {"type":"frame","id":"screen","x":300,"y":0,"width":400,"height":300,"layout":"none","fill":"#FFFFFF","children":[
  {"type":"rectangle","id":"r1","width":10,"height":10,"fill":"#FF0000","stroke":"#00FF00","strokeWidth":2},
  {"type":"rectangle","id":"r2","width":10,"height":10,"fill":"#FF0000","effect":{"type":"shadow","color":"#00000040","offset":{"x":0,"y":2},"blur":4}},
  {"type":"rectangle","id":"r3","width":10,"height":10,"fill":{"type":"gradient","gradientType":"linear","colors":[{"color":"#0000FF","position":0},{"color":"#FF0000","position":1}]}},
  {"type":"rectangle","id":"off","width":10,"height":10,"fill":[{"type":"color","color":"#123456","enabled":false},"#0000FF"]},
  {"type":"rectangle","id":"hidden","enabled":false,"width":10,"height":10,"fill":"#ABCDEF"},
  {"type":"rectangle","id":"bound","width":10,"height":10,"fill":"$brand"},
  {"type":"frame","id":"dark","theme":{"mode":"Dark"},"width":20,"height":20,"children":[
   {"type":"rectangle","id":"themed","width":10,"height":10,"fill":"$accent"}]}]},
 {"type":"ref","ref":"card","id":"inst","x":0,"y":200}]}`

func selectionColorsSession(t *testing.T, paths ...string) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(selectionColorsDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.Sel = paths
	return s
}

func colorGroupFor(t *testing.T, s *canvas, key string) colorGroup {
	t.Helper()
	for _, g := range s.selectionColors(s.SelectionNodes()) {
		if (g.token != "" && "$"+g.token == key) || (g.token == "" && colorHex(g.color) == key) {
			return g
		}
	}
	t.Fatalf("no colour group %s", key)
	return colorGroup{}
}

func selFill(s *canvas, id string) any { return s.Doc.Find(id).Value("fill") }

func TestSelectionColorsCoverNestedLayersAndInstances(t *testing.T) {
	s := selectionColorsSession(t, "screen", "inst")
	counts := map[string]int{}
	for _, g := range s.selectionColors(s.SelectionNodes()) {
		key := colorHex(g.color)
		if g.token != "" {
			key = "$" + g.token
		}
		counts[key] = len(g.uses)
	}
	want := map[string]int{
		"#FF0000": 4, // r1, r2, a gradient stop, the instance root
		"#0000FF": 2, // a gradient stop and the enabled fill after a disabled one
		"#FFFFFF": 1, "#00FF00": 1, "#00000040": 1,
		"#FF00FF": 1, // text inside the instance
		"$brand":  1, "$accent": 1,
	}
	for key, n := range want {
		if counts[key] != n {
			t.Errorf("%s used %d times, want %d (all: %v)", key, counts[key], n, counts)
		}
	}
	for _, excluded := range []string{"#123456", "#ABCDEF"} {
		if _, ok := counts[excluded]; ok {
			t.Errorf("%s from a disabled paint or hidden layer was listed", excluded)
		}
	}
	if g := colorGroupFor(t, s, "$accent"); colorHex(g.color) != "#222222" {
		t.Errorf("$accent shown as %s, want its value in the layer's dark mode", colorHex(g.color))
	}
}

func TestRecolorChangesEveryUseInOneUndoStep(t *testing.T) {
	s := selectionColorsSession(t, "screen", "inst")
	depth := s.WS.UndoDepth()
	g := colorGroupFor(t, s, "#FF0000")
	if err := s.recolor("Set colors", g.uses, func(colorUse) any { return "#010203" }); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	if s.WS.UndoDepth() != depth+1 {
		t.Fatalf("undo depth %d, want one step more than %d", s.WS.UndoDepth(), depth)
	}
	if selFill(s, "r1") != "#010203" || selFill(s, "r2") != "#010203" {
		t.Fatalf("fills = %v, %v", selFill(s, "r1"), selFill(s, "r2"))
	}
	stops := selFill(s, "r3").(map[string]any)["colors"].([]any)
	if stops[0].(map[string]any)["color"] != "#0000FF" || stops[1].(map[string]any)["color"] != "#010203" {
		t.Fatalf("gradient stops = %v, want only the red one changed", stops)
	}
	if selFill(s, "card") != "#FF0000" {
		t.Fatalf("component origin changed to %v; an instance edit is an override", selFill(s, "card"))
	}
	if selFill(s, "inst") != "#010203" {
		t.Fatalf("instance fill = %v", selFill(s, "inst"))
	}
	if g := colorGroupFor(t, s, "#010203"); len(g.uses) != 4 {
		t.Fatalf("recoloured group has %d uses, want 4", len(g.uses))
	}

	s.WS.Undo()
	s.InvalidateLayout()
	if selFill(s, "r1") != "#FF0000" || selFill(s, "inst") != nil {
		t.Fatalf("after undo: r1=%v inst=%v", selFill(s, "r1"), selFill(s, "inst"))
	}
}

func TestRecolorWritesInstanceOverridesForItsContents(t *testing.T) {
	s := selectionColorsSession(t, "inst")
	g := colorGroupFor(t, s, "#FF00FF")
	if err := s.recolor("Set colors", g.uses, func(colorUse) any { return "#00FFFF" }); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	inst := s.Doc.Find("inst")
	spec := inst.Value("descendants").(map[string]any)["label"].(map[string]any)
	if spec["fill"] != "#00FFFF" {
		t.Fatalf("override = %v", spec)
	}
	if selFill(s, "label") != "#FF00FF" {
		t.Fatalf("component text changed to %v", selFill(s, "label"))
	}
}

func TestRecolorLeavesTokenBoundColorsUntilDeliberate(t *testing.T) {
	s := selectionColorsSession(t, "screen")
	literal := colorGroupFor(t, s, "#FF0000")
	if err := s.recolor("Set colors", literal.uses, func(colorUse) any { return "#112233" }); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	if selFill(s, "bound") != "$brand" {
		t.Fatalf("literal recolour overwrote a bound fill: %v", selFill(s, "bound"))
	}
	if g := colorGroupFor(t, s, "$brand"); len(g.uses) != 1 {
		t.Fatalf("$brand group has %d uses, want only the bound one", len(g.uses))
	}

	if err := s.recolor("Bind colors", colorGroupFor(t, s, "#112233").uses, func(colorUse) any { return "$brand" }); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	if selFill(s, "r1") != "$brand" || selFill(s, "bound") != "$brand" {
		t.Fatal("binding a literal group did not bind every use")
	}

	bound := colorGroupFor(t, s, "$brand")
	if err := s.recolor("Unlink colors", bound.uses, s.literalColor); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	if selFill(s, "bound") != "#112233" || selFill(s, "r2") != "#112233" {
		t.Fatalf("unlinking left %v, %v", selFill(s, "bound"), selFill(s, "r2"))
	}
}

func TestSelectionColorsSectionAppearsOnlyForSeveralColours(t *testing.T) {
	folded := collapsedSections["Selection colours"]
	t.Cleanup(func() { collapsedSections["Selection colours"] = folded })
	collapsedSections["Selection colours"] = true
	s := selectionColorsSession(t, "screen")
	tt, _ := multiInspectorTester(s)
	if err := tt.Click("Selection colours"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("#FF0000") {
		t.Fatalf("section missing for a container using several colours: %v", tt.Texts())
	}
	s = selectionColorsSession(t, "screen/bound", "screen/dark/themed")
	tt, _ = multiInspectorTester(s)
	if tt.HasText("#FF0000") {
		t.Fatalf("lists colours outside the selection: %v", tt.Texts())
	}
	s = selectionColorsSession(t, "screen/bound")
	s.Sel = []string{"screen/bound", "screen/bound"}
	tt, _ = multiInspectorTester(s)
	if tt.HasText("Selection colours") {
		t.Fatal("section shown for a single colour")
	}
}

func TestDetachingAColourThatDoesNotResolveKeepsIt(t *testing.T) {
	d, err := ble.Parse(strings.NewReader(`{"version":"1","variables":{"brand":{"type":"color","value":"#112233"}},
 "children":[{"type":"rectangle","id":"r","x":0,"y":0,"width":10,"height":10,"fill":"$gone"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(d)
	e := s.FindPath("r")
	if got := s.detachedColor("$gone", e); got != "$gone" {
		t.Errorf("detaching a missing token gave %v, want it kept", got)
	}
	if got := s.detachedColor("$brand", e); got != "#112233" {
		t.Errorf("detaching $brand gave %v, want #112233", got)
	}
}
