package ble_test

import (
	"blueline/internal/ble"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"strings"
	"testing"
)

// The token import dialog keeps the modes last chosen, which may no longer
// exist, and a system may have an axis with no modes yet. Within repairs the
// destination so the import lands in the first mode instead of failing.
func TestTokenImportIntoAStaleThemeLandsInTheFirstMode(t *testing.T) {
	d := ble.NewDesignSystem("Brand")
	d.Themes = map[string][]string{"mode": {"Light", "Dark"}, "density": {}}
	theme := ble.Theme{"mode": "Sepia", "density": ""}.Within(d.Themes)
	if want := (ble.Theme{"mode": "Light"}); !maps.Equal(theme, want) {
		t.Fatalf("Within = %v, want %v", theme, want)
	}
	source, err := ble.ParseDesignTokens([]byte(`{"accent":{"$type":"color","$value":{"colorSpace":"srgb","components":[1,0,0]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ble.NewWorkspace(d).ImportDesignTokens(source, theme, d.DefaultTheme()); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Eval("$accent", ble.Theme{"mode": "Light"}); got != "#FF0000" {
		t.Fatalf("accent in Light = %v, want #FF0000", got)
	}
	if modes := d.Themes["mode"]; len(modes) != 2 {
		t.Fatalf("modes = %v, want the import to add none", modes)
	}
}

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

func isNumber(value any, want float64) bool {
	n, ok := ble.Number(value)
	return ok && n == want
}

func TestTokenInterchangeSupportedRoundtrip(t *testing.T) {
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
	if got, err := d.Eval("$v00", ble.Theme{}); err != nil || !isNumber(got, 16) {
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
	before := string(documentBytes(t, d))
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
	if !w.Undo() || before != string(documentBytes(t, d)) || !w.Redo() {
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
	before = string(documentBytes(t, d))
	if _, err := w.ImportDesignTokens(conflicts, ble.Theme{"mode": "Console"}, nil); err == nil || before != string(documentBytes(t, d)) {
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
