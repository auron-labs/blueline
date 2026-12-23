package ble_test

import (
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"testing"
)

func TestHashIgnoresSourceBindingsAndRevision(t *testing.T) {
	doc := ble.NewComponentLibrary("0b0b0b0b-0b0b-4b0b-8b0b-0b0b0b0b0b0b", "Kit")
	before, _ := doc.ComponentLibraryHash()
	lib := doc.ComponentLibrary()
	lib.Revision, lib.ContentHash = 9, "sha256:x"
	lib.Source = &ble.LibrarySource{ID: "x", Revision: 2}
	lib.Bindings = map[string]ble.TokenBinding{"primary": {Value: "#FF0000", Default: doc.Variables["primary"].Value}}
	doc.Variables["primary"].Value = "#FF0000"
	after, _ := doc.ComponentLibraryHash()
	if before != after {
		t.Fatal("volatile fields changed the hash")
	}
}

func TestMetadataRoundTripAndClone(t *testing.T) {
	doc := ble.NewComponentLibrary("0b0b0b0b-0b0b-4b0b-8b0b-0b0b0b0b0b0b", "Kit")
	doc.ComponentLibrary().Source = &ble.LibrarySource{ID: "a", Revision: 3, ContentHash: "sha256:a"}
	doc.ComponentLibrary().Bindings = map[string]ble.TokenBinding{"primary": {Value: "$acme:brand-500", Default: "#2563EB"}}
	raw, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "kit.lib.ble")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(path)
	defer func() { _ = f.Close() }()
	back, err := ble.Parse(f, filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	again, _ := back.Bytes()
	if string(again) != string(raw) {
		t.Fatal("round trip changed the document")
	}
	clone := back.Clone()
	clone.ComponentLibrary().Bindings["primary"] = ble.TokenBinding{Value: "changed"}
	clone.ComponentLibrary().Contract[0].Name = "changed"
	if back.ComponentLibrary().Bindings["primary"].Value != "$acme:brand-500" || back.ComponentLibrary().Contract[0].Name != "primary" {
		t.Fatal("clone shares metadata")
	}
}

func TestContractEditing(t *testing.T) {
	doc := ble.NewComponentLibrary("0b0b0b0b-0b0b-4b0b-8b0b-0b0b0b0b0b0b", "Kit")
	if err := doc.AddContractToken("primary", "color", "", nil); err == nil {
		t.Fatal("duplicate token accepted")
	}
	doc.Variables["border"] = &ble.Variable{Type: "color", Value: "#111111"}
	if err := doc.AddContractToken("border", "number", "", nil); err == nil {
		t.Fatal("type clash accepted")
	}
	if err := doc.AddContractToken("border", "color", "", nil); err != nil || doc.Variables["border"].Value != "#111111" {
		t.Fatalf("existing variable not reused: %v", err)
	}
	if err := doc.RetypeContractToken("radius", "string"); err != nil || doc.Variables["radius"].Type != "string" {
		t.Fatal("retype did not update variable")
	}
	if err := doc.RemoveContractToken("border", false); err != nil || doc.Variables["border"] == nil || len(doc.ComponentLibrary().Contract) != 3 {
		t.Fatal("remove should keep the variable")
	}
	if err := doc.RemoveContractToken("primary", true); err != nil || doc.Variables["primary"] != nil {
		t.Fatal("remove with delete should drop the variable")
	}
}
