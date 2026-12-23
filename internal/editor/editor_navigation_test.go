package editor

import (
	"blueline/internal/projects"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/auron-labs/mygo"
)

func TestDocumentStateStatus(t *testing.T) {
	p := projects.Project{Name: "Music", Path: filepath.Join(string(filepath.Separator), "work", "music")}
	path := filepath.Join(p.Path, ".blueline", "library.ble")
	for _, tc := range []struct {
		name  string
		state mygo.DocumentState
		want  string
	}{
		{"saved", mygo.DocumentState{Path: path}, "Saved · music/.blueline/library.ble"},
		{"edited", mygo.DocumentState{Path: path, Edited: true}, "Edited · music/.blueline/library.ble"},
		{"conflict", mygo.DocumentState{Path: path, Edited: true, Conflict: true}, "Conflict · music/.blueline/library.ble"},
		{"missing", mygo.DocumentState{Path: path, Edited: true, Deleted: true}, "Missing · music/.blueline/library.ble"},
		{"read only", mygo.DocumentState{Path: path, ReadOnly: true}, "Read only · music/.blueline/library.ble"},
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

// renamingDocument renames its file on disk, as a mygo document does.
type renamingDocument struct {
	pathDocument
	renamed []string
}

func (d *renamingDocument) Rename(name string) error {
	to := filepath.Join(filepath.Dir(d.path), name)
	if err := os.Rename(d.path, to); err != nil {
		return fmt.Errorf("rename design file: %w", err)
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
	path := filepath.Join(dir, "core.ble")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := &renamingDocument{path: path}
	for _, name := range []string{"  home  ", "home.ble", ""} {
		if err := renameDesign(doc, name); err != nil {
			t.Fatal(err)
		}
	}
	// A design system's name.
	if err := renameDesign(doc, "theme.lib"); err == nil {
		t.Fatal("renamed a design to a design system's name")
	}
	if got := doc.renamed; len(got) != 1 || got[0] != "home.ble" {
		t.Fatalf("renamed to %q; want only home.ble", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "home.ble")); err != nil {
		t.Fatal(err)
	}
}
