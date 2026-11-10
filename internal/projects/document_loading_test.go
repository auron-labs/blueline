package projects

import (
	"errors"
	"os"
	"path/filepath"
	"penpoc/internal/pen"
	"strings"
	"testing"
)

func TestDiscoveryRejectsMalformedAndCyclicDesigns(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".pen")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"null.pen": `{"version":"2.22","children":[null]}`,
		"a.pen":    `{"version":"2.22","imports":{"b":"b.pen"},"children":[]}`,
		"b.pen":    `{"version":"2.22","imports":{"a":"a.pen"},"children":[]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	designs, err := DiscoverDesigns(Project{Path: root})
	if err != nil || len(designs) != 3 {
		t.Fatalf("discovery: %v, %v", designs, err)
	}
	for _, design := range designs {
		if design.Err == nil {
			t.Fatalf("malformed design %s was accepted", design.Name)
		}
		if design.Name == "null" {
			if !strings.Contains(design.Err.Error(), "null node") {
				t.Fatal(design.Err)
			}
		} else if !errors.Is(design.Err, pen.ErrCyclicImport) {
			t.Fatal(design.Err)
		}
	}
}
