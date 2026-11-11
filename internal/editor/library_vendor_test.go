package editor

import (
	"image/color"
	"maquette/internal/libraries"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/render"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// libraryWithButton is a global library whose Button fills with the $primary token default.
func libraryWithButton(t *testing.T, store libraries.Store, name string) libraries.Library {
	t.Helper()
	lib, err := store.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	_, doc, err := store.Read(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc.AddChild(nil, &mqt.Node{ID: "button", Type: "frame", Props: map[string]any{
		"name": "Button", "reusable": true, "width": 80, "height": 40, "fill": "$primary",
	}})
	if err := libraries.Save(lib.Path, doc); err != nil {
		t.Fatal(err)
	}
	lib, _, err = store.Read(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func newProjectDir(t *testing.T) projects.Project {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(projects.DesignDir(root), 0o700); err != nil {
		t.Fatal(err)
	}
	return projects.Project{Name: "Acme", Path: root}
}

func writeMockup(t *testing.T, p projects.Project, name string) string {
	t.Helper()
	path := filepath.Join(projects.DesignDir(p.Path), name)
	if err := os.WriteFile(path, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readMockup(t *testing.T, path string) *mqt.Document {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := mqt.Parse(f, filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func pixelAt(d *mqt.Document, x, y int) color.RGBA {
	cache := render.NewImageCache()
	laid := d.Layout(nil)
	boxes, roots := laid.Boxes, laid.Roots
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Draw(func(p *ui.Painter, _ ui.Rect) { render.Draw(d, p, boxes, roots, nil, cache, 1) })
	}, 120, 80)
	return tt.Image().RGBAAt(x, y)
}

func TestVendoredLibraryRendersWithoutDesignSystemAndSurvivesMoveAndGlobalDelete(t *testing.T) {
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	global := libraryWithButton(t, store, "Kit")
	p := newProjectDir(t)
	vendored, err := projects.AddLibrary(p, store, global.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := writeMockup(t, p, "Home.mqt")
	d := readMockup(t, path)
	ws := mqt.NewWorkspace(d)
	alias, err := ws.UseLibrary(vendored.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Instantiate(alias+":button", nil, 10, 10); err != nil {
		t.Fatal(err)
	}
	if ws.Doc.Maquette != nil && ws.Doc.Maquette.DesignSystemAlias != "" {
		t.Fatalf("using a library must not set the design system: %q", ws.Doc.Maquette.DesignSystemAlias)
	}
	want := color.RGBA{0x25, 0x63, 0xEB, 0xFF}
	if got := pixelAt(ws.Doc, 30, 30); got != want {
		t.Fatalf("library default fill = %v, want %v", got, want)
	}
	data, err := ws.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := store.Delete(global.ID); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Rename(p.Path, moved); err != nil {
		t.Fatal(err)
	}
	reopened := readMockup(t, filepath.Join(projects.DesignDir(moved), "Home.mqt"))
	if errs := reopened.LibErrors(); len(errs) != 0 {
		t.Fatalf("moved project lost its library: %v", errs)
	}
	if got := pixelAt(reopened, 30, 30); got != want {
		t.Fatalf("after move and global delete fill = %v, want %v", got, want)
	}
	// using the same library again reuses its alias
	again, err := mqt.NewWorkspace(reopened).UseLibrary(filepath.Join(projects.DesignDir(moved), "libraries", "kit", "kit.lib.mqt"))
	if err != nil || again != alias {
		t.Fatalf("second use: %q %v", again, err)
	}
}

func TestEditingVendoredLibraryKeepsSourceRevision(t *testing.T) {
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	global := libraryWithButton(t, store, "Kit")
	p := newProjectDir(t)
	vendored, err := projects.AddLibrary(p, store, global.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc := readMockup(t, vendored.Path)
	doc.AddChild(nil, &mqt.Node{ID: "extra", Type: "frame", Props: map[string]any{"reusable": true, "width": 10, "height": 10}})
	snapshot := sealedSnapshot(doc)
	meta := snapshot.ComponentLibrary()
	hash, _ := snapshot.ComponentLibraryHash()
	if meta.Revision != global.Revision || meta.ContentHash != global.ContentHash || hash == meta.Source.ContentHash {
		t.Fatalf("vendored edit was sealed: revision %d hash %s; local hash %s", meta.Revision, meta.ContentHash, hash)
	}
}

func TestProjectLibrariesDashboardAndAssets(t *testing.T) {
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "light"
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	libraryWithButton(t, store, "Kit")
	p := newProjectDir(t)
	d := &dashboard{projects: []projects.Project{p}, projectIndex: 0}
	d.libs = librarySection{store: store, storeReady: true}
	d.libs.refresh(true)
	tt := ui.NewTester(d.projectsView, 1280, 800)
	if !tt.HasText("No component libraries in this project. Add one below; the project keeps its own copy.") {
		t.Fatalf("empty state: %v", tt.Texts())
	}
	if err := tt.Click("Add Kit"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("Copy of revision 2 · .maquette/libraries/kit") || tt.HasText("Add Kit") {
		t.Fatalf("not vendored: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "project-libraries.png")

	// a mockup that imports the library blocks removal and is named
	path := writeMockup(t, p, "Home.mqt")
	ws := mqt.NewWorkspace(readMockup(t, path))
	if _, err := ws.UseLibrary(d.projectLibs.items[0].Path); err != nil {
		t.Fatal(err)
	}
	data, _ := ws.Doc.Bytes()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Remove Kit from project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("Kit is used by Home; remove it from those designs first") || len(d.projectLibs.items) != 1 {
		t.Fatalf("remove not refused: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "project-libraries-in-use.png")

	// the Assets panel offers an unused copy, then groups components by library
	other := writeMockup(t, p, "Settings.mqt")
	cv := newCanvas(readMockup(t, other))
	a := &editorApp{cv: cv, doc: pathDocument{other}, sidebarTab: "Assets"}
	a.nav.path, a.nav.current = other, &p
	cv.InvalidateLayout()
	at := ui.NewTester(a.view, 1440, 900)
	if err := at.Click("Use Kit"); err != nil {
		t.Fatal(err)
	}
	at.Advance(200 * time.Millisecond)
	if !at.HasText("Kit") || !at.HasText("◇ Button") || at.HasText("Use Kit") {
		t.Fatalf("assets not grouped by library: %v", at.Texts())
	}
	saveLibraryShot(t, at, "assets-by-library.png")
}

func TestProjectLibrariesRescanClearsAnEarlierScanError(t *testing.T) {
	dir := t.TempDir()
	missing := projects.Project{Path: filepath.Join(dir, "gone")}
	var l projectLibraries
	l.refresh(missing, true)
	if l.err == "" {
		t.Fatal("scanning a missing project folder reported no error")
	}
	l.refresh(projects.Project{Path: dir}, true)
	if l.err != "" {
		t.Errorf("error after a successful rescan = %q, want none", l.err)
	}
}
