package editor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpeningReportsMissingFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.pen")
	if err := os.WriteFile(path, []byte(`{"version":"2.22","children":[{"id":"image","type":"rectangle","width":10,"height":10,"fill":{"type":"image","url":"missing.png","mode":"cover"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := loadDocFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	s.reportMissingFiles()
	if s.status != "Missing files: missing.png" {
		t.Fatalf("status %q", s.status)
	}
}
