package projects

import (
	"os"
	"path/filepath"
	"penpoc/internal/pen"
	"testing"
)

func TestForDocument(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".pen"), 0o755); err != nil {
		t.Fatal(err)
	}
	registered := []Project{{Name: "Actual project", Path: root}}
	for _, path := range []string{"", filepath.Join(root, "other.pen"), filepath.Join(root, ".pen-other", "outside.pen")} {
		if got := ForDocument(registered, path); got != nil {
			t.Fatalf("standalone %q belongs to %v", path, got)
		}
	}
	// A missing design retains its context so its recovery state is meaningful.
	missing := filepath.Join(root, ".pen", "missing.pen")
	if got := ForDocument(registered, missing); got == nil || got.Name != "Actual project" {
		t.Fatalf("missing design context = %v", got)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument(registered, filepath.Join(alias, ".pen", "missing.pen")); got == nil || got.Path != pen.CanonicalDocumentPath(root) {
		t.Fatalf("symlink context = %v", got)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "external.pen"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "external.pen"), filepath.Join(root, ".pen", "linked.pen")); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument(registered, filepath.Join(root, ".pen", "linked.pen")); got != nil {
		t.Fatalf("external symlink context = %v", got)
	}
	linkedProject := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkedProject, ".pen")); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument([]Project{{Name: "Linked designs", Path: linkedProject}}, filepath.Join(outside, "external.pen")); got == nil || got.Name != "Linked designs" {
		t.Fatalf("linked design directory context = %v", got)
	}
}
