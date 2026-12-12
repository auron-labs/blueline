package editor

import (
	"blueline/internal/history"
	"blueline/internal/projects"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/auron-labs/mygo"
)

// movingDocument moves its own file as an open mygo document does.
type movingDocument struct {
	path          string
	edited, saved bool
}

func (d *movingDocument) Path() string { return d.path }
func (d *movingDocument) State() mygo.DocumentState {
	return mygo.DocumentState{Path: d.path, Edited: d.edited}
}
func (d *movingDocument) Save() error { d.edited, d.saved = false, true; return nil }

func (d *movingDocument) MoveTo(dir string) error {
	to := filepath.Join(dir, filepath.Base(d.path))
	if err := os.Rename(d.path, to); err != nil {
		return fmt.Errorf("move: %w", err)
	}
	d.path = to
	return nil
}

func folderProject(t *testing.T) (projects.Project, string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := projects.Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projects.CreateFolder(ps[0], "", "mobile"); err != nil {
		t.Fatal(err)
	}
	design, err := projects.CreateDesignIn(ps[0], "mobile", "Home")
	if err != nil {
		t.Fatal(err)
	}
	return ps[0], design
}

func keptVersions(t *testing.T, path string) []history.Version {
	t.Helper()
	store, err := historyStore()
	if err != nil {
		t.Fatal(err)
	}
	versions, err := store.List(path)
	if err != nil {
		t.Fatal(err)
	}
	return versions
}

func TestRenameProjectFolderMovesOpenDesignsAndHistory(t *testing.T) {
	p, design := folderProject(t)
	recordVersion(design, []byte("earlier"), history.Autosaved)
	doc := &movingDocument{path: design, edited: true}
	if err := renameProjectFolder(p, "mobile", "phone", []*movingDocument{doc}); err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(projects.DesignDir(p.Path), "phone", "Home.ble")
	if doc.path != renamed || !doc.saved {
		t.Fatalf("document at %s, saved %v", doc.path, doc.saved)
	}
	if _, err := os.Stat(renamed); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(design)); !os.IsNotExist(err) {
		t.Fatalf("old folder left behind: %v", err)
	}
	if len(keptVersions(t, renamed)) != 1 {
		t.Fatal("history did not follow the design")
	}
}

func TestDeleteProjectFolderKeepsFinalVersions(t *testing.T) {
	p, design := folderProject(t)
	if err := deleteProjectFolder(p, "mobile"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(design); !os.IsNotExist(err) {
		t.Fatalf("design not deleted: %v", err)
	}
	if v := keptVersions(t, design); len(v) != 1 || v[0].Reason != history.BeforeDelete {
		t.Fatalf("final version not kept: %+v", v)
	}
}
