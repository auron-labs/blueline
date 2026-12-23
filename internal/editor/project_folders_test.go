package editor

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"bytes"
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
	store, err := history.DefaultStore()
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
	if _, err := renameProjectFolder(p, "mobile", "phone", []*movingDocument{doc}); err != nil {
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

func TestEarlierVersionsOfAMovedDesignFindTheirFiles(t *testing.T) {
	p, _ := folderProject(t)
	root := projects.DesignDir(p.Path)
	write := func(rel string, data []byte) string {
		t.Helper()
		file := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	system, err := ble.NewDesignSystem("Brand").Bytes()
	if err != nil {
		t.Fatal(err)
	}
	brand := write("Brand.lib.ble", system)
	write("web/Kit.lib.ble", system)
	write("assets/old.png", []byte("png"))
	// The design in use has dropped the image, so moving it leaves that behind.
	earlier := []byte(`{"version":"1","imports":{"system":"../Brand.lib.ble","kit":"Kit.lib.ble"},"children":[{"type":"frame","id":"f","fill":{"type":"image","url":"../assets/old.png"}}]}`)
	design := write("web/Pay.ble", []byte(`{"version":"1","children":[]}`))
	recordVersion(design, earlier, history.Autosaved)
	doc := &movingDocument{path: design}
	shown := &harnessDocument{state: mygo.DocumentState{Path: design}}
	empty, _ := ble.NewDocument().Bytes()
	beforeOpening := versionBeforeOpening(shown, empty)
	check := func(design string, data []byte, err error, kit string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(design)
		doc, err := ble.Parse(bytes.NewReader(data), dir)
		if err != nil {
			t.Fatal(err)
		}
		if !doc.ImportsPath(brand) || !doc.ImportsPath(filepath.Join(root, kit)) {
			t.Fatalf("imports from %s: %v", dir, doc.Imports)
		}
		value, _ := doc.Find("f").Get("fill")
		fill, _ := value.(map[string]any)
		url, _ := fill["url"].(string)
		if image, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(url))); err != nil || string(image) != "png" {
			t.Fatalf("image %q from %s: %v", url, dir, err)
		}
	}

	// Alone into a deeper folder: the design system beside it stays behind.
	deeper := filepath.Join(root, "mobile", "flows")
	if err := os.MkdirAll(deeper, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := doc.MoveTo(deeper); err != nil {
		t.Fatal(err)
	}
	moveVersions(design, doc.path)
	shown.state.Path = doc.path
	data, err := readVersion(doc.path, keptVersions(t, doc.path)[0])
	check(doc.path, data, err, "web/Kit.lib.ble")
	// A comparison chosen before the move reads the version after it.
	data, err = beforeOpening.read()
	check(doc.path, data, err, "web/Kit.lib.ble")

	// With its folder renamed, what was in the folder came along.
	write("sales/Kit.lib.ble", system)
	write("sales/assets/old.png", []byte("png"))
	sibling := write("sales/Home.ble", []byte(`{"version":"1","children":[]}`))
	recordVersion(sibling, bytes.ReplaceAll(earlier, []byte("../assets/"), []byte("assets/")), history.Autosaved)
	if _, err := renameProjectFolder[*movingDocument](p, "sales", "shop", nil); err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(root, "shop", "Home.ble")
	data, err = readVersion(renamed, keptVersions(t, renamed)[0])
	check(renamed, data, err, "shop/Kit.lib.ble")

	// Then moved out on its own: the names start at the renamed folder.
	alone := &movingDocument{path: renamed}
	if err := alone.MoveTo(deeper); err != nil {
		t.Fatal(err)
	}
	moveVersions(renamed, alone.path)
	data, err = readVersion(alone.path, keptVersions(t, alone.path)[0])
	check(alone.path, data, err, "shop/Kit.lib.ble")
}

func TestDeleteProjectFolderKeepsFinalVersions(t *testing.T) {
	p, design := folderProject(t)
	if err := newShell().deleteProjectFolder(p, "mobile"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(design); !os.IsNotExist(err) {
		t.Fatalf("design not deleted: %v", err)
	}
	if v := keptVersions(t, design); len(v) != 1 || v[0].Reason != history.BeforeDelete {
		t.Fatalf("final version not kept: %+v", v)
	}
}
