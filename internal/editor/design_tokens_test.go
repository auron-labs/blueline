package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/session"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const interchangeFixture = `{
 "color":{"$type":"color","accent":{"$value":{"colorSpace":"srgb","components":[0.71,0.66,0.86],"alpha":0.5}},"action":{"$value":"{color.accent}","$description":"Main action."}},
 "space":{"$type":"dimension","md":{"$value":{"value":16,"unit":"px"}}},
 "type":{"family":{"$type":"fontFamily","$value":"DejaVu Sans"},"weight":{"$type":"fontWeight","$value":450}},
 "ratio":{"$type":"number","$value":0.75},"untyped":{"$value":"{color.action}"}
}`

func tokenFixture(t *testing.T, data string) *ble.TokenImport {
	t.Helper()
	parsed, err := ble.ParseDesignTokens([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func hasTokenDiagnostic(result *ble.TokenImport, path, message string) bool {
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Path == path && strings.Contains(diagnostic.Message, message) {
			return true
		}
	}
	return false
}

func TestImportedTokenBindsThroughTheAttachedSystem(t *testing.T) {
	d := ble.NewDesignSystem("Imported")
	if _, err := ble.NewWorkspace(d).ImportDesignTokens(tokenFixture(t, interchangeFixture), ble.Theme{"mode": "Console"}, nil); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "imported.lib.ble")
	if err := os.WriteFile(path, []byte(must(d.Bytes())), 0o600); err != nil {
		t.Fatal(err)
	}
	consumer := ble.NewDocument()
	consumer.SetDir(dir)
	consumer.ThemeOverride = ble.Theme{"mode": "Console"}
	if err := ble.NewWorkspace(consumer).AttachDesignSystem(path); err != nil {
		t.Fatal(err)
	}
	consumer.AddChild(nil, ble.NewNode("frame", "frame", map[string]any{"width": 100., "height": 100.}))
	s := newCanvas(consumer)
	s.Sel = []string{"frame"}
	if err := s.applyToken("fill", "$imported:color.action"); err != nil {
		t.Fatal(err)
	}
	if value, err := consumer.Eval(consumer.Children[0].Value("fill"), ble.Theme{"mode": "Console"}); err != nil || value != "#B5A8DB80" {
		t.Fatalf("binding: %v %v", value, err)
	}
}

func TestTokenInterchangePreviewCancelPartialAndExport(t *testing.T) {
	a, tt := newCatalogueTester(t, ble.NewDesignSystem("Preview"), 1440, 900)
	source := `{"color":{"$type":"color","$value":"#8844CC"},"unsupported":{"$type":"shadow","$value":[]}}`
	importTokens(a, "sample.tokens.json", []byte(source))
	settle(tt)
	if !tt.HasText("Import supported tokens") || !tt.HasText("1 supported tokens · 1 skipped tokens · 1 diagnostics") || len(a.cv.Doc.Variables) != 0 {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if a.tokenExchange.open || a.cv.WS.UndoLabel() != "" {
		t.Fatal("cancel mutated document")
	}
	importTokens(a, "sample.tokens.json", []byte(source))
	settle(tt)
	replaceCatalogueInput(t, tt, "Import destination mode", "Console")
	if err := tt.Click("Import supported tokens"); err != nil {
		t.Fatal(err)
	}
	if a.tokenExchange.open || a.cv.Doc.Variables["color"] == nil || a.cv.Doc.Themes["mode"][0] != "Console" {
		t.Fatalf("accept: %+v", a.tokenExchange)
	}
	if err := tt.Click("Export tokens"); err != nil {
		t.Fatal(err)
	}
	if !a.tokenExchange.exporting || !tt.HasText("Save token JSON") {
		t.Fatal(tt.Texts())
	}
	parsed := tokenFixture(t, string(a.tokenExchange.data))
	if parsed.Tokens["color"].Value != "#8844CC" {
		t.Fatal(parsed)
	}
}

func TestTokenInterchangeAttachedImportUsesReopenedSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.lib.ble")
	first := session.New(ble.NewDesignSystem("Source"))
	first.Doc.SetDir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(must(first.Doc.Bytes())), 0o600); err != nil {
		t.Fatal(err)
	}
	consumer := ble.NewDocument()
	consumer.SetDir(filepath.Dir(path))
	if err := ble.NewWorkspace(consumer).AttachDesignSystem(path); err != nil {
		t.Fatal(err)
	}
	a, tt := newCatalogueTester(t, consumer, 1440, 900)
	a.cv.sh.tools.RegisterSession("", path, first)
	importTokens(a, "source.tokens.json", []byte(`{"value":{"$type":"number","$value":42}}`))
	a.cv.sh.tools.UnregisterSession(path, first)
	second := session.New(first.Doc.Clone())
	a.cv.sh.tools.RegisterSession("", path, second)
	settle(tt)
	if err := tt.Click("Import tokens"); err != nil {
		t.Fatal(err)
	}
	if first.Doc.Variables["value"] != nil || first.WS.UndoLabel() != "" || second.Doc.Variables["value"] == nil || second.WS.UndoLabel() != "Import design tokens" || consumer.Variables["value"] != nil {
		t.Fatal("import did not reach only the current source session and its history")
	}
	if cached := consumer.Library(consumer.Blueline.DesignSystemAlias); cached.Variables["value"] != nil {
		t.Fatal("import mutated the cached consumer library")
	}
	importTokens(a, "next.tokens.json", []byte(`{"value":{"$type":"number","$value":7}}`))
	second.Doc.Variables["value"].Type = "color"
	settle(tt)
	if !tt.HasText("0 supported tokens · 1 skipped tokens · 1 diagnostics") {
		t.Fatal(tt.Texts())
	}
	before := must(second.Doc.Bytes())
	a.acceptTokenImport()
	if before != must(second.Doc.Bytes()) {
		t.Fatal("stale preview bypassed a new type conflict")
	}
	second.Doc.Blueline = nil
	settle(tt)
	if !tt.HasText("0 supported tokens · 1 skipped tokens · 1 diagnostics") || !hasTokenDiagnostic(a.tokenExchange.plan, "#/value", "no longer") {
		t.Fatal("source classification change was not reported safely")
	}
	before = must(second.Doc.Bytes())
	a.acceptTokenImport()
	if before != must(second.Doc.Bytes()) {
		t.Fatal("ordinary source document was mutated")
	}
}

func TestTokenInterchangeNewModeCopiesChosenExistingMode(t *testing.T) {
	d := ble.NewDesignSystem("Modes")
	d.Themes = map[string][]string{"mode": {"Cabinet", "Console"}}
	d.Variables = map[string]*ble.Variable{"unrelated": {Type: "number", Value: []any{map[string]any{"value": 10., "theme": map[string]any{"mode": "Cabinet"}}, map[string]any{"value": 20., "theme": map[string]any{"mode": "Console"}}}}}
	a, tt := newCatalogueTester(t, d, 1440, 900)
	before := must(d.Bytes())
	importTokens(a, "new.tokens.json", []byte(`{"incoming":{"$type":"number","$value":7}}`))
	settle(tt)
	if err := tt.Click("Token mode mode"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Console"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "Import destination mode", "Night")
	cancel, ok := tt.Find("Cancel")
	if !ok {
		t.Fatal("missing dialog actions")
	}
	// The catalogue has a second Import tokens label; click the actual dialog action.
	x, y := cancel.X+cancel.W+24, cancel.Y+cancel.H/2
	tt.Press(pt(x, y), 0)
	tt.Release(pt(x, y))
	for mode, want := range map[string]float64{"Cabinet": 10, "Console": 20, "Night": 20} {
		got, err := d.Eval("$unrelated", ble.Theme{"mode": mode})
		if number, _ := ble.Number(got); err != nil || number != want {
			t.Fatalf("%s: %v %v", mode, got, err)
		}
	}
	if _, ok := d.VariableValue("incoming", ble.Theme{"mode": "Console"}); ok {
		t.Fatal("new token escaped its destination mode")
	}
	if !a.cv.WS.Undo() || must(d.Bytes()) != before {
		t.Fatal("mode copy and import were not one undo step")
	}
}

func TestTokenInterchangeNewSystemFilesAndExportFailures(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.lib.ble")
	if _, err := writeTokenSystem(nil, "Imported", path); err != nil {
		t.Fatal(err)
	}
	before := must(os.ReadFile(path))
	if _, err := writeTokenSystem(nil, "Overwrite", path); err == nil || before != must(os.ReadFile(path)) {
		t.Fatal("new system overwrote an existing file")
	}
	d, err := ble.ReadDesignSystem(path)
	if err != nil || d.DesignSystem().Title != "Imported" {
		t.Fatalf("new system: %v %v", d, err)
	}
	w := ble.NewWorkspace(d)
	if _, err := w.ImportDesignTokens(tokenFixture(t, interchangeFixture), ble.Theme{"mode": "Console"}, nil); err != nil {
		t.Fatal(err)
	}
	if !w.Undo() || len(d.Variables) != 0 {
		t.Fatal("new-system import cannot undo to empty system")
	}
	p := projects.Project{Name: "Project", Path: dir}
	if err := os.Mkdir(filepath.Join(dir, ".blueline"), 0o700); err != nil {
		t.Fatal(err)
	}
	one, err := writeTokenSystem(&p, "Project system", "")
	if err != nil {
		t.Fatal(err)
	}
	two, err := writeTokenSystem(&p, "Project system", "")
	if err != nil || one == two || !strings.HasSuffix(two, ".lib.ble") {
		t.Fatalf("collision: %s %s %v", one, two, err)
	}
}

func TestTokenInterchangeRenderedArtifacts(t *testing.T) {
	dir := os.Getenv("BLUELINE_TOKEN_ARTIFACT_DIR")
	if dir == "" {
		t.Skip("set BLUELINE_TOKEN_ARTIFACT_DIR for conversion preview renders")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G703: artifact dir comes from the test's own env var
		t.Fatal(err)
	}
	for _, appearance := range []string{"dark", "light"} {
		a, tt := newCatalogueTester(t, catalogueFixture(t), 960, 620)
		a.cv.sh.prefs.Appearance = appearance
		importTokens(a, "romlin.tokens.json", []byte(strings.TrimSuffix(interchangeFixture, "}")+`,"shadow":{"$type":"shadow","$value":[]}}`))
		settle(tt)
		tt.Advance(250 * time.Millisecond)
		for _, state := range []string{"import", "export"} {
			if state == "export" {
				a.beginTokenExport()
				settle(tt)
				tt.Advance(250 * time.Millisecond)
			}
			f, err := os.Create(filepath.Join(dir, "tokens-"+state+"-"+appearance+".png")) //nolint:gosec // G703: artifact file under the test's env dir
			if err != nil {
				t.Fatal(err)
			}
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if _, ok := tt.Find("Save supported tokens"); !ok {
			t.Fatal("export action unavailable")
		}
	}
}

// importTokens opens the token exchange on data as if the file at path had
// been read.
func importTokens(a *editorApp, path string, data []byte) {
	source, err := ble.ParseDesignTokens(data)
	a.showTokenImport(path, source, err)
}
