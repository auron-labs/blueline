package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRomlinSystemWorkflow(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := projects.Project{Name: "Romlin example", Path: t.TempDir()}
	if _, _, err := projects.Register(nil, p.Name, p.Path); err != nil {
		t.Fatal(err)
	}
	systemPath, err := projects.ImportDesign(p, filepath.Join("..", "..", "fixtures", "romlin.lib.ble"))
	if err != nil {
		t.Fatal(err)
	}
	consumerPath, err := projects.CreateNamedDesignUsingSystem(p, "Untitled", systemPath, ble.Theme{"mode": "Cabinet"})
	if err != nil {
		t.Fatal(err)
	}
	library, err := ble.ReadDesignSystem(systemPath)
	if err != nil {
		t.Fatal(err)
	}
	source, catalogue := newCatalogueTester(t, library, 1440, 900)
	for _, section := range catalogueSections {
		if err := catalogue.Click(section); err != nil {
			t.Fatal(err)
		}
		saveSystemUIArtifact(t, catalogue, "romlin-"+section+"-cabinet.png")
	}
	d, err := toolhost.LoadDesign(consumerPath)
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(d)
	sample := parseFixture(t, "romlin.ble")
	if err := s.WS.EditSimple("Draw example", func(d *ble.Document) {
		d.Variables = sample.Clone().Variables
		d.AddChild(nil, sample.Children[0].Clone())
		d.FindLocal("screen").Set("fill", "#FFFFFF")
		d.FindLocal("screen").Set("gap", "$romlin:space.md")
		for property, value := range map[string]any{"fontFamily": "DejaVu Sans", "fontSize": 12., "fontWeight": 400., "fill": "#000000"} {
			d.FindLocal("body-copy").Set(property, value)
		}
	}); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	a := &editorApp{cv: s, sidebarTab: "Assets"}
	s.Sel = []string{"screen"}
	canvas := newTester(a.view, 1440, 1000)
	reveal := func(label string) {
		t.Helper()
		for range 35 {
			viewport, ok := canvas.Find("Assets and layers")
			if !ok {
				t.Fatal("missing Assets scroll area")
			}
			delta := float32(100)
			if target, ok := canvas.Find(label); ok {
				if target.W > 0 && target.H > 0 && target.Y >= viewport.Y && target.Y+target.H <= viewport.Y+viewport.H {
					return
				}
				if target.Y <= viewport.Y {
					delta = -delta
				}
			}
			canvas.Scroll(pt(viewport.X+viewport.W/2, viewport.Y+viewport.H/2), 0, delta)
		}
		saveSystemUIArtifact(t, canvas, "romlin-workflow-unreachable.png")
		target, _ := canvas.Find(label)
		viewport, _ := canvas.Find("Assets and layers")
		t.Fatalf("%s is unreachable: target=%+v, viewport=%+v", label, target, viewport)
	}
	if err := canvas.Click("Tokens"); err != nil {
		t.Fatal(err)
	}
	if err := canvas.Click("Surface"); err != nil {
		t.Fatal(err)
	}
	reveal("Apply fill color.surface.page")
	if err := canvas.Click("Apply fill color.surface.page"); err != nil {
		t.Fatal(err)
	}
	s.Sel = []string{"screen/body-copy"}
	settle(canvas)
	if err := canvas.Click("Text styles"); err != nil {
		t.Fatal(err)
	}
	reveal("Apply text style body")
	if err := canvas.Click("Apply text style body"); err != nil {
		t.Fatal(err)
	}
	if d.FindLocal("screen").Str("fill") != "$romlin:color.surface.page" || d.FindLocal("body-copy").Str("fontSize") != "$romlin:type.body.size" {
		t.Fatal("UI application copied values instead of bindings")
	}
	if err := canvas.Click("Components"); err != nil {
		t.Fatal(err)
	}
	reveal("Game card")
	button, _ := canvas.Find("Game card")
	area, _ := canvas.Find("Design canvas")
	canvas.Press(pt(button.X+button.W/2, button.Y+button.H/2), 0)
	canvas.MoveTo(pt(area.X+300, area.Y+540))
	canvas.Release(pt(area.X+300, area.Y+540))
	if len(d.Children) != 2 || d.Children[1].RefID() != "romlin:game-card" {
		t.Fatal("drag did not insert the linked nested component")
	}
	oldTools := appTools
	appTools = newTestHost(map[string]*session.Session{systemPath: source.cv.Session, consumerPath: s.Session})
	t.Cleanup(func() { appTools = oldTools })
	source.cv.systemSavedPath = ble.CanonicalDocumentPath(systemPath)
	source.cv.systemSavedBytes, _ = os.ReadFile(systemPath)
	beforeConsumer, _ := d.Bytes()
	steps := s.WS.UndoDepth()
	if err := catalogue.Click("Colours"); err != nil {
		t.Fatal(err)
	}
	if err := catalogue.Click("$palette.accent"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, catalogue, "Value palette.accent mode=Cabinet", "#A8D5BA")
	if err := catalogue.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if got, _ := library.Eval("$palette.accent", ble.Theme{"mode": "Cabinet"}); got != "#B5A8DC" {
		t.Fatal("catalogue undo failed", got)
	}
	if err := catalogue.Click("Redo"); err != nil {
		t.Fatal(err)
	}
	saveBindingDocument(t, library, systemPath)
	source.cv.refreshSavedSystem(systemPath, false, false)
	if after, _ := d.Bytes(); !bytes.Equal(beforeConsumer, after) || s.WS.UndoDepth() != steps {
		t.Fatal("source save overwrote consumer bytes/history")
	}
	for path, want := range map[string]string{"screen/play-card/nested-button": "#A8D5BA", "screen/custom-card/nested-button": "#FFCC80"} {
		e := s.FindPath(path)
		if e == nil {
			t.Fatal("missing nested component", path)
		}
		if got, _ := d.EvalStr(e.Node, "fill", s.Doc.ThemeAt(e)); got != want {
			t.Fatalf("source/local ownership %s: %s, want %s", path, got, want)
		}
	}
	settle(canvas)
	saveSystemUIArtifact(t, canvas, "romlin-canvas-cabinet.png")
	if err := catalogue.Click("Components"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, catalogue, "Search design system", "game-card")
	saveSystemUIArtifact(t, catalogue, "romlin-game-card-cabinet.png")
	if err := canvas.Click("Tokens"); err != nil {
		t.Fatal(err)
	}
	// With nothing selected, Properties changes the whole design's theme.
	s.Sel = nil
	settle(canvas)
	if err := canvas.Click("Theme mode: Cabinet"); err != nil {
		t.Fatal(err)
	}
	if err := canvas.Click("Console"); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Eval("$romlin:color.surface.page", d.DefaultTheme()); got != "#E8E5ED" {
		t.Fatal("consumer mode failed", got)
	}
	saveSystemUIArtifact(t, canvas, "romlin-canvas-console.png")
	if err := catalogue.Click("Components"); err != nil {
		t.Fatal(err)
	}
	if err := catalogue.Click("Preview mode"); err != nil {
		t.Fatal(err)
	}
	if err := catalogue.Click("Console"); err != nil {
		t.Fatal(err)
	}
	saveSystemUIArtifact(t, catalogue, "romlin-components-console.png")
	replaceCatalogueInput(t, catalogue, "Search design system", "game-card")
	saveSystemUIArtifact(t, catalogue, "romlin-game-card-console.png")
	saveBindingDocument(t, d, consumerPath)
	if err := source.cv.WS.Edit("Rename spacing", func(d *ble.Document) error { return d.RenameVariable("space.md", "space.medium") }); err != nil {
		t.Fatal(err)
	}
	saveBindingDocument(t, library, systemPath)
	reopened, err := toolhost.LoadDesign(consumerPath)
	if err != nil {
		t.Fatal(err)
	}
	if gap, ok := reopened.EvalNum(reopened.FindLocal("screen"), "gap", nil); !ok || gap != 16 || reopened.FindLocal("body-copy").Str("fontSize") != "$romlin:type.body.size" {
		t.Fatal("reopen lost public alias or Body binding")
	}
	tokenJSON, err := os.ReadFile("../../fixtures/romlin.tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	importTokens(source, "romlin.tokens.json", tokenJSON)
	settle(catalogue)
	if err := catalogue.Click("Token mode mode"); err != nil {
		t.Fatal(err)
	}
	if err := catalogue.Click("Console"); err != nil {
		t.Fatal(err)
	}
	cancel, _ := catalogue.Find("Cancel")
	catalogue.Press(pt(cancel.X+cancel.W+24, cancel.Y+cancel.H/2), 0)
	catalogue.Release(pt(cancel.X+cancel.W+24, cancel.Y+cancel.H/2))
	if library.Variables["color.imported.action"] == nil || source.cv.WS.UndoLabel() != "Import design tokens" || source.tokenExchange.open {
		t.Fatal("UI token import failed", source.tokenExchange.err)
	}
	saveBindingDocument(t, library, systemPath)
	source.cv.refreshSavedSystem(systemPath, false, false)
	s.Sel = []string{"screen/body-copy"}
	settle(canvas)
	if err := canvas.Click("Imported"); err != nil {
		t.Fatal(err)
	}
	reveal("Apply fill color.imported.action")
	if err := canvas.Click("Apply fill color.imported.action"); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Eval(d.FindLocal("body-copy").Str("fill"), d.DefaultTheme()); got != "#339966" {
		t.Fatal("imported alias application failed", got)
	}
	exported, report, err := ble.ExportDesignTokens(library, ble.Theme{"mode": "Console"})
	if err != nil || len(report.Diagnostics) != 0 {
		t.Fatalf("selected-mode export: %v %+v", err, report)
	}
	parsed, err := ble.ParseDesignTokens(exported)
	if err != nil {
		t.Fatal(err)
	}
	imported := ble.NewDesignSystem("Roundtrip")
	if _, err := ble.NewWorkspace(imported).ImportDesignTokens(parsed, ble.Theme{"mode": "Console"}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := imported.Eval("$color.imported.action", nil); got != "#339966" || imported.Variables["color.action.primary"].Value.([]any)[0].(map[string]any)["value"] != "$palette.accent" {
		t.Fatal("selected-mode export lost values or aliases", got)
	}
	saveBindingDocument(t, d, consumerPath)
	if _, err := toolhost.LoadDesign(consumerPath); err != nil {
		t.Fatal("final consumer reopen", err)
	}
}
