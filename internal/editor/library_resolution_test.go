package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func writeLibraryJSON(t *testing.T, path, source string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}

func libraryResolutionFixture(t *testing.T) *ble.Document {
	t.Helper()
	dir := t.TempDir()
	writeLibraryJSON(t, filepath.Join(dir, "base", "base.lib.ble"), `{
		"version":"1","themes":{"mode":["Cabinet","Console"]},
		"variables":{
			"accent":{"type":"color","value":[{"value":"#0000FF","theme":{"mode":"Cabinet"}},{"value":"#00FFFF","theme":{"mode":"Console"}},{"value":"#FF00FF","theme":{"mode":"Console"}}]},
			"alias":{"type":"color","value":"$accent"},"size":{"type":"number","value":12},
			"asset":{"type":"string","value":"image.png"}
		},
		"children":[{"id":"inner","type":"frame","reusable":true,"width":"$size","height":30,"fill":"$alias",
			"cornerRadius":["$size",2,3,4],"children":[{"id":"label","type":"text","content":"Nested","fill":"$alias","fontSize":12}]}]
	}`)
	writeLibraryJSON(t, filepath.Join(dir, "kit", "kit.lib.ble"), `{
		"version":"1","imports":{"base":"../base/base.lib.ble"},"themes":{"mode":["Cabinet","Console"]},
		"blueline":{"schemaVersion":1,"designSystem":{"title":"Kit"}},
		"variables":{"accent":{"type":"color","value":"#00FF00"},"pad":{"type":"number","value":6},"alias":{"type":"color","value":"$base:alias"}},
		"children":[{"id":"button","type":"frame","name":"Nested library button","reusable":true,"width":128,"height":80,
			"padding":["$pad",8],"fill":"$alias","children":[
				{"id":"nested","type":"ref","ref":"base:inner","descendants":{"label":{"fill":"$accent"}}},
				{"id":"own-label","type":"text","content":"Kit","fill":"$accent","fontSize":12}
			]}]
	}`)
	d, err := ble.Parse(strings.NewReader(`{
		"version":"1","imports":{"kit":"kit/kit.lib.ble"},
		"blueline":{"schemaVersion":1,"designSystemAlias":"kit"},
		"variables":{"accent":{"type":"color","value":"#FF0000"},"pad":{"type":"number","value":3}},
		"children":[{"id":"original","type":"ref","ref":"kit:button"},
			{"id":"override","type":"ref","ref":"kit:button","x":160,"fill":"$accent",
			"descendants":{"nested/label":{"fill":"$accent"},"nested":{"cornerRadius":["$pad",2,3,4]}}}]
	}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLibraryResolutionOwnershipAndThemes(t *testing.T) {
	d := libraryResolutionFixture(t)
	before, _ := d.Library("kit").Bytes()
	s := session.New(d)
	str := func(path, property, want string) {
		t.Helper()
		e := s.FindPath(path)
		if e == nil {
			t.Fatalf("missing pen.expanded descendant %s", path)
		}
		if got, ok := d.EvalStr(e.Node, property, s.Doc.ThemeAt(e)); !ok || got != want {
			t.Fatalf("%s.%s = %q (%v), want %q", path, property, got, ok, want)
		}
	}
	str("original", "fill", "#0000FF")
	str("original/nested", "fill", "#0000FF")
	str("original/nested/label", "fill", "#00FF00")
	str("override", "fill", "#FF0000")
	str("override/nested/label", "fill", "#FF0000")
	if owner, variable := d.VariableDefinition("kit:base:size"); owner != d.Library("kit").Library("base") || variable.Type != "number" {
		t.Fatal("explicit nested token lookup lost its definition owner")
	}
	if _, err := d.Eval("$accent.missing", nil); err == nil {
		t.Fatal("an unqualified missing token must not search imported libraries")
	}
	if pad := d.Padding(s.FindPath("original").Node, s.Doc.ThemeAt(s.FindPath("original"))); pad != [4]float64{6, 8, 6, 8} {
		t.Fatalf("imported array padding = %v", pad)
	}
	for path, want := range map[string][4]float64{"original/nested": {12, 2, 3, 4}, "override/nested": {3, 2, 3, 4}} {
		e := s.FindPath(path)
		_, got, ok := d.CornerRadii(e.Node, s.Doc.ThemeAt(e))
		if !ok || got != want {
			t.Fatalf("%s radius = %v (%v), want %v", path, got, ok, want)
		}
	}
	d.ThemeOverride = ble.Theme{"mode": "Console"}
	str("original/nested", "fill", "#FF00FF")
	d.FindLocal("original").Set("theme", map[string]any{"mode": "Cabinet"})
	s.InvalidateLayout()
	str("original/nested", "fill", "#0000FF")
	str("override/nested", "fill", "#FF00FF")
	if after, _ := d.Library("kit").Bytes(); !bytes.Equal(before, after) {
		t.Fatal("rendering or consumer overrides mutated the library source")
	}
	if got := s.FindPath("original/nested").Source; got != d.Find("kit:nested") || got.ID != "nested" {
		t.Fatal("qualification changed the source node or descendant addressing")
	}
	if errors := d.MissingVariables(); len(errors) != 0 {
		t.Fatalf("valid qualified bindings reported missing: %v", errors)
	}
}

func TestLibraryDescendantReplacementsKeepTheirAuthorsScope(t *testing.T) {
	d := libraryResolutionFixture(t)
	kit := d.Library("kit")
	kit.Find("nested").Set("descendants", map[string]any{"label": map[string]any{
		"children": []any{map[string]any{"type": "ref", "id": "inside", "ref": "base:inner", "fill": "$accent"}},
	}})
	d.FindLocal("override").Set("descendants", map[string]any{
		"nested/label": map[string]any{"type": "frame", "id": "replacement", "fill": "$accent", "children": []any{
			map[string]any{"type": "ref", "id": "local-child", "ref": "kit:base:inner", "fill": "$accent"},
		}},
	})
	s := session.New(d)
	for path, want := range map[string]string{
		"original/nested/label/inside":            "#00FF00",
		"override/nested/replacement":             "#FF0000",
		"override/nested/replacement/local-child": "#FF0000",
	} {
		e := s.FindPath(path)
		if e == nil {
			t.Fatalf("missing replacement %s", path)
		}
		if got, _ := d.EvalStr(e.Node, "fill", s.Doc.ThemeAt(e)); got != want {
			t.Fatalf("%s.fill = %s, want %s", path, got, want)
		}
	}
	// Full replacement by a ref must expand that ref, retaining the addressed ID.
	d.FindLocal("override").Set("descendants", map[string]any{"nested/label": map[string]any{"type": "ref", "ref": "kit:base:inner", "fill": "$accent"}})
	s.InvalidateLayout()
	if e := s.FindPath("override/nested/label/label"); e == nil {
		t.Fatal("a ref replacement did not expand its reusable tree")
	}
}

func TestLibraryBindingErrorsAndExactReferenceWalker(t *testing.T) {
	d := libraryResolutionFixture(t)
	d.Library("kit").Variables["alias"].Value = "$base:missing"
	d.FindLocal("override").Set("padding", []any{"$missing.padding", 4})
	errors := strings.Join(d.MissingVariables(), "\n")
	for _, want := range []string{"original.fill", "$kit:alias", "$kit:base:missing", "override.padding", "$missing.padding"} {
		if !strings.Contains(errors, want) {
			t.Fatalf("binding diagnostics lack %q: %s", want, errors)
		}
	}
	d.Variables["cycle"] = &ble.Variable{Type: "color", Value: "$cycle"}
	if _, err := d.Eval("$cycle", nil); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatal("cyclic aliases must report a failure")
	}
	input := map[string]any{"id": "$old", "ref": "$old", "theme": map[string]any{"mode": "$old"}, "fill": []any{map[string]any{"color": "$old"}}, "content": "Keep $old here", "descendants": map[string]any{"$old": map[string]any{"fill": "$old"}}}
	output := ble.MapVariableRefs(input, func(name string) string { return "new." + name }).(map[string]any)
	if output["id"] != "$old" || output["ref"] != "$old" || !reflect.DeepEqual(output["theme"], input["theme"]) || output["content"] != "Keep $old here" {
		t.Fatal("reference mapping rewrote an identifier, theme or substring")
	}
	if got := output["fill"].([]any)[0].(map[string]any)["color"]; got != "$new.old" || input["fill"].([]any)[0].(map[string]any)["color"] != "$old" {
		t.Fatal("nested exact reference was not mapped on an independent copy")
	}
	if output["descendants"].(map[string]any)["$old"].(map[string]any)["fill"] != "$new.old" {
		t.Fatal("descendant path keys must stay stable while their values are mapped")
	}
	a, tt := newChromeTesterFor(t, newCanvas(d), 1440, 900)
	if !tt.HasText(d.BindingErrors(a.cv.layout().Roots)[0]) {
		t.Fatal("missing binding context did not reach the existing status bar")
	}
}

func TestLibraryModeSpecificAliasesAndOpaqueComponentIDs(t *testing.T) {
	d, err := ble.Parse(strings.NewReader(`{"version":"1","themes":{"mode":["Cabinet","Console"]},"variables":{
		"console":{"type":"color","value":[{"value":"#FF0000","theme":{"mode":"Console"}}]},
		"tone":{"type":"color","value":[{"value":"#0000FF","theme":{"mode":"Cabinet"}},{"value":"$console","theme":{"mode":"Console"}}]}},
		"children":[{"id":"surface","type":"rectangle","fill":"$tone"}]}`), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"Cabinet", "Console"} {
		d.ThemeOverride = ble.Theme{"mode": mode}
		if errors := d.MissingVariables(); len(errors) != 0 {
			t.Fatalf("valid %s aliases reported missing: %v", mode, errors)
		}
	}
	d.Variables["tone"].Value = []any{map[string]any{"value": "$console"}, map[string]any{"value": "#0000FF", "theme": map[string]any{"mode": "Cabinet"}}}
	for _, mode := range []string{"Cabinet", "Console"} {
		d.ThemeOverride = ble.Theme{"mode": mode}
		if errors := d.MissingVariables(); len(errors) != 0 {
			t.Fatalf("shadowed %s fallback reported missing: %v", mode, errors)
		}
	}
	d = libraryResolutionFixture(t)
	kit := d.Library("kit")
	kit.AddChild(nil, ble.NewNode("$button", "rectangle", map[string]any{"reusable": true, "fill": "$accent"}))
	kit.FindLocal("nested").Set("ref", "$button")
	s := session.New(d)
	e := s.FindPath("original/nested")
	if e == nil || e.Node.Str("fill") != "$kit:accent" || e.Source.RefID() != "$button" {
		t.Fatal("component reference identifiers were rewritten as variable bindings")
	}
}

func TestLibraryReusableReferenceOrigins(t *testing.T) {
	for _, origin := range []string{"button", "base:inner"} {
		t.Run(origin, func(t *testing.T) {
			d := libraryResolutionFixture(t)
			kit := d.Library("kit")
			label := "own-label"
			if origin == "base:inner" {
				label = "label"
			}
			variant := ble.NewNode("variant", "ref", map[string]any{
				"ref": origin, "reusable": true, "fill": "$accent",
				"descendants": map[string]any{label: map[string]any{"content": "Variant", "fill": "$accent"}},
			})
			kit.AddChild(nil, variant)
			d.FindLocal("original").Set("ref", "kit:variant")
			d.FindLocal("override").Set("ref", "kit:variant")
			d.FindLocal("override").Set("descendants", map[string]any{label: map[string]any{"fill": "$accent"}})
			s := session.New(d)
			for path, want := range map[string]string{"original": "#00FF00", "original/" + label: "#00FF00", "override": "#FF0000", "override/" + label: "#FF0000"} {
				e := s.FindPath(path)
				if e == nil {
					t.Fatalf("missing reusable-ref artwork %s", path)
				}
				if got, _ := d.EvalStr(e.Node, "fill", s.Doc.ThemeAt(e)); got != want {
					t.Fatalf("%s.fill = %s, want %s", path, got, want)
				}
			}
			if e := s.FindPath("original"); e.Source != variant || e.Node.Type != "frame" || e.Ref != d.FindLocal("original") || e.Node.Reusable() {
				t.Fatal("variant source identity, outer instance ownership or pen.expanded type was lost")
			}
			if s.FindPath("original/"+label).Node.Str("content") != "Variant" {
				t.Fatal("variant's library-authored descendant override was lost")
			}
		})
	}
	for _, source := range []string{
		`{"version":"1","children":[{"id":"a","type":"ref","ref":"b","reusable":true},{"id":"b","type":"ref","ref":"a","reusable":true}]}`,
		`{"version":"1","children":[{"id":"a","type":"frame","reusable":true,"children":[{"id":"b","type":"ref","ref":"c","reusable":true}]},{"id":"c","type":"frame","reusable":true,"children":[{"id":"back","type":"ref","ref":"a"}]}]}`,
	} {
		if _, err := ble.Parse(strings.NewReader(source), ""); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Fatal("reusable reference cycles must be rejected before recursive expansion")
		}
	}
}

func TestLibraryReplacementReferenceCyclesRejected(t *testing.T) {
	for _, replacement := range []string{
		`{"type":"ref","id":"again","ref":"a"}`,
		`{"children":[{"type":"ref","id":"again","ref":"a"}]}`,
	} {
		source := `{"version":"1","children":[
			{"id":"a","type":"frame","reusable":true,"children":[{"id":"use-b","type":"ref","ref":"b","descendants":{"slot":` + replacement + `}}]},
			{"id":"b","type":"frame","reusable":true,"children":[{"id":"slot","type":"rectangle"}]}]}`
		if _, err := ble.Parse(strings.NewReader(source), ""); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Fatal("a ref in descendant or children replacement must participate in cycle validation")
		}
	}
}

func writeLibraryImage(t *testing.T, path string, col color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:i+4], []byte{col.R, col.G, col.B, col.A})
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLibraryImageOwnershipAndCache(t *testing.T) {
	d := libraryResolutionFixture(t)
	base := d.Library("kit").Library("base")
	kit := d.Library("kit")
	red, green, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}, color.RGBA{0, 0, 255, 255}
	for dir, col := range map[string]color.RGBA{d.Dir(): red, kit.Dir(): green, base.Dir(): blue} {
		writeLibraryImage(t, filepath.Join(dir, "image.png"), col)
	}
	kit.Variables["asset"] = &ble.Variable{Type: "string", Value: "$base:asset"}
	d.Variables["asset"] = &ble.Variable{Type: "string", Value: "image.png"}
	kit.Find("button").Set("fill", map[string]any{"type": "image", "url": "image.png"})
	for _, c := range slices.Clone(kit.Find("button").Children()) {
		c.Remove()
	}
	tokenImage := kit.Find("button").Clone()
	tokenImage.ID = "token-image"
	tokenImage.Set("fill", map[string]any{"type": "image", "url": "$asset"})
	kit.AddChild(nil, tokenImage)
	d.Children = nil
	for i, fill := range []any{nil, nil, map[string]any{"type": "image", "url": "$asset"}} {
		n := ble.NewNode(string(rune('a'+i)), "ref", map[string]any{"ref": "kit:button", "x": i * 40, "width": 32, "height": 32})
		if i == 1 {
			n.Set("ref", "kit:token-image")
		}
		if fill != nil {
			n.Set("fill", fill)
		}
		d.AddChild(nil, n)
	}
	before, _ := kit.Bytes()
	cache := render.NewImageCache()
	laid := d.Layout(nil)
	boxes, roots := laid.Boxes, laid.Roots
	tt := newTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, _ ui.Rect) { render.Draw(d, p, boxes, roots, nil, cache, 1) })
	}, 160, 50)
	for i, want := range []color.RGBA{green, blue, red} {
		if got := tt.Image().RGBAAt(i*40+16, 16); got != want {
			t.Fatalf("image %d pixel = %v, want %v", i, got, want)
		}
	}
	if missing := missingDependencies(d, roots, cache); len(missing) != 0 {
		t.Fatalf("valid derived image sources reported missing: %v", missing)
	}
	if after, _ := kit.Bytes(); !bytes.Equal(before, after) {
		t.Fatal("image resolution changed portable source URLs")
	}
	first := cache.Get(d, "image.png")
	second := cache.Get(kit, "image.png")
	if first == second || first == nil || second == nil {
		t.Fatal("one raw image filename collided across source directories")
	}
	// A relative document directory must be resolved once, not twice.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(wd, d.Dir())
	if err != nil {
		t.Fatal(err)
	}
	d.SetDir(rel)
	path, err := d.ImageURI("$asset", nil)
	if err != nil || !filepath.IsAbs(path) || cache.Get(d, path) != first {
		t.Fatalf("relative document directory was rebased twice: %s, %v", path, err)
	}
	derived := maps.Collect(roots[0].Node.Props())
	relativeDestination, err := filepath.Rel(wd, base.Dir())
	if err != nil {
		t.Fatal(err)
	}
	rebased := ble.RebaseImageURLs(derived, kit.Dir(), relativeDestination).(map[string]any)
	uri := rebased["fill"].(map[string]any)["url"].(string)
	if filepath.IsAbs(uri) || filepath.Clean(filepath.Join(base.Dir(), uri)) != filepath.Join(kit.Dir(), "image.png") {
		t.Fatalf("detached image did not become portable to destination: %s", uri)
	}
	if output := os.Getenv("BLUELINE_LIBRARY_ARTIFACT_DIR"); output != "" {
		if err := os.MkdirAll(output, 0o755); err != nil { //nolint:gosec // G703: artifact dir under t.TempDir()
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(output, "imported-image-owners.png")) //nolint:gosec // G703: artifact file under t.TempDir()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLibraryComponentClickDragAndModePicker(t *testing.T) {
	a, tt := newChromeTesterFor(t, newCanvas(libraryResolutionFixture(t)), 1440, 900)
	a.cv.Doc.Library("kit").Find("button").Set("layout", "vertical")
	a.cv.Doc.Library("kit").Library("base").Find("inner").Set("width", 100)
	a.cv.Doc.Children = nil
	a.cv.InvalidateLayout()
	if err := tt.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	reveal := func(label string) {
		t.Helper()
		for range 12 {
			viewport, ok := tt.Find("Assets and layers")
			if !ok {
				t.Fatal("missing Assets scroll area")
			}
			if target, ok := tt.Find(label); ok && target.W > 0 && target.H > 0 && target.Y >= viewport.Y && target.Y+target.H <= viewport.Y+viewport.H {
				return
			}
			tt.Scroll(pt(viewport.X+viewport.W/2, viewport.Y+viewport.H/2), 0, 180)
		}
		t.Fatalf("%s is unreachable in Assets after scrolling", label)
	}
	label := "Nested library button"
	reveal(label)
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	button, ok := tt.Find(label)
	if !ok {
		t.Fatal("imported component disappeared after click")
	}
	canvas, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("missing canvas")
	}
	tt.Press(pt(button.X+button.W/2, button.Y+button.H/2), 0)
	tt.MoveTo(pt(canvas.X+380, canvas.Y+260))
	tt.Release(pt(canvas.X+380, canvas.Y+260))
	if children := a.cv.Doc.Children; len(children) != 2 || children[0].RefID() != "kit:button" || children[1].RefID() != children[0].RefID() {
		t.Fatalf("click and drag must store the same qualified ref: %v", children)
	}
	var before map[string][]string
	for k, v := range a.cv.Doc.Themes {
		if before == nil {
			before = map[string][]string{}
		}
		before[k] = slices.Clone(v)
	}
	// With nothing selected, Properties changes the whole design's theme.
	a.cv.Sel = nil
	settle(tt)
	if err := tt.Click("Theme mode: Cabinet"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Console"); err != nil {
		t.Fatal(err)
	}
	if a.cv.Doc.ThemeOverride["mode"] != "Console" || !reflect.DeepEqual(before, a.cv.Doc.Themes) {
		t.Fatal("attached library mode did not apply or changed canvas definitions")
	}
	saveSystemUIArtifact(t, tt, "imported-click-drag-console.png")
}

// A library component that refers to a sibling component without an alias
// resolves it in its own library, not in the host document.
func TestLibraryNestedSiblingRefResolvesInLibrary(t *testing.T) {
	d := libraryResolutionFixture(t)
	kit := d.Library("kit")
	kit.AddChild(nil, ble.NewNode("card", "frame", map[string]any{"reusable": true, "width": 200.0, "height": 100.0}))
	kit.AddChild(kit.FindLocal("card"), ble.NewNode("inside", "ref", map[string]any{"ref": "button"}))
	d.AddChild(nil, ble.NewNode("host-button", "frame", map[string]any{"reusable": true, "width": 1.0, "height": 1.0, "fill": "#123456"}))
	d.FindLocal("original").Set("ref", "kit:card")
	s := session.New(d)
	e := s.FindPath("original/inside/own-label")
	if e == nil {
		t.Fatal("sibling library component did not expand inside the library instance")
	}
	if got, _ := d.EvalStr(e.Node, "fill", s.Doc.ThemeAt(e)); got != "#00FF00" {
		t.Fatalf("nested label fill = %q, want the library accent", got)
	}
}
