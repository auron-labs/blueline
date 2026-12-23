package ble

import (
	"blueline/internal/docpath"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// bindingFixture is a design system with brand/radius tokens and a vendored
// library copy whose contract is primary (themed default), radius and font-sans.
func bindingFixture(t *testing.T) (*Workspace, string) {
	t.Helper()
	root := docpath.Canonical(t.TempDir())
	system := NewDesignSystem("Acme")
	system.Themes = map[string][]string{"mode": {"Light", "Dark"}}
	system.Variables = map[string]*Variable{
		"brand":     {Type: "color", Value: []any{map[string]any{"value": "#111111", "theme": map[string]any{"mode": "Light"}}, map[string]any{"value": "#EEEEEE", "theme": map[string]any{"mode": "Dark"}}}},
		"radius-md": {Type: "number", Value: json.Number("6")},
		"label":     {Type: "string", Value: "x"},
	}
	systemPath := filepath.Join(root, ".blueline", "acme.lib.ble")
	writeDoc(t, systemPath, system)
	lib := NewComponentLibrary("0b0b0b0b-0b0b-4b0b-8b0b-0b0b0b0b0b0b", "Kit")
	lib.Variables["primary"].Value = []any{map[string]any{"value": "#2563EB", "theme": map[string]any{"mode": "Light"}}, map[string]any{"value": "#93C5FD", "theme": map[string]any{"mode": "Dark"}}}
	hash, err := lib.ComponentLibraryHash()
	if err != nil {
		t.Fatal(err)
	}
	meta := lib.ComponentLibrary()
	meta.ContentHash = hash
	meta.Source = &LibrarySource{ID: meta.ID, Revision: 1, ContentHash: hash}
	libPath := filepath.Join(root, ".blueline", "libraries", "kit", "kit.lib.ble")
	writeDoc(t, libPath, lib)
	f, err := os.Open(libPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := Parse(f, filepath.Dir(libPath))
	if err != nil {
		t.Fatal(err)
	}
	return NewWorkspace(doc), systemPath
}

func writeDoc(t *testing.T, path string, d *Document) {
	t.Helper()
	data, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func hashOf(t *testing.T, d *Document) string {
	t.Helper()
	h, err := d.ComponentLibraryHash()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestBindContractBindsUnbindsAndKeepsHash(t *testing.T) {
	ws, systemPath := bindingFixture(t)
	d := ws.Doc
	source := d.ComponentLibrary().Source.ContentHash
	original := CloneValue(d.Variables["primary"].Value)
	if hashOf(t, d) != source {
		t.Fatal("fixture copy does not hash to its source")
	}

	if err := ws.BindContract(systemPath, map[string]BindingTarget{"primary": {Token: "brand"}, "radius": {Literal: "12"}}); err != nil {
		t.Fatal(err)
	}
	meta := d.ComponentLibrary()
	if d.Variables["primary"].Value != "$acme:brand" || meta.BindingImport == nil || !meta.BindingImport.Added || d.Imports["acme"] != "../../acme.lib.ble" {
		t.Fatalf("bound: %v %+v %v", d.Variables["primary"].Value, meta.BindingImport, d.Imports)
	}
	if v := d.Variables["radius"].Value; v != json.Number("12") {
		t.Fatalf("literal radius = %v", v)
	}
	if !reflect.DeepEqual(meta.Bindings["primary"].Default, original) || meta.Bindings["radius"].Default != json.Number("8") {
		t.Fatalf("defaults not recorded: %+v", meta.Bindings)
	}
	if d.Variables["font-sans"].Value != "Inter" {
		t.Fatal("an unbound token lost its default")
	}
	if hashOf(t, d) != source {
		t.Fatal("binding changed the content hash")
	}

	// rebinding keeps the original default
	if err := ws.BindContract(systemPath, map[string]BindingTarget{"primary": {Literal: "#f00"}}); err != nil {
		t.Fatal(err)
	}
	if got := d.ComponentLibrary().Bindings["primary"].Value; got != "#FF0000" {
		t.Fatalf("a literal colour is stored as %v, want it normalised like a token", got)
	}
	if !reflect.DeepEqual(meta.Bindings["primary"].Default, original) {
		t.Fatalf("rebinding replaced the default: %v", d.ComponentLibrary().Bindings["primary"].Default)
	}
	if hashOf(t, d) != source {
		t.Fatal("rebinding changed the content hash")
	}

	if err := ws.UnbindContract("primary"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Variables["primary"].Value, original) {
		t.Fatalf("unbind did not restore the default: %v", d.Variables["primary"].Value)
	}
	if d.ComponentLibrary().BindingImport != nil || len(d.Imports) != 0 || d.ComponentLibrary().Bindings["radius"].Value != json.Number("12") {
		t.Fatalf("the import must go once no token uses the design system: %+v %v", d.ComponentLibrary(), d.Imports)
	}
	if err := ws.UnbindContract("radius"); err != nil {
		t.Fatal(err)
	}
	if d.ComponentLibrary().Bindings != nil || d.ComponentLibrary().BindingImport != nil || len(d.Imports) != 0 {
		t.Fatalf("unbinding everything left traces: %+v %v", d.ComponentLibrary(), d.Imports)
	}
	if hashOf(t, d) != source {
		t.Fatal("unbinding changed the content hash")
	}
}

func TestBindContractUndoRedoAndValidation(t *testing.T) {
	ws, systemPath := bindingFixture(t)
	d := ws.Doc
	if err := ws.BindContract(systemPath, map[string]BindingTarget{"primary": {Token: "brand"}}); err != nil {
		t.Fatal(err)
	}
	if !ws.Undo() || d.Variables["primary"].Value == "$acme:brand" || d.ComponentLibrary().Bindings != nil || len(d.Imports) != 0 {
		t.Fatalf("undo left the binding: %v %+v", d.Variables["primary"].Value, d.ComponentLibrary().Bindings)
	}
	if !ws.Redo() || d.Variables["primary"].Value != "$acme:brand" || d.Imports["acme"] == "" {
		t.Fatal("redo lost the binding")
	}
	before, _ := d.Bytes()
	for name, target := range map[string]BindingTarget{
		"radius":  {Token: "brand"},   // type mismatch
		"primary": {Token: "missing"}, // no such token
		"nope":    {Token: "brand"},   // not in the contract
	} {
		if err := ws.BindContract(systemPath, map[string]BindingTarget{name: target}); err == nil {
			t.Fatalf("binding %s to %+v was accepted", name, target)
		}
	}
	if err := ws.BindContract(systemPath, map[string]BindingTarget{"primary": {Literal: "red"}}); err == nil {
		t.Fatal("a non-colour literal was accepted")
	}
	if err := ws.BindContract(filepath.Join(filepath.Dir(systemPath), "libraries", "kit", "kit.lib.ble"), map[string]BindingTarget{"primary": {Token: "primary"}}); err == nil {
		t.Fatal("a component library was accepted as the design system")
	}
	after, _ := d.Bytes()
	if string(before) != string(after) {
		t.Fatal("a refused binding changed the document")
	}
}

func TestSwitchingDesignSystemMovesBindings(t *testing.T) {
	ws, systemPath := bindingFixture(t)
	other := NewDesignSystem("Other")
	other.Variables = map[string]*Variable{"brand": {Type: "color", Value: "#00FF00"}}
	otherPath := filepath.Join(filepath.Dir(systemPath), "other.lib.ble")
	writeDoc(t, otherPath, other)
	if err := ws.BindContract(systemPath, map[string]BindingTarget{"primary": {Token: "brand"}}); err != nil {
		t.Fatal(err)
	}
	if err := ws.BindContract(otherPath, map[string]BindingTarget{"radius": {Literal: "2"}, "font-sans": {Token: "brand"}}); err == nil {
		t.Fatal("binding a string token to a colour was accepted")
	}
	if err := ws.BindContract(otherPath, map[string]BindingTarget{"primary": {Token: "brand"}}); err != nil {
		t.Fatal(err)
	}
	d := ws.Doc
	if d.Imports["acme"] != "" || d.Imports["other"] == "" || d.Variables["primary"].Value != "$other:brand" || d.ComponentLibrary().BindingImport.Alias != "other" {
		t.Fatalf("switch: %v %v %+v", d.Imports, d.Variables["primary"].Value, d.ComponentLibrary().BindingImport)
	}
	if d.BindingIssue("primary") != "" {
		t.Fatal(d.BindingIssue("primary"))
	}
	delete(d.Library("other").Variables, "brand")
	if d.BindingIssue("primary") == "" {
		t.Fatal("a missing design-system token was not reported")
	}
}

func TestProposeBindings(t *testing.T) {
	ws, _ := bindingFixture(t)
	system := NewDesignSystem("Acme")
	system.Variables = map[string]*Variable{
		"color.brand": {Type: "color", Value: "#111111"},
		"radius-md":   {Type: "number", Value: json.Number("6")},
		"font-sans":   {Type: "number", Value: json.Number("1")}, // same name, wrong type
		"font":        {Type: "string", Value: "Inter"},
	}
	got := ws.Doc.ProposeBindings(system)
	want := []BindingProposal{{"primary", "color.brand", "alias"}, {"radius", "radius-md", "alias"}, {"font-sans", "font", "alias"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("proposals = %+v, want %+v", got, want)
	}
	system.Variables["primary"] = &Variable{Type: "color", Value: "#222222"}
	if got := ws.Doc.ProposeBindings(system)[0]; got != (BindingProposal{"primary", "primary", "name"}) {
		t.Fatalf("exact name must win: %+v", got)
	}
	system.Variables["primary"].Type = "string"
	if got := ws.Doc.ProposeBindings(system)[0]; got.Token != "color.brand" {
		t.Fatalf("a type mismatch must not be proposed: %+v", got)
	}
}

func TestParseLiteralStoresOnlyWhatADocumentCanSave(t *testing.T) {
	for _, text := range []string{"NaN", "Inf", ".5", "+1", "0x10", "1e999"} {
		if value, err := ParseLiteral("number", text); err == nil {
			t.Errorf("ParseLiteral(number, %q) = %v", text, value)
		}
	}
	if value, err := ParseLiteral("number", " 1.50 "); err != nil || value != json.Number("1.50") {
		t.Errorf("ParseLiteral(number, 1.50) = %v, %v", value, err)
	}
	if value, err := ParseLiteral("color", "#abc"); err != nil || value != "#AABBCC" {
		t.Errorf("ParseLiteral(color, #abc) = %v, %v", value, err)
	}
}
