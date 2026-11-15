package mqt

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
	src := `{"version":"1","children":[],"maquette":{"schemaVersion":1,"metadata":{"":"x"}}}`
	if _, err := Parse(strings.NewReader(src), ""); err == nil {
		t.Fatal("want an error for an empty metadata key")
	}
}
