package editor

import (
	"blueline/internal/ble"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"blueline/internal/render"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// libraryWithButton is a global library whose Button fills with the $primary token default.
func libraryWithButton(t *testing.T, store libraries.Store, name string) libraries.Library { //nolint:unparam // test helper kept general
	t.Helper()
	lib, err := store.CreateWith(name, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, doc, err := store.Read(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc.AddChild(nil, ble.NewNode("button", "frame", map[string]any{
		"name": "Button", "reusable": true, "width": 80, "height": 40, "fill": "$primary",
	}))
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

func readMockup(t *testing.T, path string) *ble.Document {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	d, err := ble.Parse(f, filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func pixelAt(d *ble.Document, x, y int) color.RGBA { //nolint:unparam // test helper kept general
	cache := render.NewImageCache()
	laid := d.Layout(nil)
	boxes, roots := laid.Boxes, laid.Roots
	tt := newTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, _ ui.Rect) { render.Draw(d, p, boxes, roots, nil, cache, 1) })
	}, 120, 80)
	return tt.Image().RGBAAt(x, y)
}

func TestVendoredLibraryRendersWithoutDesignSystemAndSurvivesMoveAndGlobalDelete(t *testing.T) {
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	global := libraryWithButton(t, store, "Kit")
	p := newProjectDir(t)
	vendored, err := libraries.AddToProject(p, store, global.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := writeMockup(t, p, "Home.ble")
	d := readMockup(t, path)
	ws := ble.NewWorkspace(d)
	alias, err := ws.UseLibrary(vendored.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Instantiate(alias+":button", nil, 10, 10); err != nil {
		t.Fatal(err)
	}
	if ws.Doc.Blueline != nil && ws.Doc.Blueline.DesignSystemAlias != "" {
		t.Fatalf("using a library must not set the design system: %q", ws.Doc.Blueline.DesignSystemAlias)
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
	reopened := readMockup(t, filepath.Join(projects.DesignDir(moved), "Home.ble"))
	if errs := reopened.LibErrors(); len(errs) != 0 {
		t.Fatalf("moved project lost its library: %v", errs)
	}
	if got := pixelAt(reopened, 30, 30); got != want {
		t.Fatalf("after move and global delete fill = %v, want %v", got, want)
	}
	// using the same library again reuses its alias
	again, err := ble.NewWorkspace(reopened).UseLibrary(filepath.Join(projects.DesignDir(moved), "libraries", "kit", "kit.lib.ble"))
	if err != nil || again != alias {
		t.Fatalf("second use: %q %v", again, err)
	}
}

func TestEditingVendoredLibraryKeepsSourceRevision(t *testing.T) {
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	global := libraryWithButton(t, store, "Kit")
	p := newProjectDir(t)
	vendored, err := libraries.AddToProject(p, store, global.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc := readMockup(t, vendored.Path)
	doc.AddChild(nil, ble.NewNode("extra", "frame", map[string]any{"reusable": true, "width": 10, "height": 10}))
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
	d := &dashboard{projects: []projects.Project{p}}
	d.libs = librarySection{store: store, storeReady: true}
	d.libs.refresh(true)
	tt := projectLibrariesTester(d, 800)
	if !tt.HasText("No component libraries in this project yet.") {
		t.Fatalf("empty state: %v", tt.Texts())
	}
	chooseMenuItem(t, tt, "Add library", "Add Kit")
	if !tt.HasText("Revision 2") || len(d.projectLibs.items) != 1 {
		t.Fatalf("not vendored: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "project-libraries.png")

	// a mockup that imports the library blocks removal and is named
	path := writeMockup(t, p, "Home.ble")
	ws := ble.NewWorkspace(readMockup(t, path))
	if _, err := ws.UseLibrary(d.projectLibs.items[0].Path); err != nil {
		t.Fatal(err)
	}
	data, _ := ws.Doc.Bytes()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	chooseMenuItem(t, tt, "Actions for Kit", "Remove from project")
	if !tt.HasText("Kit is used by Home; remove it from those designs first") || len(d.projectLibs.items) != 1 {
		t.Fatalf("remove not refused: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "project-libraries-in-use.png")

	// the Assets panel offers an unused copy, then groups components by library
	other := writeMockup(t, p, "Settings.ble")
	cv := newCanvas(readMockup(t, other))
	a := &editorApp{cv: cv, doc: pathDocument{other}, sidebarTab: "Assets"}
	a.nav.path, a.nav.current = other, &p
	cv.InvalidateLayout()
	at := newTester(a.view, 1440, 900)
	if err := at.Click("Use Kit"); err != nil {
		t.Fatal(err)
	}
	at.Advance(200 * time.Millisecond)
	if !at.HasText("Kit") || !at.HasText("Button") || at.HasText("Use Kit") {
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
