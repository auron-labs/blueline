package editor

import (
	"maquette/internal/projects"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestDocumentStateStatus(t *testing.T) {
	p := projects.Project{Name: "Music", Path: filepath.Join(string(filepath.Separator), "work", "music")}
	path := filepath.Join(p.Path, ".maquette", "library.mqt")
	for _, tc := range []struct {
		name  string
		state mygo.DocumentState
		want  string
	}{
		{"saved", mygo.DocumentState{Path: path}, "Saved · music/.maquette/library.mqt"},
		{"edited", mygo.DocumentState{Path: path, Edited: true}, "Edited · music/.maquette/library.mqt"},
		{"conflict", mygo.DocumentState{Path: path, Edited: true, Conflict: true}, "Conflict · music/.maquette/library.mqt"},
		{"missing", mygo.DocumentState{Path: path, Edited: true, Deleted: true}, "Missing · music/.maquette/library.mqt"},
		{"read only", mygo.DocumentState{Path: path, ReadOnly: true}, "Read only · music/.maquette/library.mqt"},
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

// renamingDocument renames its file on disk, as a mygo document does.
type renamingDocument struct {
	pathDocument
	renamed []string
}

func (d *renamingDocument) Rename(name string) error {
	to := filepath.Join(filepath.Dir(d.path), name)
	if err := os.Rename(d.path, to); err != nil {
		return err
	}
	d.path = to
	d.renamed = append(d.renamed, name)
	return nil
}

func (d *renamingDocument) State() mygo.DocumentState {
	return mygo.DocumentState{Name: filepath.Base(d.path), Path: d.path}
}

func TestRenameDesignKeepsPenExtensionAndSkipsNoChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "core.mqt")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &editorApp{}
	doc := &renamingDocument{pathDocument: pathDocument{path: path}}
	a.renameDesign(doc, "  home  ")
	a.renameDesign(doc, "home.mqt")
	a.renameDesign(doc, "")
	if got := doc.renamed; len(got) != 1 || got[0] != "home.mqt" {
		t.Fatalf("renamed to %q; want only home.mqt", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "home.mqt")); err != nil {
		t.Fatal(err)
	}
}
