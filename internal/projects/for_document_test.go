package projects

import (
	"maquette/internal/mqt"
	"os"
	"path/filepath"
	"testing"
)

func TestForDocument(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".maquette"), 0o755); err != nil {
		t.Fatal(err)
	}
	registered := []Project{{Name: "Actual project", Path: root}}
	for _, path := range []string{"", filepath.Join(root, "other.mqt"), filepath.Join(root, ".maquette-other", "outside.mqt")} {
		if got := ForDocument(registered, path); got != nil {
			t.Fatalf("standalone %q belongs to %v", path, got)
		}
	}
	// A missing design retains its context so its recovery state is meaningful.
	missing := filepath.Join(root, ".maquette", "missing.mqt")
	if got := ForDocument(registered, missing); got == nil || got.Name != "Actual project" {
		t.Fatalf("missing design context = %v", got)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument(registered, filepath.Join(alias, ".maquette", "missing.mqt")); got == nil || got.Path != mqt.CanonicalDocumentPath(root) {
		t.Fatalf("symlink context = %v", got)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "external.mqt"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "external.mqt"), filepath.Join(root, ".maquette", "linked.mqt")); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument(registered, filepath.Join(root, ".maquette", "linked.mqt")); got != nil {
		t.Fatalf("external symlink context = %v", got)
	}
	linkedProject := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkedProject, ".maquette")); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument([]Project{{Name: "Linked designs", Path: linkedProject}}, filepath.Join(outside, "external.mqt")); got == nil || got.Name != "Linked designs" {
		t.Fatalf("linked design directory context = %v", got)
	}
}
