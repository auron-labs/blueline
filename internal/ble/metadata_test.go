package ble

import (
	"strings"
	"testing"
)

func TestSetMetadataRoundTripsAndUndoes(t *testing.T) {
	w := NewWorkspace(NewDocument())
	if err := w.SetMetadata(" route ", "/login"); err != nil {
		t.Fatal(err)
	}
	if err := w.SetMetadata("url", "http://localhost:3000/login"); err != nil {
		t.Fatal(err)
	}
	data, err := w.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(strings.NewReader(string(data)), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Metadata(); got["route"] != "/login" || got["url"] != "http://localhost:3000/login" || len(got) != 2 {
		t.Fatalf("metadata after reload = %v", got)
	}

	if err := w.RemoveMetadata("route"); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.Doc.Metadata()["route"]; ok {
		t.Fatal("the entry should be removed")
	}
	w.Undo()
	if w.Doc.Metadata()["route"] != "/login" {
		t.Fatalf("undo should restore the removed entry, got %v", w.Doc.Metadata())
	}
}

func TestSetMetadataRejectsEmptyKey(t *testing.T) {
	w := NewWorkspace(NewDocument())
	if err := w.SetMetadata("  ", "x"); err == nil {
		t.Fatal("want an error for a blank key")
	}
}

func TestParseRejectsEmptyMetadataKey(t *testing.T) {
	src := `{"version":"1","children":[],"blueline":{"schemaVersion":1,"metadata":{"":"x"}}}`
	if _, err := Parse(strings.NewReader(src), ""); err == nil {
		t.Fatal("want an error for an empty metadata key")
	}
}

func TestLayerMetadataRoundTripsUndoesAndKeepsAuthor(t *testing.T) {
	doc := NewDocument()
	doc.AddChild(nil, &Node{ID: "frame", Type: "frame", props: map[string]any{"width": 10.0, "height": 10.0}})
	w := NewWorkspace(doc)
	if err := w.SetLayerMetadata("frame", " Route ", "/pricing", MetadataByPerson); err != nil {
		t.Fatal(err)
	}
	if err := w.SetLayerMetadata("frame", "status", "ready", MetadataByAgent); err != nil {
		t.Fatal(err)
	}
	if err := w.SetLayerMetadata("missing", "k", "v", MetadataByPerson); err == nil {
		t.Fatal("metadata on a layer that does not exist should be rejected")
	}
	data, err := w.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := Parse(strings.NewReader(string(data)), "")
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.LayerMetadata("frame")
	if got["route"] != (MetadataEntry{Value: "/pricing", By: MetadataByPerson}) || got["status"].By != MetadataByAgent || len(got) != 2 {
		t.Fatalf("layer metadata after reload = %v", got)
	}
	if err := w.RemoveLayerMetadata("frame", "route"); err != nil {
		t.Fatal(err)
	}
	w.Undo()
	if w.Doc.LayerMetadata("frame")["route"].Value != "/pricing" {
		t.Fatalf("undo should restore the removed entry, got %v", w.Doc.LayerMetadata("frame"))
	}
}

func TestLayerMetadataRejectsAnUnknownAuthor(t *testing.T) {
	doc := NewDocument()
	doc.Blueline = &BluelineMetadata{SchemaVersion: 1, LayerMetadata: map[string]map[string]MetadataEntry{"a": {"k": {Value: "v", By: "robot"}}}}
	data, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(strings.NewReader(string(data)), ""); err == nil {
		t.Fatal("an unknown author should fail validation")
	}
}

func TestDeletingALayerDropsItsMetadataAndUndoRestoresIt(t *testing.T) {
	doc := NewDocument()
	parent := &Node{ID: "outer", Type: "frame", props: map[string]any{"width": 10.0, "height": 10.0}}
	doc.AddChild(nil, parent)
	doc.AddChild(parent, &Node{ID: "inner", Type: "frame", props: map[string]any{"width": 5.0, "height": 5.0}})
	w := NewWorkspace(doc)
	for _, id := range []string{"outer", "inner"} {
		if err := w.SetLayerMetadata(id, "k", "v", MetadataByPerson); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Delete(w.Doc.FindLocal("outer")); err != nil {
		t.Fatal(err)
	}
	if got := w.Doc.AllLayerMetadata(); len(got) != 0 {
		t.Fatalf("metadata of deleted layers remains: %v", got)
	}
	w.Undo()
	if len(w.Doc.AllLayerMetadata()) != 2 {
		t.Fatalf("undo should restore both layers' metadata, got %v", w.Doc.AllLayerMetadata())
	}
}
