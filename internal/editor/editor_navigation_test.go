package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"penpoc/internal/projects"
)

func TestProjectForDocument(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".pen"), 0755); err != nil {
		t.Fatal(err)
	}
	registered := []projects.Project{{Name: "Actual project", Path: root}}
	for _, path := range []string{"", filepath.Join(root, "other.pen"), filepath.Join(root, ".pen-other", "outside.pen")} {
		if got := projectForDocument(registered, path); got != nil {
			t.Fatalf("standalone %q belongs to %v", path, got)
		}
	}
	// A missing design retains its context so its recovery state is meaningful.
	missing := filepath.Join(root, ".pen", "missing.pen")
	if got := projectForDocument(registered, missing); got == nil || got.Name != "Actual project" {
		t.Fatalf("missing design context = %v", got)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if got := projectForDocument(registered, filepath.Join(alias, ".pen", "missing.pen")); got == nil || got.Path != canonicalDocumentPath(root) {
		t.Fatalf("symlink context = %v", got)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "external.pen"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "external.pen"), filepath.Join(root, ".pen", "linked.pen")); err != nil {
		t.Fatal(err)
	}
	if got := projectForDocument(registered, filepath.Join(root, ".pen", "linked.pen")); got != nil {
		t.Fatalf("external symlink context = %v", got)
	}
	linkedProject := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkedProject, ".pen")); err != nil {
		t.Fatal(err)
	}
	if got := projectForDocument([]projects.Project{{Name: "Linked designs", Path: linkedProject}}, filepath.Join(outside, "external.pen")); got == nil || got.Name != "Linked designs" {
		t.Fatalf("linked design directory context = %v", got)
	}
}

func TestDocumentStateStatus(t *testing.T) {
	p := projects.Project{Name: "Music", Path: filepath.Join(string(filepath.Separator), "work", "music")}
	path := filepath.Join(p.Path, ".pen", "library.pen")
	for _, tc := range []struct {
		name  string
		state mygo.DocumentState
		want  string
	}{
		{"saved", mygo.DocumentState{Path: path}, "Saved · music/.pen/library.pen"},
		{"edited", mygo.DocumentState{Path: path, Edited: true}, "Edited · music/.pen/library.pen"},
		{"conflict", mygo.DocumentState{Path: path, Edited: true, Conflict: true}, "Conflict · music/.pen/library.pen"},
		{"missing", mygo.DocumentState{Path: path, Edited: true, Deleted: true}, "Missing · music/.pen/library.pen"},
		{"read only", mygo.DocumentState{Path: path, ReadOnly: true}, "Read only · music/.pen/library.pen"},
		{"draft", mygo.DocumentState{}, "Unsaved draft"},
		{"edited draft", mygo.DocumentState{Edited: true}, "Edited"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := documentStateStatus(tc.state, &p); got != tc.want {
				t.Fatalf("status=%q, want %q", got, tc.want)
			}
		})
	}
	if got := documentStateStatus(mygo.DocumentState{Path: path}, nil); got != "Saved · "+filepath.ToSlash(path) {
		t.Fatalf("standalone status=%q", got)
	}
}

func TestNavigationStandaloneAndProjectSwitcher(t *testing.T) {
	a := &editorApp{nav: editorNavigation{projects: []projects.Project{{Name: "Actual project", Path: "/work/actual"}}}}
	tt := ui.NewTester(func(c *ui.Context) {
		applyAppearance(c)
		ui.Column(c).Fill().Children(func() { a.documentbar(c); a.projectNavigation(c); a.projectFooter(c) })
	}, 900, 500)
	if !tt.HasText("This document is outside a registered project.") {
		t.Fatalf("standalone context missing: %v", tt.Texts())
	}
	if err := tt.Click("Switch project"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Actual project") || !tt.HasText("/work/actual") || !tt.HasText("All projects") || !tt.HasText("Add project…") {
		t.Fatalf("switcher does not show real projects/actions: %v", tt.Texts())
	}
	if err := tt.Click("Switch project"); err != nil {
		t.Fatal(err)
	}
	if a.nav.switcher {
		t.Fatal("switcher did not close")
	}
}

func TestNavListHeightSnapsToWholeRows(t *testing.T) {
	d := make([]projects.Design, 17)
	if got := navListHeight(d); got != navMaxRows*navRowHeight-1 {
		t.Fatalf("height %v; want %d (eight whole rows)", got, navMaxRows*navRowHeight-1)
	}
	if got := navListHeight(d[:2]); got != 2*navRowHeight-1 {
		t.Fatalf("height %v; want two rows", got)
	}
}

func TestProjectCountPluralises(t *testing.T) {
	if projectCount(1) != "1 project" || projectCount(2) != "2 projects" || projectCount(0) != "0 projects" {
		t.Fatal("bad pluralisation")
	}
}
