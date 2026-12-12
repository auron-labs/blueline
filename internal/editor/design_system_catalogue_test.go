package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"bytes"
	"encoding/json"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func catalogueFixture(t *testing.T) *ble.Document {
	t.Helper()
	d := ble.NewDesignSystem("Romlin")
	d.DesignSystem().Overview = "Keep the interface neutral so game artwork supplies the color. Use lavender for the main action."
	d.Themes = map[string][]string{"mode": {"Cabinet", "Console"}}
	d.Variables = map[string]*ble.Variable{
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
	d.DesignSystem().Tokens["color.action.primary"] = ble.TokenMetadata{Group: "Actions", Description: "Use for the main action."}
	d.DesignSystem().Tokens["color.surface.page"] = ble.TokenMetadata{Group: "Surface", Description: "Default page background."}
	d.DesignSystem().Tokens["color.ink"] = ble.TokenMetadata{Group: "Text", Description: "Readable interface copy."}
	d.DesignSystem().Tokens["space.md"] = ble.TokenMetadata{Group: "Spacing", Unit: "px", DTCGType: "dimension"}
	d.DesignSystem().Tokens["radius.md"] = ble.TokenMetadata{Group: "Shape", Unit: "px", DTCGType: "dimension"}
	label := ble.NewNode("button-label", "text", map[string]any{"content": "Play", "width": "fit_content", "height": "fit_content", "fontFamily": "$type.body.family", "fontSize": "$type.body.size", "fontWeight": "$type.body.weight", "fill": "#24202C"})
	button := ble.NewNode("button-primary", "frame", map[string]any{"name": "Button / Primary", "reusable": true, "width": 144., "height": 44., "fill": "$color.action.primary", "cornerRadius": "$radius.md", "layout": "horizontal", "alignItems": "center", "justifyContent": "center"})
	button.AppendChild(label)
	d.AddChild(nil, button)
	d.DesignSystem().Components = map[string]ble.ComponentMetadata{"button-primary": {Group: "Actions", Description: "Use once per focused task."}}
	return d
}

func newCatalogueTester(t *testing.T, d *ble.Document, width, height int) (*editorApp, *ui.Tester) {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "dark"
	a := &editorApp{cv: newCanvas(d)}
	a.cv.InvalidateLayout()
	return a, newTester(a.view, float32(width), float32(height))
}

func replaceCatalogueInput(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(value)
}

func TestCatalogueModeCellsAndCopiedConstraints(t *testing.T) {
	d := catalogueFixture(t)
	d.Themes["density"] = []string{"Comfortable", "Compact"}
	d.Variables["space.md"].Value = []any{map[string]any{"value": json.Number("16")}, map[string]any{"value": json.Number("8"), "theme": map[string]any{"density": "Compact"}}}
	if err := d.SetVariableThemeValue("space.md", ble.Theme{"mode": "Console", "density": "Compact"}, 12.); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, density string
		want          float64
	}{{"Cabinet", "Comfortable", 16}, {"Cabinet", "Compact", 8}, {"Console", "Comfortable", 16}, {"Console", "Compact", 12}} {
		value, err := d.Eval("$space.md", ble.Theme{"mode": tc.mode, "density": tc.density})
		got, _ := ble.Number(value)
		if err != nil || got != tc.want {
			t.Fatalf("%+v = %v, %v", tc, value, err)
		}
	}
	if err := d.CopyThemeMode("mode", "Console", "Handheld"); err != nil {
		t.Fatal(err)
	}
	for _, density := range d.Themes["density"] {
		want, _ := d.VariableValue("space.md", ble.Theme{"mode": "Console", "density": density})
		got, _ := d.VariableValue("space.md", ble.Theme{"mode": "Handheld", "density": density})
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("copy %s: %v != %v", density, got, want)
		}
	}
	if value, _ := d.VariableValue("color.action.primary", ble.Theme{"mode": "Handheld"}); value != "$palette.accent" {
		t.Fatalf("copy flattened alias: %v", value)
	}
	ws := ble.NewWorkspace(d)
	before, _ := d.Bytes()
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if err := ws.Edit("invalid", func(d *ble.Document) error {
			return d.SetVariableThemeValue("space.md", ble.Theme{"mode": "Cabinet"}, value)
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
	a, tt := newCatalogueTester(t, ble.NewDesignSystem("Untitled system"), 1440, 900)
	replaceCatalogueInput(t, tt, "System title", "Handmade")
	if err := tt.Click("Edit guidance"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Brand guidance", "Make the important action clear.")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if a.cv.Doc.DesignSystem().Title != "Handmade" || a.cv.Doc.DesignSystem().Overview != "Make the important action clear." {
		t.Fatalf("overview inputs did not persist: title=%q overview=%q", a.cv.Doc.DesignSystem().Title, a.cv.Doc.DesignSystem().Overview)
	}
	if err := tt.Click("Add mode"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "New mode name", "Light")
	if err := tt.Click("Add mode"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.cv.Doc.Themes["mode"], []string{"Light"}) {
		t.Fatal(a.cv.Doc.Themes)
	}
	if err := tt.Click("Colours"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("New colour"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("color.brand")
	tt.Key(0, ui.KeyEnter)
	if a.cv.Doc.Variables["color.brand"] == nil {
		t.Fatal("the named colour was not added")
	}
	replaceCatalogueInput(t, tt, "Value color.brand mode=Light", "#8844CC")
	if got, _ := a.cv.Doc.Eval("$color.brand", ble.Theme{"mode": "Light"}); got != "#8844CC" {
		t.Fatal(got)
	}
	if err := tt.Click("Value color.brand mode=Light colour"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Green"); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.cv.Doc.Eval("$color.brand", ble.Theme{"mode": "Light"}); got != "#22C55E" {
		t.Fatalf("picked colour = %v", got)
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("Group color.brand"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("New group…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Brand")
	tt.Key(0, ui.KeyEnter)
	replaceCatalogueInput(t, tt, "Usage notes color.brand", "Reserved for the primary action.")
	if m := a.cv.Doc.DesignSystem().Tokens["color.brand"]; m.Group != "Brand" || m.Description != "Reserved for the primary action." {
		t.Fatal("group or notes edit failed", m)
	}
	if err := tt.Click("Typography"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("New text style"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("body")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	style := a.cv.Doc.DesignSystem().TextStyles["body"]
	if len(style.Properties) != 6 {
		t.Fatal(style)
	}
	replaceCatalogueInput(t, tt, "Font size body", "22")
	if got, _ := a.cv.Doc.Eval(style.Properties["fontSize"], ble.Theme{"mode": "Light"}); got != 22. {
		t.Fatalf("style token not edited: %v", got)
	}
	if a.cv.Doc.DesignSystem().Tokens["type.body.size"].Unit != "px" {
		t.Fatal("missing style dimension hint")
	}
	if err := tt.Click("Toggle agent"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Message to agent"); !ok {
		t.Fatal("Agent unavailable")
	}
}

func TestCatalogueInlineStateSearchAndUndo(t *testing.T) {
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	if err := tt.Click("Colours"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("$color.ink"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Value color.ink mode=Console", "#8844CC")
	if got, _ := a.cv.Doc.Eval("$color.ink", ble.Theme{"mode": "Cabinet"}); got != "#F4F0FA" {
		t.Fatalf("other mode overwritten: %v", got)
	}
	if err := tt.Click("Components"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Preview mode"); err != nil {
		t.Fatal(err)
	}
	// The open popup highlights the current mode, Cabinet; Down moves to Console.
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.catalogue.preview["mode"] != "Console" || len(a.cv.Doc.ThemeOverride) != 0 {
		t.Fatal("preview selection leaked")
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if a.catalogue.preview["mode"] != "Console" {
		t.Fatal("undo switched preview")
	}
	if got, _ := a.cv.Doc.Eval("$color.ink", ble.Theme{"mode": "Console"}); got != "#24202C" {
		t.Fatal(got)
	}
	if err := tt.Click("Spacing and shape"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("$radius.md"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Value radius.md", "-")
	settle(tt)
	key := "token-value-radius.md"
	if a.catalogue.fields[key].value != "-" {
		t.Fatal("partial draft was discarded")
	}
	if got, _ := a.cv.Doc.Eval("$radius.md", ble.Theme{"mode": "Console"}); tokenString(got) != "8" {
		t.Fatal("invalid draft changed value")
	}
	replaceCatalogueInput(t, tt, "Value radius.md", "NaN")
	if got, _ := a.cv.Doc.Eval("$radius.md", ble.Theme{"mode": "Console"}); tokenString(got) != "8" {
		t.Fatal("nonfinite input changed value")
	}
	if err := tt.Click("Components"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Select component button-primary"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Edit in Canvas"); err != nil {
		t.Fatal(err)
	}
	if a.catalogue.view != 1 || !reflect.DeepEqual(a.cv.Sel, []string{"button-primary"}) {
		t.Fatalf("source navigation = view %d selection %v", a.catalogue.view, a.cv.Sel)
	}
}

func TestCatalogueNewColourCopiesTheSelectedToken(t *testing.T) {
	d := catalogueFixture(t)
	a, tt := newCatalogueTester(t, d, 1440, 900)
	for _, label := range []string{"Colours", "$color.ink", "New colour"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	steps := a.cv.WS.UndoDepth()
	// The arrows stay in the field rather than moving between rows.
	for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown} {
		tt.Key(0, key)
		settle(tt)
		if !tt.Focused("New token name") {
			t.Fatal("an arrow key left the name field")
		}
	}
	// The name starts as the copied token's, up to its last dot.
	tt.Type("surface.page")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.cv.WS.UndoDepth() != steps || !tt.HasText("color.surface.page already exists") {
		t.Fatalf("a taken name was not refused: %v", tt.Texts())
	}
	replaceCatalogueInput(t, tt, "New token name", "color.ink-soft")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if d.Variables["color.ink-soft"] == nil || a.cv.WS.UndoDepth() != steps+1 {
		t.Fatal("the colour was not added in one step")
	}
	for _, mode := range d.Themes["mode"] {
		want, _ := d.VariableValue("color.ink", ble.Theme{"mode": mode})
		got, _ := d.VariableValue("color.ink-soft", ble.Theme{"mode": mode})
		if got != want {
			t.Fatalf("%s: %v, want %v", mode, got, want)
		}
	}
	if m := d.DesignSystem().Tokens["color.ink-soft"]; m.Group != "Text" || m.Description != "" {
		t.Fatalf("metadata %+v", m)
	}
	if a.catalogue.selected != (catalogueSelection{kindToken, "color.ink-soft"}) {
		t.Fatalf("selected %+v", a.catalogue.selected)
	}

	if err := tt.Click("New colour"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if _, ok := tt.Find("New token name"); ok || a.cv.WS.UndoDepth() != steps+1 || len(d.Variables) != 13 {
		t.Fatalf("escape did not drop the new colour: %d variables", len(d.Variables))
	}
}

func TestCatalogueDoubleClickRenamesInTheRow(t *testing.T) {
	d := catalogueFixture(t)
	_, tt := newCatalogueTester(t, d, 1440, 900)
	doubleClick := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %q; texts %v", label, tt.Texts())
		}
		tt.ClickCount(pt(r.X+20, r.Y+r.H/2), 1)
		tt.ClickCount(pt(r.X+20, r.Y+r.H/2), 2)
		settle(tt)
	}
	for _, rename := range []struct{ section, from, to string }{{"Colours", "color.ink", "color.text"}, {"Spacing and shape", "space.md", "space.medium"}, {"Spacing and shape", "radius.md", "radius.medium"}} {
		if err := tt.Click(rename.section); err != nil {
			t.Fatal(err)
		}
		doubleClick("$" + rename.from)
		if !tt.Focused("New name for " + rename.from) {
			t.Fatalf("%s: the name field did not take the focus", rename.from)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(rename.to)
		tt.Key(0, ui.KeyEnter)
		settle(tt)
		if d.Variables[rename.to] == nil || d.DesignSystem().Tokens[rename.from].RenamedTo != rename.to {
			t.Fatalf("%s was not renamed to %s", rename.from, rename.to)
		}
	}
}

func TestCatalogueGroupsFoldAndNewTokenOpensTheSelectedOne(t *testing.T) {
	d := catalogueFixture(t)
	_, tt := newCatalogueTester(t, d, 1440, 900)
	for _, label := range []string{"Spacing and shape", "$space.md", "Toggle group Spacing"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	if _, ok := tt.Find("$space.md"); ok {
		t.Fatal("the folded group still lists its tokens")
	}
	for _, label := range []string{"New token", "Number"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	tt.Type("lg")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	value, _ := d.Eval("$space.lg", nil)
	if m := d.DesignSystem().Tokens["space.lg"]; tokenString(value) != "16" || m.Group != "Spacing" || m.Unit != "px" {
		t.Fatalf("copied %v %+v", value, m)
	}
	if _, ok := tt.Find("$space.md"); !ok {
		t.Fatal("the group stayed folded")
	}
}

func TestCatalogueSearchSpansSectionsAndOpensThem(t *testing.T) {
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt)
	if !tt.Focused("Search design system") {
		t.Fatal("find did not focus the search")
	}
	// A token's group and a component's group, in two sections.
	tt.Type("actions")
	settle(tt)
	for _, result := range []string{"Show color.action.primary", "Show button-primary"} {
		if _, ok := tt.Find(result); !ok {
			t.Fatalf("missing %q in %v", result, tt.Texts())
		}
	}
	if _, ok := tt.Find("Show color.ink"); ok || !tt.HasText("2 matches") {
		t.Fatalf("unmatched items listed: %v", tt.Texts())
	}
	if err := tt.Click("Show button-primary"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if _, ok := tt.Find("Component preview button-primary"); !ok || a.catalogue.query != "" {
		t.Fatalf("result did not open its section: section %q, query %q", a.catalogue.section, a.catalogue.query)
	}

	// The chosen tab leaves the results too.
	replaceCatalogueInput(t, tt, "Search design system", "ink")
	if err := tt.Click("Components"); err != nil {
		t.Fatal(err)
	}
	if a.catalogue.query != "" {
		t.Fatalf("tab kept the search %q", a.catalogue.query)
	}

	replaceCatalogueInput(t, tt, "Search design system", "glow")
	if err := tt.Click("Clear search"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if _, ok := tt.Find("Component preview button-primary"); !ok || a.catalogue.query != "" {
		t.Fatalf("search not cleared: %q", a.catalogue.query)
	}
}

func TestCataloguePreviewIsIsolatedAndMatchesCanvas(t *testing.T) {
	d := catalogueFixture(t)
	d.ThemeOverride = ble.Theme{"mode": "Cabinet"}
	a := &editorApp{cv: newCanvas(d)}
	a.cv.InvalidateLayout()
	a.cv.Sel = []string{"button-primary"}
	before, _ := d.Bytes()
	roots, boxes := a.cv.layout().Roots, a.cv.layout().Boxes
	history := a.cv.WS.UndoLabel()
	theme := ble.Theme{"mode": "Console"}
	node := ble.NewNode("", "ref", map[string]any{"ref": "button-primary", "x": 0., "y": 0.})
	preview := newTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) { a.drawCataloguePreview(p, r, node, theme, fitArtwork) })
	}, 240, 160)
	canvasDoc := d.Clone()
	canvasDoc.ThemeOverride = theme
	canvasDoc.Children = append(canvasDoc.Children, ble.NewNode("canvas-instance", "ref", map[string]any{"ref": "button-primary", "x": 48., "y": 58.}))
	canvas := newTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, a.previewSurface(canvasDoc, node, theme), 6)
			measurer := render.Measurer{Painter: p}
			laid := canvasDoc.Layout(measurer)
			render.Draw(canvasDoc, p, laid.Boxes, laid.Roots[len(laid.Roots)-1:], measurer, a.cv.Images(), 1)
		})
	}, 240, 160)
	// Text drawn under the preview's transform is rasterised at its own
	// subpixel position, so glyph edges may differ by a few levels.
	const glyphEdgeTolerance = 6
	previewPix, canvasPix := preview.Image().Pix, canvas.Image().Pix
	for i := range previewPix {
		if diff := int(previewPix[i]) - int(canvasPix[i]); diff > glyphEdgeTolerance || diff < -glyphEdgeTolerance {
			t.Fatalf("native preview differs from same-mode canvas instance at byte %d: %d vs %d", i, previewPix[i], canvasPix[i])
		}
	}
	after, _ := d.Bytes()
	if !bytes.Equal(before, after) || a.cv.WS.UndoLabel() != history || !reflect.DeepEqual(a.cv.Sel, []string{"button-primary"}) || d.ThemeOverride["mode"] != "Cabinet" || !reflect.DeepEqual(roots, a.cv.layout().Roots) || !reflect.DeepEqual(boxes, a.cv.layout().Boxes) {
		t.Fatal("preview mutated workspace/session")
	}
}

func TestCatalogueRenderedArtifacts(t *testing.T) {
	dir := os.Getenv("BLUELINE_CATALOGUE_ARTIFACT_DIR")
	if dir == "" {
		t.Skip("set BLUELINE_CATALOGUE_ARTIFACT_DIR to capture catalogue")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G703: artifact dir comes from the test's own env var
		t.Fatal(err)
	}
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	save := func(name string) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name+".png")) //nolint:gosec // G703: test file under t.TempDir()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	for _, appearance := range []string{"dark", "light"} {
		appPrefs.Appearance = appearance
		for _, section := range catalogueSections {
			a.catalogue.section = section
			settle(tt)
			save("catalogue-" + section + "-" + appearance)
		}
	}
	appPrefs.Appearance = "dark"
	a.catalogue.preview = ble.Theme{"mode": "Console"}
	a.catalogue.section = "Components"
	settle(tt)
	save("catalogue-components-console")
	a.editComponentSource("button-primary")
	a.cv.Doc.ThemeOverride = ble.Theme{"mode": "Console"}
	settle(tt)
	save("catalogue-source-console")
	a.catalogue.view = 0
	a.catalogue.section = "Colours"
	tt.Resize(960, 620)
	save("catalogue-colors-minimum")
	a.catalogue.section = "Overview"
	settle(tt)
	save("catalogue-overview-minimum")
}

func TestCatalogueSequentialDraftsAndGroupFocus(t *testing.T) {
	d := ble.NewDesignSystem("Drafts")
	d.Themes = map[string][]string{"mode": {"Light", "Dark"}}
	d.Variables = map[string]*ble.Variable{"space.md": {Type: "number", Value: json.Number("8")}}
	d.DesignSystem().Tokens = map[string]ble.TokenMetadata{"space.md": {Group: "Old"}}
	a, tt := newCatalogueTester(t, d, 1440, 1000)
	if err := tt.Click("Spacing and shape"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("$space.md"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("More options"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Set a value per mode"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Value space.md mode=Light", "1")
	tt.Type(".")
	settle(tt)
	key := "token-value-space.md/mode=Light"
	if a.catalogue.fields[key].value != "1." {
		t.Fatal("decimal draft lost")
	}
	tt.Type("5")
	if got, _ := d.Eval("$space.md", ble.Theme{"mode": "Light"}); got != 1.5 {
		t.Fatal(got)
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Eval("$space.md", ble.Theme{"mode": "Light"}); tokenString(got) != "8" {
		t.Fatalf("typing did not coalesce: %v", got)
	}
	if err := tt.Click("Group space.md"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("New group…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Brand")
	tt.Key(0, ui.KeyEnter)
	replaceCatalogueInput(t, tt, "Usage notes space.md", "G")
	for _, letter := range []string{"a", "p", "s"} {
		tt.Type(letter)
	}
	if m := d.DesignSystem().Tokens["space.md"]; m.Group != "Brand" || m.Description != "Gaps" || !tt.Focused("Usage notes space.md") {
		t.Fatalf("group and notes = %+v, focused %v", m, tt.Focused("Usage notes space.md"))
	}
}

func TestCatalogueModeAuthoringDefaultsAndLegacyVariables(t *testing.T) {
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	if err := tt.Click("Add mode to mode"); err != nil {
		t.Fatal(err)
	}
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
	if err := tt.Click("Options for mode Handheld"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Make default"); err != nil {
		t.Fatal(err)
	}
	if a.cv.Doc.Themes["mode"][0] != "Handheld" {
		t.Fatal("default did not change axis order")
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if a.cv.Doc.Themes["mode"][0] != "Cabinet" || a.catalogue.preview["mode"] != "Handheld" {
		t.Fatal("default undo changed preview")
	}
	for _, name := range []string{"color.ink", "color.surface.page"} {
		source, _ := a.cv.Doc.Eval("$"+name, ble.Theme{"mode": "Console"})
		copied, _ := a.cv.Doc.Eval("$"+name, ble.Theme{"mode": "Handheld"})
		if !reflect.DeepEqual(source, copied) {
			t.Fatal("new mode values differ")
		}
	}
	d := ble.NewDocument()
	d.Themes = map[string][]string{"mode": {"A", "B"}}
	d.Variables = map[string]*ble.Variable{"gap": {Type: "number", Value: []any{map[string]any{"value": json.Number("12"), "theme": map[string]any{"mode": "A"}}, map[string]any{"value": json.Number("20"), "theme": map[string]any{"mode": "B"}}}}}
	legacy := &editorApp{cv: newCanvas(d)}
	legacy.cv.InvalidateLayout()
	lt := newTester(func() {
		applyAppearance()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { legacy.variables() })
	}, 300, 900)
	replaceCatalogueInput(t, lt, "Value gap mode=A", "14")
	if got, _ := d.Eval("$gap", ble.Theme{"mode": "B"}); tokenString(got) != "20" {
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
	panel := ble.NewNode("panel", "frame", map[string]any{"reusable": true, "width": 300., "height": 100.})
	panel.AppendChild(ble.NewNode("nested-button", "ref", map[string]any{"ref": "button-primary"}))
	d.AddChild(nil, panel)
	d.AddChild(nil, ble.NewNode("button-variant", "ref", map[string]any{"ref": "button-primary", "reusable": true}))
	a := &editorApp{cv: newCanvas(d)}
	for range 20 {
		a.editComponentSource("button-primary")
		if !reflect.DeepEqual(a.cv.Sel, []string{"button-primary"}) {
			t.Fatal("selected nested use instead of definition", a.cv.Sel)
		}
	}
	a.editComponentSource("button-variant")
	if !reflect.DeepEqual(a.cv.Sel, []string{"button-variant"}) {
		t.Fatal("reference-based definition not selected", a.cv.Sel)
	}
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
	if err := tt.Click("Colours"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("$color.action.primary"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Unlink Value color.action.primary mode=Cabinet"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Value color.action.primary mode=Cabinet", "#8844CC")
	if value, err := d.Eval("$type.body.color", ble.Theme{"mode": "Cabinet"}); err != nil || value != "#8844CC" {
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
	if a.cv.Doc.ThemeOverride != nil {
		t.Fatal("preview mode leaked into canvas")
	}
}

func TestCatalogueInitialChoicesAndNoopHistory(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDesignSystem("Original")), catalogue: catalogueState{surface: "Light"}}
	newTester(a.view, 960, 620)
	if a.catalogue.surface != "Light" {
		t.Fatal("initialization overwrote explicit choices")
	}
	if err := a.catalogueEdit("Edit title", "title", func(d *ble.Document) error { d.DesignSystem().Title = "Draft"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.catalogueEdit("Unchanged title", "title", func(_ *ble.Document) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.cv.WS.EditSimple("Separate action", func(d *ble.Document) { d.DesignSystem().Overview = "Guidance" }); err != nil {
		t.Fatal(err)
	}
	if !a.cv.WS.Undo() || a.cv.Doc.DesignSystem().Title != "Draft" || a.cv.Doc.DesignSystem().Overview != "" {
		t.Fatal("no-op inline edit leaked coalescing into a separate action")
	}
}

func TestCatalogueComponentGroupEditMovesTheTile(t *testing.T) {
	d := catalogueFixture(t)
	d.AddChild(nil, ble.NewNode("card", "frame", map[string]any{"name": "Card", "reusable": true, "width": 120., "height": 80.}))
	_, tt := newCatalogueTester(t, d, 1440, 1400)
	if err := tt.Click("Components"); err != nil {
		t.Fatal(err)
	}
	above := func() bool {
		card, _ := tt.Find("Component preview card")
		button, _ := tt.Find("Component preview button-primary")
		return card.Y < button.Y
	}
	if above() {
		t.Fatal("the ungrouped component should come after the Actions group")
	}
	if err := tt.Click("Select component card"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Group card"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("New group…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Aardvark")
	tt.Key(0, ui.KeyEnter)
	if got := d.DesignSystem().Components["card"].Group; got != "Aardvark" {
		t.Fatalf("group = %q", got)
	}
	settle(tt)
	if !above() || !tt.HasText("Aardvark") {
		t.Fatal("the component did not move under its new group")
	}
}

func TestCataloguePendingPromptSurvivesHidingTheInspector(t *testing.T) {
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	a.cv.showInspector = true
	settle(tt)
	a.catalogue.prompt = &consumerPrompt{title: "Remove it?", choices: []promptChoice{{"Remove token", func() {}}}}
	settle(tt)
	for _, shown := range []bool{true, false, true, false} {
		a.cv.showInspector = shown
		settle(tt)
		if !tt.HasText("Remove it?") {
			t.Fatalf("prompt not shown with inspector %v", shown)
		}
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if a.catalogue.prompt != nil || tt.HasText("Remove it?") {
		t.Fatal("prompt not dismissed")
	}
}

func TestCatalogueGuidanceDraftSurvivesOtherEditsAndSaves(t *testing.T) {
	a, tt := newCatalogueTester(t, catalogueFixture(t), 1440, 900)
	if err := tt.Click("Edit guidance"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Brand guidance", "Draft")
	if err := tt.Click("System title"); err != nil {
		t.Fatal(err)
	}
	if err := a.cv.WS.Edit("agent", func(d *ble.Document) error { d.AddVariable("number", 4.); return nil }); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.Focused("System title") {
		t.Fatal("another edit moved the focus into the guidance")
	}
	if err := tt.Click("Brand guidance"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" kept")
	a.catalogue.view = 1
	settle(tt)
	a.catalogue.view = 0
	settle(tt)
	if err := tt.Click("Brand guidance"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyS)
	settle(tt)
	if got := a.cv.Doc.DesignSystem().Overview; got != "Draft kept" || a.catalogue.editingGuidance {
		t.Fatalf("saved %q, editing %v", got, a.catalogue.editingGuidance)
	}
}

func TestCatalogueModeAndAxisRenameKeepThePreview(t *testing.T) {
	d := catalogueFixture(t)
	d.Themes["density"] = []string{"Comfortable", "Compact"}
	a, tt := newCatalogueTester(t, d, 1440, 900)
	a.catalogue.preview["mode"] = "Console"
	settle(tt)
	for _, rename := range []struct {
		m      themeMode
		target string
	}{{themeMode{"mode", "Console"}, "Couch"}, {themeMode{axis: "mode"}, "screen"}} {
		if err := a.renameThemeEverywhere(rename.m, rename.target, false); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	if a.catalogue.preview["screen"] != "Couch" || a.catalogueMatrixAxis() != "screen" {
		t.Fatalf("preview %v, table axis %q", a.catalogue.preview, a.catalogueMatrixAxis())
	}
}
