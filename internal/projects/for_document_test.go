package projects

import (
	"blueline/internal/docpath"
	"os"
	"path/filepath"
	"testing"
)

func TestRootOf(t *testing.T) {
	root := t.TempDir()
	for path, want := range map[string]string{
		filepath.Join(root, ".blueline", "Home.ble"):          docpath.Canonical(root),
		filepath.Join(root, ".blueline", "drafts", "Old.ble"): docpath.Canonical(root),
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
	if got := ForDocument(registered, filepath.Join(alias, ".blueline", "missing.ble")); got == nil || got.Path != docpath.Canonical(root) {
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

func TestRootOfDir(t *testing.T) {
	mkdir := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	project := t.TempDir()
	mkdir(filepath.Join(project, ".blueline"))
	repo := t.TempDir()
	mkdir(filepath.Join(repo, ".git"))
	if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	registered, _, err := Register(nil, "Site", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	mkdir(filepath.Join(home, ".blueline", "socket"))

	for name, c := range map[string]struct{ dir, want string }{
		"inside a project":                             {mkdir(filepath.Join(project, "src", "ui")), project},
		"inside a git repository":                      {mkdir(filepath.Join(repo, "src")), repo},
		"a project before its first design":            {mkdir(filepath.Join(registered[0].Path, "src")), registered[0].Path},
		"under home, whose .blueline holds no designs": {mkdir(filepath.Join(home, "Code", "app")), ""},
	} {
		if got := RootOfDir(c.dir); got != c.want {
			t.Errorf("%s: RootOfDir(%s) = %q, want %q", name, c.dir, got, c.want)
		}
	}
}
