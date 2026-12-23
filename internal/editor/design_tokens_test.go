package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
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

func TestTokenInterchangeSupportedRoundtripAndBindings(t *testing.T) {
	parsed := tokenFixture(t, interchangeFixture)
	if len(parsed.Tokens) != 7 || len(parsed.Diagnostics) != 0 || parsed.Tokens["untyped"].DTCGType != "color" || parsed.Tokens["color.action"].Value != "$color.accent" {
		t.Fatalf("supported parse: %+v", parsed)
	}
	d := ble.NewDesignSystem("Imported")
	w := ble.NewWorkspace(d)
	if _, err := w.ImportDesignTokens(parsed, ble.Theme{"mode": "Console"}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Eval("$color.accent", ble.Theme{"mode": "Console"}); got != "#B5A8DB80" {
		t.Fatal(got)
	}
	data, report, err := ble.ExportDesignTokens(d, ble.Theme{"mode": "Console"})
	if err != nil || len(report.Diagnostics) != 0 || bytes.Contains(data, []byte(`"$type": "string"`)) {
		t.Fatalf("export: %s %+v %v", data, report, err)
	}
	again := tokenFixture(t, string(data))
	for name, original := range parsed.Tokens {
		if got := again.Tokens[name]; got.DTCGType != original.DTCGType || !reflect.DeepEqual(got.Value, original.Value) {
			t.Fatalf("%s: %#v != %#v", name, got, original)
		}
	}
	if d.DesignSystem().Tokens["space.md"].Unit != "px" || d.DesignSystem().Tokens["ratio"].Unit != "" {
		t.Fatal("units inferred incorrectly")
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

func TestTokenInterchangeDiagnosticsAndDependencyClosure(t *testing.T) {
	parsed := tokenFixture(t, `{
 "good":{"$type":"number","$value":2},
 "wide":{"$type":"color","$value":{"colorSpace":"display-p3","components":[1,0,0]}},
 "alias":{"$value":"{wide}"},"chain":{"$value":"{alias}"},"missing":{"$value":"{absent}"},
 "a":{"$value":"{b}"},"b":{"$value":"{a}"},
 "none":{"$type":"color","$value":{"colorSpace":"srgb","components":["none",0,0]}},
 "rem":{"$type":"dimension","$value":{"value":1,"unit":"rem"}},
 "pointer":{"$type":"number","$ref":"#/good/$value"},
 "shadow":{"$type":"shadow","$value":[]},
 "extended":{"$extends":"{base}","x":{"$type":"number","$value":2}},
 "badtype":{"$type":"color","$value":"{good}"},
 "dark":{"child":{"$type":"number","$value":4}}
 }`)
	if len(parsed.Tokens) != 2 || parsed.Tokens["dark.child"].Value != json.Number("4") || parsed.Skipped != 12 {
		t.Fatalf("parse: %+v", parsed)
	}
	for _, tc := range []struct{ path, message string }{{"#/wide/$value/colorSpace", "srgb"}, {"#/none/$value/components/0", "none"}, {"#/rem/$value/unit", "rem"}, {"#/pointer/$ref", "Pointer"}, {"#/extended/$extends", "inheritance"}, {"#/missing/$value", "absent"}, {"#/badtype/$type", "conflicts"}} {
		if !hasTokenDiagnostic(parsed, tc.path, tc.message) {
			t.Fatalf("missing %s %s: %+v", tc.path, tc.message, parsed.Diagnostics)
		}
	}
	for _, manifest := range []string{`{"version":"2025.10","resolutionOrder":[],"sets":{}}`, `{"$themes":[],"core":{"x":{"$type":"number","$value":1}}}`} {
		if result := tokenFixture(t, manifest); len(result.Tokens) != 0 || !hasTokenDiagnostic(result, "#", "manifest") {
			t.Fatal(result)
		}
	}
	for _, malformed := range []string{`{"x":{"$type":"number","$value":1},"x":{}}`, `{} {}`, `[]`, `{"x":`} {
		if _, err := ble.ParseDesignTokens([]byte(malformed)); err == nil {
			t.Fatalf("accepted malformed input %s", malformed)
		}
	}
}

func TestTokenInterchangeColorPrecisionAndBoundaries(t *testing.T) {
	for _, value := range []float64{0, 0.001, 0.1, 0.5, 0.71, 0.999, 1} {
		raw := map[string]any{"colorSpace": "srgb", "components": []any{value, value, value}, "alpha": value}
		converted, _, err := ble.ImportTokenValue("color", raw)
		if err != nil {
			t.Fatal(err)
		}
		exported, err := ble.ExportTokenValue("color", converted)
		if err != nil {
			t.Fatal(err)
		}
		object := exported.(map[string]any)
		if math.Abs(object["components"].([]float64)[0]-value) > 1./510+1e-12 || math.Abs(object["alpha"].(float64)-value) > 1./510+1e-12 {
			t.Fatalf("quantization %v: %v", value, object)
		}
	}
	for _, legacy := range []string{"#1G2", "#GG0000", "112233", "#123456junk", "#12345", "#1234567"} {
		if _, _, err := ble.ImportTokenValue("color", legacy); err == nil {
			t.Fatal("accepted", legacy)
		}
	}
	if got, _, err := ble.ImportTokenValue("color", "#abcd"); err != nil || got != "#AABBCCDD" {
		t.Fatalf("legacy: %s %v", got, err)
	}
	for _, tc := range []struct {
		typ   string
		value any
	}{{"fontWeight", 0.}, {"fontWeight", 1001.}, {"fontWeight", "bold"}, {"fontFamily", []any{"Arial", "serif"}}, {"number", true}, {"dimension", map[string]any{"value": 0.}}, {"string", "value"}} {
		if _, _, err := ble.ImportTokenValue(tc.typ, tc.value); err == nil {
			t.Fatalf("accepted %s %v", tc.typ, tc.value)
		}
	}
}

func TestTokenInterchangeLongAliasChainAndRealCycle(t *testing.T) {
	object := map[string]any{"v40": map[string]any{"$type": "number", "$value": 16.}}
	for i := range 40 {
		object[fmt.Sprintf("v%02d", i)] = map[string]any{"$value": fmt.Sprintf("{v%02d}", i+1)}
	}
	data, err := json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	parsed := tokenFixture(t, string(data))
	d := ble.NewDesignSystem("Long aliases")
	if _, err := ble.NewWorkspace(d).ImportDesignTokens(parsed, ble.Theme{}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := d.Eval("$v00", ble.Theme{}); err != nil || tokenString(got) != "16" {
		t.Fatalf("valid chain: %v %v", got, err)
	}
	d.Variables["v40"].Value = "$v00"
	if _, err := d.Eval("$v00", ble.Theme{}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("real cycle: %v", err)
	}
}

func TestTokenInterchangeModeMergeConflictsNotesAndUndo(t *testing.T) {
	d := ble.NewDesignSystem("Modes")
	d.Themes = map[string][]string{"mode": {"Cabinet", "Console"}}
	d.Variables = map[string]*ble.Variable{"x": {Type: "number", Value: 3.}, "other": {Type: "color", Value: "#123456"}}
	d.DesignSystem().Tokens = map[string]ble.TokenMetadata{"x": {Description: "Keep this note", DTCGType: "number"}}
	w := ble.NewWorkspace(d)
	before := must(d.Bytes())
	parsed := tokenFixture(t, `{"x":{"$type":"number","$value":8},"new":{"$type":"number","$value":4}}`)
	if _, err := w.ImportDesignTokens(parsed, ble.Theme{"mode": "Console"}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Eval("$x", ble.Theme{"mode": "Cabinet"}); got != 3. {
		t.Fatal(got)
	}
	if _, ok := d.VariableValue("new", ble.Theme{"mode": "Cabinet"}); ok {
		t.Fatal("new mode-scoped token leaked into Cabinet")
	}
	if d.DesignSystem().Tokens["x"].Description != "Keep this note" {
		t.Fatal("description lost")
	}
	if !w.Undo() || before != must(d.Bytes()) || !w.Redo() {
		t.Fatal("import is not one reversible transaction")
	}
	blank := tokenFixture(t, `{"x":{"$type":"number","$value":9,"$description":""}}`)
	if _, err := w.ImportDesignTokens(blank, ble.Theme{"mode": "New"}, nil); err != nil {
		t.Fatal(err)
	}
	if d.DesignSystem().Tokens["x"].Description != "" || len(d.Themes["mode"]) != 3 {
		t.Fatal("explicit description/new mode lost")
	}
	conflicts := tokenFixture(t, `{"x":{"$type":"dimension","$value":{"value":4,"unit":"px"}},"alias":{"$value":"{x}"},"other":{"$type":"number","$value":3}}`)
	plan := ble.PlanTokenImport(d, conflicts)
	if len(plan.Tokens) != 0 || plan.Skipped != 3 {
		t.Fatalf("conflicts: %+v", plan)
	}
	before = must(d.Bytes())
	if _, err := w.ImportDesignTokens(conflicts, ble.Theme{"mode": "Console"}, nil); err == nil || before != must(d.Bytes()) {
		t.Fatal("conflict changed document")
	}
}

func TestTokenInterchangeExportOmissionsAndPathConflicts(t *testing.T) {
	d := ble.NewDesignSystem("Omissions")
	d.Variables = map[string]*ble.Variable{"a": {Type: "number", Value: 1.}, "a.b": {Type: "number", Value: 2.}, "parentAlias": {Type: "number", Value: "$a"}, "string": {Type: "string", Value: "hello"}, "bool": {Type: "boolean", Value: true}, "badAlias": {Type: "string", Value: "$string"}, "cycle1": {Type: "number", Value: "$cycle2"}, "cycle2": {Type: "number", Value: "$cycle1"}, "good": {Type: "number", Value: 0.75}}
	data, result, err := ble.ExportDesignTokens(d, ble.Theme{})
	if err != nil || len(result.Tokens) != 2 || result.Skipped != 7 || !hasTokenDiagnostic(result, "#/a", "path conflict") {
		t.Fatalf("export: %s %+v %v", data, result, err)
	}
	if parsed := tokenFixture(t, string(data)); len(parsed.Tokens) != 2 || len(parsed.Diagnostics) != 0 {
		t.Fatal(parsed)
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
	previous := appTools
	appTools = toolhost.NewHost(appEnv{})
	t.Cleanup(func() { appTools = previous })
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
	appTools.RegisterSession("", path, first)
	a, tt := newCatalogueTester(t, consumer, 1440, 900)
	importTokens(a, "source.tokens.json", []byte(`{"value":{"$type":"number","$value":42}}`))
	appTools.UnregisterSession(path, first)
	second := session.New(first.Doc.Clone())
	appTools.RegisterSession("", path, second)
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
	output := filepath.Join(dir, "out.tokens.json")
	if err := os.WriteFile(output, []byte("old output"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeTokenExport(output, []byte("new output")); err != nil || must(os.ReadFile(output)) != "new output" {
		t.Fatal("export replacement failed", err)
	}
	if err := writeTokenExport(dir, []byte("must fail")); err == nil {
		t.Fatal("export over a directory succeeded")
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, ".tokens-export-*"))
	if err != nil || len(leftovers) != 0 {
		t.Fatal("failed export left staging files", leftovers, err)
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
		appPrefs.Appearance = appearance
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
