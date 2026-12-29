package ble

import (
	"os"
	"path/filepath"
	"testing"
)

const artFixture = `{"version":"1","blueline":{"schemaVersion":1,"art":{}},"children":[
 {"id":"mark","type":"frame","width":100,"height":50,"layout":"none","clip":true,"children":[
  {"id":"box","type":"rectangle","x":10,"y":10,"width":40,"height":30,"cornerRadius":4,"fill":"#111111","stroke":"#222222","effect":{"type":"noise"}}]}]}`

// artDesign writes artFixture and a design beside it that imports it, holding
// a component and the refs given.
func artDesign(t *testing.T, refs string) (*Workspace, string) {
	t.Helper()
	dir := t.TempDir()
	art := filepath.Join(dir, "Logo.art.ble")
	design := filepath.Join(dir, "Home.ble")
	for path, data := range map[string]string{
		art: artFixture,
		design: `{"version":"1","imports":{"art":"Logo.art.ble"},"children":[
		 {"id":"chip","type":"frame","reusable":true,"width":100,"height":50,"layout":"none","children":[
		  {"id":"dot","type":"rectangle","x":10,"y":10,"width":40,"height":30}]},` + refs + `]}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := readLibraryFile(design)
	if err != nil {
		t.Fatal(err)
	}
	return NewWorkspace(d), art
}

// expandedBox returns the first child of the root with id.
func expandedBox(t *testing.T, d *Document, id string) *Node {
	t.Helper()
	root := d.Layout(nil).Find(id)
	if root == nil {
		t.Fatalf("no node %q", id)
	}
	return root.Children[0].Node
}

func TestPlacedArtworkScalesToItsBoxBeforeOverrides(t *testing.T) {
	ws, _ := artDesign(t, `
	 {"id":"wide","type":"ref","ref":"art:mark","width":200},
	 {"id":"square","type":"ref","ref":"art:mark","width":200,"height":200},
	 {"id":"recoloured","type":"ref","ref":"art:mark","width":200,"descendants":{"box":{"fill":"#FF0000","cornerRadius":3}}},
	 {"id":"plain","type":"ref","ref":"art:mark"},
	 {"id":"component","type":"ref","ref":"chip","width":200}`)
	want := func(id, key string, v float64) {
		t.Helper()
		if got := expandedBox(t, ws.Doc, id).NumOr(key, -1); got != v {
			t.Errorf("%s %s = %v, want %v", id, key, got, v)
		}
	}
	want("wide", "width", 80)
	want("wide", "x", 20)
	want("wide", "cornerRadius", 8)
	want("wide", "strokeWidth", 2)
	if got := marshal(t, expandedBox(t, ws.Doc, "wide").Value("effect")); got != `{"size":2,"type":"noise"}` {
		t.Errorf("wide effect = %s, want the grain scaled", got)
	}
	// A box of another shape centres the drawing.
	want("square", "width", 80)
	want("square", "y", 70)
	// Overrides are written at the size of the instance.
	want("recoloured", "cornerRadius", 3)
	if got := expandedBox(t, ws.Doc, "recoloured").Str("fill"); got != "#FF0000" {
		t.Errorf("override fill = %q", got)
	}
	want("plain", "width", 40)
	want("component", "width", 40)

	// Scaling a placed artboard resizes its box; the artwork follows from that.
	if err := ws.EditSimple("Scale", func(d *Document) {
		if err := d.ScaleNodes([]string{"wide"}, 2, Point{}, nil); err != nil {
			t.Fatal(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if ref := ws.Doc.Find("wide"); ref.NumOr("width", 0) != 400 || ref.Value("descendants") != nil {
		t.Errorf("scaled ref: width %v, descendants %v", ref.Value("width"), ref.Value("descendants"))
	}
	want("wide", "width", 160)
}

func TestArtFileRoundTripAndCycles(t *testing.T) {
	ws, art := artDesign(t, `{"id":"placed","type":"ref","ref":"art:mark"}`)
	data, err := NewArt().Bytes()
	if err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "New.art.ble")
	if err := os.WriteFile(fresh, data, 0o600); err != nil {
		t.Fatal(err)
	}
	read, err := ReadArt(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if boards := read.Artboards(); len(boards) != 1 || boards[0].NumOr("width", 0) != ArtboardSize || boards[0].Str("layout") != "none" {
		t.Errorf("artboards = %v", boards)
	}
	// The design imports the art file, so the art file cannot import it back.
	d, err := ReadArt(art)
	if err != nil {
		t.Fatal(err)
	}
	other := NewWorkspace(d)
	design := filepath.Join(filepath.Dir(art), "Home.ble")
	if _, _, err := other.PlaceArt(art, art, "mark", nil, 0, 0, 0, 0); err == nil {
		t.Error("an art file placed its own artboard")
	}
	if _, _, err := ws.PlaceArt(design, design, "mark", nil, 0, 0, 0, 0); err == nil {
		t.Error("a design was accepted as an art file")
	}
}

// A binding kept while scaling would draw the artwork at the token's size.
func TestPlacedArtworkScalesTokenBoundValues(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"Logo.art.ble": `{"version":"1","blueline":{"schemaVersion":1,"art":{}},
		 "variables":{"size":{"type":"number","value":40},"round":{"type":"number","value":4}},
		 "children":[{"id":"mark","type":"frame","width":"$size","height":"$size","layout":"none","children":[
		  {"id":"box","type":"rectangle","width":"$size","height":"$size","cornerRadius":["$round",0,"$round",0],
		   "effect":[{"type":"shadow","color":"#000000","blur":"$round"}]}]}]}`,
		"Home.ble": `{"version":"1","imports":{"art":"Logo.art.ble"},"children":[
		 {"id":"placed","type":"ref","ref":"art:mark","width":80,"descendants":{"box":{"x":3}}}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := readLibraryFile(filepath.Join(dir, "Home.ble"))
	if err != nil {
		t.Fatal(err)
	}
	box := expandedBox(t, d, "placed")
	radius, _ := box.Value("cornerRadius").([]any)
	effects, _ := box.Value("effect").([]any)
	if box.NumOr("width", 0) != 80 || len(radius) != 4 || radius[0] != 8.0 || len(effects) != 1 || effects[0].(map[string]any)["blur"] != 8.0 {
		t.Fatalf("width %v, cornerRadius %v, effect %v", box.Value("width"), radius, effects)
	}
	// Scaling the instance takes what it overrides with it.
	if err := NewWorkspace(d).EditSimple("Scale", func(d *Document) {
		if err := d.ScaleNodes([]string{"placed"}, 2, Point{}, nil); err != nil {
			t.Fatal(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if x := expandedBox(t, d, "placed").NumOr("x", 0); x != 6 {
		t.Errorf("override x = %v, want 6", x)
	}
}

// The mode an artwork is scaled in is the one where it is shown, not where the
// component holding it is defined.
func TestPlacedArtworkScalesInTheModeItIsShownIn(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"Logo.art.ble": `{"version":"1","blueline":{"schemaVersion":1,"art":{}},"themes":{"Mode":["Light","Dark"]},
		 "variables":{"size":{"type":"number","value":[{"value":100,"theme":{"Mode":"Light"}},{"value":160,"theme":{"Mode":"Dark"}}]}},
		 "children":[{"id":"mark","type":"frame","width":"$size","height":"$size","layout":"none","children":[
		  {"id":"box","type":"rectangle","width":40,"height":"$size"}]}]}`,
		"Home.ble": `{"version":"1","themes":{"Mode":["Light","Dark"]},"imports":{"art":"Logo.art.ble"},"children":[
		 {"id":"card","type":"frame","reusable":true,"layout":"none","children":[
		  {"id":"logo","type":"ref","ref":"art:mark","width":320},
		  {"id":"slot","type":"frame","layout":"none"}]},
		 {"id":"wrap","type":"frame","reusable":true,"layout":"none","children":[{"id":"inner","type":"ref","ref":"card"}]},
		 {"id":"light","type":"ref","ref":"card"},
		 {"id":"dark","type":"ref","ref":"card","theme":{"Mode":"Dark"}},
		 {"id":"nested","type":"ref","ref":"wrap","theme":{"Mode":"Dark"}},
		 {"id":"slotted","type":"ref","ref":"card","theme":{"Mode":"Dark"},"descendants":{"slot":{"children":[
		  {"id":"held","type":"ref","ref":"art:mark","width":320}]}}},
		 {"id":"resized","type":"ref","ref":"card","descendants":{"logo":{"width":50}}}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := readLibraryFile(filepath.Join(dir, "Home.ble"))
	if err != nil {
		t.Fatal(err)
	}
	laid := d.Layout(nil)
	// The box is 40 of an artboard 100 wide in light and 160 in dark.
	for path, want := range map[string]float64{
		"light/logo/box": 128, "dark/logo/box": 80, "nested/inner/logo/box": 80,
		"slotted/held/box": 80, "resized/logo/box": 20,
	} {
		e := laid.Find(path)
		if e == nil {
			t.Fatalf("no layer %s", path)
		}
		if got := e.Node.NumOr("width", -1); got != want {
			t.Errorf("%s width = %v, want %v", path, got, want)
		}
	}
}
