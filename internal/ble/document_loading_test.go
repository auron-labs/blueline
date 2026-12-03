package ble

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeReaderPreservesRelativeLibraries(t *testing.T) {
	dir := t.TempDir()
	library := `{"version":"1","children":[{"id":"button","type":"frame","reusable":true,"width":120,"height":40}]}`
	design := `{"version":"1","imports":{"ui":"library.lib.ble"},"children":[{"id":"instance","type":"ref","ref":"ui:button"}]}`
	for name, data := range map[string]string{"library.lib.ble": library, "design.ble": design} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(filepath.Join(dir, "design.ble"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	// MyGo's Read callback supplies an *os.File without a separate path argument.
	doc, err := Parse(f, "")
	if err != nil {
		t.Fatal(err)
	}
	doc.SetDir(dir)
	if doc.Find("ui:button") == nil || doc.Library("ui") == nil {
		t.Fatal("opening the editor discarded the imported component")
	}
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}
}
