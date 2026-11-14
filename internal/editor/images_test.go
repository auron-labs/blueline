package editor

import (
	"maquette/internal/toolhost"
	"os"
	"path/filepath"
	"testing"
)

func TestOpeningReportsMissingFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.mqt")
	if err := os.WriteFile(path, []byte(`{"version":"1","children":[{"id":"image","type":"rectangle","width":10,"height":10,"fill":{"type":"image","url":"missing.png","mode":"cover"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := toolhost.LoadDesign(path)
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.reportMissingFiles()
	if s.Status != "Missing files: missing.png" {
		t.Fatalf("status %q", s.Status)
	}
}
