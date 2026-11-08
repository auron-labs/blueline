package editor

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"reflect"
	"testing"

	"encoding/json"
	"github.com/egoist/mygo/ui"
	"image/png"
	"path/filepath"
	"penpoc/internal/pen"
)

func catalogueFixture(t *testing.T) *pen.Document {
	t.Helper()
	d := pen.NewDesignSystem("Romlin")
	d.DesignSystem().Overview = "Keep the interface neutral so game artwork supplies the color. Use lavender for the main action."
	d.Themes = map[string][]string{"mode": {"Cabinet", "Console"}}
	d.Variables = map[string]*pen.Variable{
		"palette.accent":       {Type: "color", Value: "#B5A8DC"},
		"color.action.primary": {Type: "color", Value: "$palette.accent"},
		"color.surface.page":   {Type: "color", Value: []any{map[string]any{"value": "#1F1C24", "theme": map[string]any{"mode": "Cabinet"}}, map[string]any{"value": "#E5E2EA", "theme": map[string]any{"mode": "Console"}}}},
		"color.ink":            {Type: "color", Value: []any{map[string]any{"value": "#F4F0FA", "theme": map[string]any{"mode": "Cabinet"}}, map[string]any{"value": "#24202C", "theme": map[string]any{"mode": "Console"}}}},
		"space.md":             {Type: "number", Value: json.Number("16")},
		"radius.md":            {Type: "number", Value: json.Number("8")},
	}
	if err := d.AddCatalogueTextStyle("body"); err != nil {
		t.Fatal(err)
	}
	d.Variables["type.body.color"].Value = "$color.ink"
	d.DesignSystem().Tokens["color.action.primary"] = pen.TokenMetadata{Group: "Actions", Description: "Use for the main action."}
	d.DesignSystem().Tokens["color.surface.page"] = pen.TokenMetadata{Group: "Surface", Description: "Default page background."}
	d.DesignSystem().Tokens["color.ink"] = pen.TokenMetadata{Group: "Text", Description: "Readable interface copy."}
	d.DesignSystem().Tokens["space.md"] = pen.TokenMetadata{Group: "Spacing", Unit: "px", DTCGType: "dimension"}
	d.DesignSystem().Tokens["radius.md"] = pen.TokenMetadata{Group: "Shape", Unit: "px", DTCGType: "dimension"}
	label := &pen.Node{ID: "button-label", Type: "text", Props: map[string]any{"content": "Play", "width": "fit_content", "height": "fit_content", "fontFamily": "$type.body.family", "fontSize": "$type.body.size", "fontWeight": "$type.body.weight", "fill": "#24202C"}}
	d.AddChild(nil, &pen.Node{ID: "button-primary", Type: "frame", Props: map[string]any{"name": "Button / Primary", "reusable": true, "width": 144., "height": 44., "fill": "$color.action.primary", "cornerRadius": "$radius.md", "layout": "horizontal", "alignItems": "center", "justifyContent": "center"}, Children: []*pen.Node{label}})
	d.DesignSystem().Components = map[string]pen.ComponentMetadata{"button-primary": {Group: "Actions", Description: "Use once per focused task."}}
	return d
}

func newCatalogueTester(t *testing.T, d *pen.Document, width, height int) (*editorApp, *ui.Tester) {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "dark"
	a := &editorApp{sess: newSession(d)}
	a.sess.refresh()
	return a, ui.NewTester(a.view, width, height)
}

func replaceCatalogueInput(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type(value)
}

func TestCatalogueModeCellsAndCopiedConstraints(t *testing.T) {
	d := catalogueFixture(t)
	d.Themes["density"] = []string{"Comfortable", "Compact"}
	d.Variables["space.md"].Value = []any{map[string]any{"value": json.Number("16")}, map[string]any{"value": json.Number("8"), "theme": map[string]any{"density": "Compact"}}}
	if err := d.SetVariableThemeValue("space.md", pen.Theme{"mode": "Console", "density": "Compact"}, 12.); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, density string
		want          float64
	}{{"Cabinet", "Comfortable", 16}, {"Cabinet", "Compact", 8}, {"Console", "Comfortable", 16}, {"Console", "Compact", 12}} {
		value, err := d.Eval("$space.md", pen.Theme{"mode": tc.mode, "density": tc.density})
		got, _ := pen.Number(value)
		if err != nil || got != tc.want {
			t.Fatalf("%+v = %v, %v", tc, value, err)
		}
	}
	if err := d.CopyThemeMode("mode", "Console", "Handheld"); err != nil {
		t.Fatal(err)
	}
	for _, density := range d.Themes["density"] {
		want, _ := d.VariableValue("space.md", pen.Theme{"mode": "Console", "density": density})
		got, _ := d.VariableValue("space.md", pen.Theme{"mode": "Handheld", "density": density})
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("copy %s: %v != %v", density, got, want)
		}
	}
	if value, _ := d.VariableValue("color.action.primary", pen.Theme{"mode": "Handheld"}); value != "$palette.accent" {
		t.Fatalf("copy flattened alias: %v", value)
	}
	ws := pen.NewWorkspace(d)
	before, _ := d.Bytes()
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if err := ws.Edit("invalid", func(d *pen.Document) error {
			return d.SetVariableThemeValue("space.md", pen.Theme{"mode": "Cabinet"}, value)
		}); err == nil {
			t.Fatal("accepted nonfinite")
		}
	}
	after, _ := d.Bytes()
	if !bytes.Equal(before, after) || ws.UndoLabel() != "" {
		t.Fatal("rejected value changed bytes/history")
	}
}

func TestCatalogueEmptyManualAuthoring(t *testing.T) {
	a, tt := newCatalogueTester(t, pen.NewDesignSystem("Untitled system"), 1440, 900)
	replaceCatalogueInput(t, tt, "System title", "Handmade")
	replaceCatalogueInput(t, tt, "Brand guidance", "Make the important action clear.")
	if a.sess.doc.DesignSystem().Title != "Handmade" || a.sess.doc.DesignSystem().Overview != "Make the important action clear." {
		t.Fatalf("overview inputs did not persist: title=%q overview=%q", a.sess.doc.DesignSystem().Title, a.sess.doc.DesignSystem().Overview)
	}
	replaceCatalogueInput(t, tt, "New mode name", "Light")
	if err := tt.Click("Add mode"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.sess.doc.Themes["mode"], []string{"Light"}) {
		t.Fatal(a.sess.doc.Themes)
	}
	if err := tt.Click("Colors"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Add token"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Rename token color", "color.brand")
	tt.Key(0, ui.KeyEnter)
	if a.sess.doc.Variables["color.brand"] == nil {
		t.Fatal("rename input did not create intended token name")
	}
	replaceCatalogueInput(t, tt, "Value color.brand mode=Light", "#8844CC")
	if got, _ := a.sess.doc.Eval("$color.brand", pen.Theme{"mode": "Light"}); got != "#8844CC" {
		t.Fatal(got)
	}
	if err := tt.Click("Notes color.brand"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Group color.brand", "Brand")
	replaceCatalogueInput(t, tt, "Usage notes color.brand", "Reserved for the primary action.")
	if a.sess.doc.DesignSystem().Tokens["color.brand"].Group != "Brand" {
		t.Fatal("group edit failed")
	}
	if err := tt.Click("Typography"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Add text style"); err != nil {
		t.Fatal(err)
	}
	style := a.sess.doc.DesignSystem().TextStyles["body"]
	if len(style.Properties) != 6 {
		t.Fatal(style)
	}
	replaceCatalogueInput(t, tt, "Value type.body.size mode=Light", "22")
	if got, _ := a.sess.doc.Eval(style.Properties["fontSize"], pen.Theme{"mode": "Light"}); got != 22. {
		t.Fatalf("style token not edited: %v", got)
	}
	if a.sess.doc.DesignSystem().Tokens["type.body.size"].Unit != "px" {
		t.Fatal("missing style dimension hint")
	}
	if err := tt.Click("Agent"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Design with your agent") {
		t.Fatal("Agent unavailable")
	}
}

func TestCatalogueInlineStateSearchAndUndo(t *testing.T) {
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	if err := tt.Click("Colors"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Value color.action.primary mode=Console", "#8844CC")
	if got, _ := a.sess.doc.Eval("$color.action.primary", pen.Theme{"mode": "Cabinet"}); got != "#B5A8DC" {
		t.Fatalf("other mode overwritten: %v", got)
	}
	if err := tt.Click("Preview mode"); err != nil {
		t.Fatal(err)
	}
	// The open popup highlights the current mode, Cabinet; Down moves to Console.
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.catalogue.preview["mode"] != "Console" || len(a.sess.doc.ThemeOverride) != 0 {
		t.Fatal("preview selection leaked")
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if a.catalogue.preview["mode"] != "Console" {
		t.Fatal("undo switched preview")
	}
	if got, _ := a.sess.doc.Eval("$color.action.primary", pen.Theme{"mode": "Console"}); got != "#B5A8DC" {
		t.Fatal(got)
	}
	replaceCatalogueInput(t, tt, "Search design system", "focused task")
	if _, ok := tt.Find("Component preview button-primary"); !ok {
		t.Fatal("search did not find component usage notes")
	}
	replaceCatalogueInput(t, tt, "Search design system", "Actions")
	if _, ok := tt.Find("Value color.action.primary mode=Console"); !ok {
		t.Fatal("search did not find token group")
	}
	if err := tt.Click("Spacing and shape"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Value radius.md mode=Console", "-")
	tt.Frame()
	key := "token-value-radius.md/mode=Console"
	if a.catalogue.fields[key].value != "-" {
		t.Fatal("partial draft was discarded")
	}
	if got, _ := a.sess.doc.Eval("$radius.md", pen.Theme{"mode": "Console"}); tokenString(got) != "8" {
		t.Fatal("invalid draft changed value")
	}
	replaceCatalogueInput(t, tt, "Value radius.md mode=Console", "NaN")
	if got, _ := a.sess.doc.Eval("$radius.md", pen.Theme{"mode": "Console"}); tokenString(got) != "8" {
		t.Fatal("nonfinite input changed value")
	}
	if err := tt.Click("Components"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Edit source button-primary"); err != nil {
		t.Fatal(err)
	}
	if a.catalogue.view != 1 || !reflect.DeepEqual(a.sess.sel, []string{"button-primary"}) {
		t.Fatalf("source navigation = view %d selection %v", a.catalogue.view, a.sess.sel)
	}
}

func TestCataloguePreviewIsIsolatedAndMatchesCanvas(t *testing.T) {
	d := catalogueFixture(t)
	d.ThemeOverride = pen.Theme{"mode": "Cabinet"}
	a := &editorApp{sess: newSession(d)}
	a.sess.refresh()
	a.sess.sel = []string{"button-primary"}
	before, _ := d.Bytes()
	roots, boxes := a.sess.roots, a.sess.boxes
	history := a.sess.ws.UndoLabel()
	theme := pen.Theme{"mode": "Console"}
	node := &pen.Node{Type: "ref", Props: map[string]any{"ref": "button-primary", "x": 0., "y": 0.}}
	preview := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { a.drawCataloguePreview(p, r, node, theme) })
	}, 240, 160)
	canvasDoc := d.Clone()
	canvasDoc.ThemeOverride = theme
	canvasDoc.Children = append(canvasDoc.Children, &pen.Node{ID: "canvas-instance", Type: "ref", Props: map[string]any{"ref": "button-primary", "x": 48., "y": 58.}})
	canvas := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, a.previewSurface(canvasDoc, node, theme), 6)
			measurer := canvasMeasurer{p}
			layout, forest := canvasDoc.Layout(measurer)
			renderDocument(canvasDoc, p, layout, forest[len(forest)-1:], measurer, a.sess.images, 1)
		})
	}, 240, 160)
	if !bytes.Equal(preview.Image().Pix, canvas.Image().Pix) {
		t.Fatal("native preview differs from same-mode canvas instance")
	}
	after, _ := d.Bytes()
	if !bytes.Equal(before, after) || a.sess.ws.UndoLabel() != history || !reflect.DeepEqual(a.sess.sel, []string{"button-primary"}) || d.ThemeOverride["mode"] != "Cabinet" || !reflect.DeepEqual(roots, a.sess.roots) || !reflect.DeepEqual(boxes, a.sess.boxes) {
		t.Fatal("preview mutated workspace/session")
	}
}

func TestCatalogueRenderedArtifacts(t *testing.T) {
	dir := os.Getenv("PENPOC_CATALOGUE_ARTIFACT_DIR")
	if dir == "" {
		t.Skip("set PENPOC_CATALOGUE_ARTIFACT_DIR to capture catalogue")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	save := func(name string) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	for _, appearance := range []string{"dark", "light"} {
		appPrefs.Appearance = appearance
		for _, section := range catalogueSections {
			a.catalogue.section = section
			tt.Frame()
			save("catalogue-" + section + "-" + appearance)
		}
	}
	appPrefs.Appearance = "dark"
	a.catalogue.preview = pen.Theme{"mode": "Console"}
	a.catalogue.section = "Components"
	tt.Frame()
	save("catalogue-components-console")
	a.editComponentSource("button-primary")
	a.sess.doc.ThemeOverride = pen.Theme{"mode": "Console"}
	tt.Frame()
	save("catalogue-source-console")
	a.catalogue.view = 0
	a.catalogue.section = "Colors"
	tt.SetSize(960, 620)
	save("catalogue-colors-minimum")
	a.catalogue.section = "Overview"
	tt.Frame()
	save("catalogue-overview-minimum")
}

func TestCatalogueSequentialDraftsAndGroupFocus(t *testing.T) {
	d := pen.NewDesignSystem("Drafts")
	d.Themes = map[string][]string{"mode": {"Light", "Dark"}}
	d.Variables = map[string]*pen.Variable{"space.md": {Type: "number", Value: json.Number("8")}}
	d.DesignSystem().Tokens = map[string]pen.TokenMetadata{"space.md": {Group: "Old"}}
	a, tt := newCatalogueTester(t, d, 1440, 1000)
	if err := tt.Click("Spacing and shape"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Value space.md mode=Light", "1")
	tt.Type(".")
	tt.Frame()
	key := "token-value-space.md/mode=Light"
	if a.catalogue.fields[key].value != "1." {
		t.Fatal("decimal draft lost")
	}
	tt.Type("5")
	if got, _ := d.Eval("$space.md", pen.Theme{"mode": "Light"}); got != 1.5 {
		t.Fatal(got)
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Eval("$space.md", pen.Theme{"mode": "Light"}); tokenString(got) != "8" {
		t.Fatalf("typing did not coalesce: %v", got)
	}
	if err := tt.Click("Notes space.md"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Group space.md", "B")
	for _, letter := range []string{"r", "a", "n", "d"} {
		tt.Type(letter)
	}
	if d.DesignSystem().Tokens["space.md"].Group != "Brand" || !tt.Focused("Group space.md") {
		t.Fatal("changing groups lost field identity/focus")
	}
	if err := tt.Click("Overview"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "New mode axis", "")
	if a.catalogue.newAxis != "" {
		t.Fatal("cannot clear new axis")
	}
}

func TestCatalogueModeAuthoringDefaultsAndLegacyVariables(t *testing.T) {
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	if err := tt.Click("Copy mode"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Console"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "New mode name", "Handheld")
	if err := tt.Click("Add mode"); err != nil {
		t.Fatal(err)
	}
	if a.catalogue.preview["mode"] != "Handheld" {
		t.Fatal("new preview mode not selected")
	}
	if err := tt.Click("Set default mode"); err != nil {
		t.Fatal(err)
	}
	if a.sess.doc.Themes["mode"][0] != "Handheld" {
		t.Fatal("default did not change axis order")
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if a.sess.doc.Themes["mode"][0] != "Cabinet" || a.catalogue.preview["mode"] != "Handheld" {
		t.Fatal("default undo changed preview")
	}
	for _, name := range []string{"color.ink", "color.surface.page"} {
		source, _ := a.sess.doc.Eval("$"+name, pen.Theme{"mode": "Console"})
		copied, _ := a.sess.doc.Eval("$"+name, pen.Theme{"mode": "Handheld"})
		if !reflect.DeepEqual(source, copied) {
			t.Fatal("new mode values differ")
		}
	}
	d := pen.NewDocument()
	d.Themes = map[string][]string{"mode": {"A", "B"}}
	d.Variables = map[string]*pen.Variable{"gap": {Type: "number", Value: []any{map[string]any{"value": json.Number("12"), "theme": map[string]any{"mode": "A"}}, map[string]any{"value": json.Number("20"), "theme": map[string]any{"mode": "B"}}}}}
	legacy := &editorApp{sess: newSession(d)}
	legacy.sess.refresh()
	lt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); ui.Column(c).Fill().Children(func() { legacy.variables(c) }) }, 300, 900)
	replaceCatalogueInput(t, lt, "Value gap mode=A", "14")
	if got, _ := d.Eval("$gap", pen.Theme{"mode": "B"}); tokenString(got) != "20" {
		t.Fatal("Assets value edit destroyed other mode")
	}
	replaceCatalogueInput(t, lt, "Rename token gap", "space.gap")
	lt.Key(0, ui.KeyEnter)
	if d.Variables["space.gap"] == nil {
		t.Fatal("Assets name editing failed")
	}
}

func TestCatalogueEditSourceSelectsSerializedDefinition(t *testing.T) {
	d := catalogueFixture(t)
	d.AddChild(nil, &pen.Node{ID: "panel", Type: "frame", Props: map[string]any{"reusable": true, "width": 300., "height": 100.}, Children: []*pen.Node{{ID: "nested-button", Type: "ref", Props: map[string]any{"ref": "button-primary"}}}})
	d.AddChild(nil, &pen.Node{ID: "button-variant", Type: "ref", Props: map[string]any{"ref": "button-primary", "reusable": true}})
	a := &editorApp{sess: newSession(d)}
	for range 20 {
		a.editComponentSource("button-primary")
		if !reflect.DeepEqual(a.sess.sel, []string{"button-primary"}) {
			t.Fatal("selected nested use instead of definition", a.sess.sel)
		}
	}
	a.editComponentSource("button-variant")
	if !reflect.DeepEqual(a.sess.sel, []string{"button-variant"}) {
		t.Fatal("reference-based definition not selected", a.sess.sel)
	}
}

func TestCatalogueNotesRevealedFromScrolledRows(t *testing.T) {
	d := pen.NewDesignSystem("Notes")
	d.Variables = map[string]*pen.Variable{}
	d.DesignSystem().Tokens = map[string]pen.TokenMetadata{}
	for i := range 20 {
		name := fmt.Sprintf("color.%02d", i)
		d.Variables[name] = &pen.Variable{Type: "color", Value: "#8844CC"}
		d.DesignSystem().Tokens[name] = pen.TokenMetadata{Group: "Brand"}
	}
	a, tt := newCatalogueTester(t, d, 1440, 900)
	a.catalogue.section = "Colors"
	tt.Frame()
	tt.Scroll(1000, 650, 0, 600)
	for i := 3; i < 20; i++ {
		name := fmt.Sprintf("color.%02d", i)
		row, ok := tt.Find("Notes " + name)
		if !ok || row.H == 0 || row.Y < 300 || row.Y+row.H > 800 {
			continue
		}
		if err := tt.Click("Notes " + name); err != nil {
			t.Fatal(err)
		}
		field, ok := tt.Find("Group " + name)
		if !ok || field.H == 0 || field.Y < 218 || field.Y+field.H > 872 || !tt.Focused("Group "+name) {
			t.Fatalf("notes editor not revealed/focused: %+v", field)
		}
		return
	}
	t.Fatal("test did not find a scrolled token row")
}

func TestCatalogueColorEditsRefreshAllNativePreviews(t *testing.T) {
	d := catalogueFixture(t)
	d.Variables["type.body.color"].Value = "$color.action.primary"
	a, tt := newCatalogueTester(t, d, 1440, 900)
	targets := []struct{ section, label string }{{"Typography", "Text specimen body"}, {"Components", "Component preview button-primary"}}
	pixels := func(label string) []byte {
		t.Helper()
		bounds, ok := tt.Find(label)
		if !ok {
			t.Fatal("missing preview", label)
		}
		var result []byte
		rendered := tt.Image()
		for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
			for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
				pixel := rendered.RGBAAt(x, y)
				result = append(result, pixel.R, pixel.G, pixel.B, pixel.A)
			}
		}
		return result
	}
	before := map[string][]byte{}
	for _, target := range targets {
		if err := tt.Click(target.section); err != nil {
			t.Fatal(err)
		}
		before[target.label] = pixels(target.label)
	}
	if err := tt.Click("Colors"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Value color.action.primary mode=Cabinet", "#8844CC")
	if value, err := d.Eval("$type.body.color", pen.Theme{"mode": "Cabinet"}); err != nil || value != "#8844CC" {
		t.Fatal(value, err)
	}
	for _, target := range targets {
		if err := tt.Click(target.section); err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(before[target.label], pixels(target.label)) {
			t.Fatal("color edit did not reach", target.label)
		}
	}
	if a.sess.doc.ThemeOverride != nil {
		t.Fatal("preview mode leaked into canvas")
	}
}

func TestCatalogueInitialChoicesAndNoopHistory(t *testing.T) {
	a := &editorApp{sess: newSession(pen.NewDesignSystem("Original")), catalogue: catalogueState{surface: "Light", newStyle: "caption"}}
	ui.NewTester(a.view, 960, 620)
	if a.catalogue.surface != "Light" || a.catalogue.newStyle != "caption" {
		t.Fatal("initialization overwrote explicit choices")
	}
	if err := a.catalogueEdit("Edit title", "title", func(d *pen.Document) error { d.DesignSystem().Title = "Draft"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.catalogueEdit("Unchanged title", "title", func(d *pen.Document) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.sess.ws.EditSimple("Separate action", func(d *pen.Document) { d.DesignSystem().Overview = "Guidance" }); err != nil {
		t.Fatal(err)
	}
	if !a.sess.ws.Undo() || a.sess.doc.DesignSystem().Title != "Draft" || a.sess.doc.DesignSystem().Overview != "" {
		t.Fatal("no-op inline edit leaked coalescing into a separate action")
	}
}
