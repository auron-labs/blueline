package projects

import (
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"testing"
)

func TestRootOf(t *testing.T) {
	root := t.TempDir()
	for path, want := range map[string]string{
		filepath.Join(root, ".blueline", "Home.ble"):          ble.CanonicalDocumentPath(root),
		filepath.Join(root, ".blueline", "drafts", "Old.ble"): ble.CanonicalDocumentPath(root),
		filepath.Join(root, "Home.ble"):                       "",
	} {
		if got, _ := RootOf(path); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
}

func TestForDocument(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".blueline"), 0o755); err != nil {
		t.Fatal(err)
	}
	registered := []Project{{Name: "Actual project", Path: root}}
	for _, path := range []string{"", filepath.Join(root, "other.ble"), filepath.Join(root, ".blueline-other", "outside.ble")} {
		if got := ForDocument(registered, path); got != nil {
			t.Fatalf("standalone %q belongs to %v", path, got)
		}
	}
	// A missing design retains its context so its recovery state is meaningful.
	missing := filepath.Join(root, ".blueline", "missing.ble")
	if got := ForDocument(registered, missing); got == nil || got.Name != "Actual project" {
		t.Fatalf("missing design context = %v", got)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument(registered, filepath.Join(alias, ".blueline", "missing.ble")); got == nil || got.Path != ble.CanonicalDocumentPath(root) {
		t.Fatalf("symlink context = %v", got)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "external.ble"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "external.ble"), filepath.Join(root, ".blueline", "linked.ble")); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument(registered, filepath.Join(root, ".blueline", "linked.ble")); got != nil {
		t.Fatalf("external symlink context = %v", got)
	}
	linkedProject := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkedProject, ".blueline")); err != nil {
		t.Fatal(err)
	}
	if got := ForDocument([]Project{{Name: "Linked designs", Path: linkedProject}}, filepath.Join(outside, "external.ble")); got == nil || got.Name != "Linked designs" {
		t.Fatalf("linked design directory context = %v", got)
	}
}
