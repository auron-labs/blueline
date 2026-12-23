package libraries

import (
	"blueline/internal/designfile"
	"blueline/internal/projects"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func vendorFixture(t *testing.T) (projects.Project, Store, Library) {
	t.Helper()
	store := Store{Root: filepath.Join(t.TempDir(), "libraries")}
	lib, err := store.CreateWith("Kit", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib.Dir, "logo.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(projects.DesignDir(root), 0o700); err != nil {
		t.Fatal(err)
	}
	return projects.Project{Name: "P", Path: root}, store, lib
}

func TestAddLibraryVendorsCopyWithSource(t *testing.T) {
	p, store, global := vendorFixture(t)
	got, err := AddToProject(p, store, global.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Slug != "kit" || got.ID != global.ID || got.Err != nil {
		t.Fatalf("vendored %+v", got)
	}
	if _, err := os.Stat(filepath.Join(got.Dir, "logo.png")); err != nil {
		t.Fatalf("assets not copied: %v", err)
	}
	doc, err := designfile.Load(got.Path)
	if err != nil {
		t.Fatal(err)
	}
	meta := doc.ComponentLibrary()
	hash, _ := doc.ComponentLibraryHash()
	if meta.Source == nil || meta.Source.ID != global.ID || meta.Source.Revision != global.Revision ||
		meta.Source.ContentHash != global.ContentHash || meta.Source.VendoredAt.IsZero() || meta.Bindings != nil {
		t.Fatalf("source %+v bindings %v", meta.Source, meta.Bindings)
	}
	if hash != meta.Source.ContentHash {
		t.Fatalf("an untouched copy must hash like its source: %s vs %s", hash, meta.Source.ContentHash)
	}
	if sealed, _ := doc.SealComponentLibrary(); sealed {
		t.Fatal("a vendored copy must not be sealed as the global library")
	}
	if _, err := AddToProject(p, store, global.ID); err == nil || !strings.Contains(err.Error(), "already in this project") {
		t.Fatalf("duplicate add: %v", err)
	}
	designs, err := projects.DiscoverDesigns(p)
	if err != nil || len(designs) != 0 {
		t.Fatalf("vendored library listed as design: %v %v", designs, err)
	}
	// a different library whose file name collides gets a free folder
	other, err := store.CreateWith("Kit", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := AddToProject(p, store, other.ID)
	if err != nil || second.Slug != "kit-2" || filepath.Base(second.Path) != "kit-2.lib.ble" {
		t.Fatalf("collision: %+v %v", second, err)
	}
	libs, err := DiscoverVendored(p)
	if err != nil || len(libs) != 2 {
		t.Fatalf("discover: %v %v", libs, err)
	}
	// deleting the global copy leaves the project's copy readable
	if err := store.Delete(global.ID); err != nil {
		t.Fatal(err)
	}
	if libs, _ := DiscoverVendored(p); len(libs) != 2 || libs[0].Err != nil {
		t.Fatalf("project copy affected by global delete: %+v", libs)
	}
}

func TestRemoveLibraryRefusesWhileImported(t *testing.T) {
	p, store, global := vendorFixture(t)
	if _, err := AddToProject(p, store, global.ID); err != nil {
		t.Fatal(err)
	}
	design := `{"version":"1","imports":{"kit":"libraries/kit/kit.lib.ble"},"children":[]}`
	for _, name := range []string{"Home.ble", "Settings.ble"} {
		if err := os.WriteFile(filepath.Join(projects.DesignDir(p.Path), name), []byte(design), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(projects.DesignDir(p.Path), "Other.ble"), []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var inUse *InUseError
	err := RemoveFromProject(p, "kit")
	if !errors.As(err, &inUse) || strings.Join(inUse.Designs, ",") != "Home,Settings" || !strings.Contains(err.Error(), "Home, Settings") {
		t.Fatalf("remove while imported: %v", err)
	}
	if libs, _ := DiscoverVendored(p); len(libs) != 1 {
		t.Fatal("refused remove still deleted the library")
	}
	for _, name := range []string{"Home.ble", "Settings.ble"} {
		_ = os.Remove(filepath.Join(projects.DesignDir(p.Path), name))
	}
	if err := RemoveFromProject(p, "kit"); err != nil {
		t.Fatal(err)
	}
	if libs, _ := DiscoverVendored(p); len(libs) != 0 {
		t.Fatalf("not removed: %+v", libs)
	}
	if err := RemoveFromProject(p, "../x"); err == nil {
		t.Fatal("path escape accepted")
	}
}
