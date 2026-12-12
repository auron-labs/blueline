package editor

import (
	"blueline/internal/ble"
	"blueline/internal/libraries"
	"blueline/internal/libraries/seed"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func TestDashboardLibraries(t *testing.T) {
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "light"
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	var opened string
	d := &dashboard{}
	d.libs = librarySection{store: store, storeReady: true, open: func(path string) error { opened = path; return nil }}
	d.libs.refresh(true)
	tt := librariesTester(d, 1200, 800)
	if !tt.HasText("Component libraries") || !tt.HasText("No component libraries yet. Build one once, use it in any project.") {
		t.Fatalf("empty state: %v", tt.Texts())
	}
	if err := tt.Click("New library"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	replaceCatalogueInput(t, tt, "Library name", "Shadcn")
	if err := tt.Click("Create library"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	libs, err := store.List()
	if err != nil || len(libs) != 1 || libs[0].Name != "Shadcn" || opened != libs[0].Path {
		t.Fatalf("created %+v opened %q err %v", libs, opened, err)
	}
	if !tt.HasText("Shadcn") || !tt.HasText("Revision 1") || !tt.HasText("3 tokens") {
		t.Fatalf("library not listed: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "dashboard-libraries.png")

	d.libs.deleteOpen, d.libs.deleteTarget = true, libs[0]
	settle(tt)
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("Delete library"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if libs, _ := store.List(); len(libs) != 0 || !tt.HasText("No component libraries yet. Build one once, use it in any project.") {
		t.Fatalf("not deleted: %+v %v", libs, tt.Texts())
	}
}

func TestCatalogueContractEditor(t *testing.T) {
	lib := ble.NewComponentLibrary("0b0b0b0b-0b0b-4b0b-8b0b-0b0b0b0b0b0b", "Kit")
	a, tt := newCatalogueTester(t, lib, 1440, 1500)
	if err := tt.Click("Contract"); err != nil {
		t.Fatal(err)
	}
	replaceCatalogueInput(t, tt, "New contract token name", "accent")
	if err := tt.Click("Add contract token"); err != nil {
		t.Fatal(err)
	}
	if lib := a.cv.Doc.ComponentLibrary(); len(lib.Contract) != 4 || a.cv.Doc.Variables["accent"] == nil || a.cv.Doc.Variables["accent"].Type != "number" {
		t.Fatalf("token not added with its variable: %+v", a.cv.Doc.ComponentLibrary().Contract)
	}
	saveLibraryShot(t, tt, "catalogue-contract.png")
	if err := tt.Click("Remove accent from contract"); err != nil {
		t.Fatal(err)
	}
	if len(a.cv.Doc.ComponentLibrary().Contract) != 3 || a.cv.Doc.Variables["accent"] == nil {
		t.Fatal("remove must keep the variable")
	}
	if err := tt.Click("Delete token radius"); err != nil {
		t.Fatal(err)
	}
	if len(a.cv.Doc.ComponentLibrary().Contract) != 2 || a.cv.Doc.Variables["radius"] != nil {
		t.Fatal("delete must drop the variable")
	}
	// an ordinary design system has no contract section
	plain, ptt := newCatalogueTester(t, ble.NewDesignSystem("Plain"), 1440, 900)
	if ptt.HasText("Contract") || len(plain.catalogueSectionNames()) != len(catalogueSections) {
		t.Fatal("plain design system shows a contract section")
	}
}

func saveLibraryShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("BLUELINE_LIBRARY_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name)) //nolint:gosec // G703: artifact file under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardOffersEachStarterLibraryOnce(t *testing.T) {
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "light"
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}
	d := &dashboard{}
	d.libs = librarySection{store: store, storeReady: true}
	d.libs.refresh(true)
	tt := librariesTester(d, 1200, 800)
	for _, starter := range seed.Starters {
		if !tt.HasText("Add " + starter.Name) {
			t.Fatalf("no offer for %s: %v", starter.Name, tt.Texts())
		}
	}
	saveLibraryShot(t, tt, "dashboard-starter-offer.png")
	if err := tt.Click("Add " + seed.UIArc.Name); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	libs, err := store.List()
	if err != nil || len(libs) != 1 || libs[0].ID != seed.UIArc.ID || libs[0].Revision != 1 {
		t.Fatalf("installed %+v, %v", libs, err)
	}
	if tt.HasText("Add "+seed.UIArc.Name) || !tt.HasText(seed.UIArc.Name) || !tt.HasText("Add "+seed.Shadcn.Name) {
		t.Fatalf("only the installed starter's offer must go: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "dashboard-starter-installed.png")
}

// librariesTester shows Home's Libraries section with its dialogs.
func librariesTester(d *dashboard, width, height int) *ui.Tester {
	return newTester(func() {
		applyAppearance()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Children(func() { d.librariesSection() })
		d.newLibraryDialog()
		d.deleteLibraryDialog()
	}, float32(width), float32(height))
}

// projectLibrariesTester shows the libraries of the dashboard's first project,
// as its Libraries dialog does.
func projectLibrariesTester(d *dashboard, height int) *ui.Tester {
	return newTester(func() {
		applyAppearance()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Children(func() { d.projectLibrariesView(d.projects[0]) })
	}, 1280, float32(height))
}
