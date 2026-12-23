package libraries

import (
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readDoc(t *testing.T, s Store, id string) *ble.Document {
	t.Helper()
	_, doc, err := s.Read(id)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestCreateListReadDelete(t *testing.T) {
	s := Store{Root: filepath.Join(t.TempDir(), "libraries")}
	if libs, err := s.List(); err != nil || len(libs) != 0 {
		t.Fatalf("missing store: %v %v", libs, err)
	}
	lib, err := s.CreateWith("Shadcn Kit", nil)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(lib.Path) != "shadcn-kit.lib.ble" || lib.Revision != 1 || lib.ContentHash == "" || lib.Contract != 3 {
		t.Fatalf("created %+v", lib)
	}
	doc := readDoc(t, s, lib.ID)
	for _, token := range doc.ComponentLibrary().Contract {
		if v := doc.Variables[token.Name]; v == nil || v.Type != token.Type {
			t.Fatalf("contract token %s has no matching variable", token.Name)
		}
	}
	// a fresh store value stands in for an app restart
	libs, err := Store{Root: s.Root}.List()
	if err != nil || len(libs) != 1 || libs[0].ID != lib.ID || libs[0].Name != "Shadcn Kit" {
		t.Fatalf("list: %+v %v", libs, err)
	}
	if err := s.Delete(lib.ID); err != nil {
		t.Fatal(err)
	}
	if libs, _ := s.List(); len(libs) != 0 {
		t.Fatalf("not deleted: %+v", libs)
	}
	// Only the form ids are created in names a folder: on a case-insensitive
	// volume another spelling would reach the same library.
	for _, id := range []string{"../escape", strings.ToUpper(lib.ID), "{" + lib.ID + "}", "urn:uuid:" + lib.ID} {
		if _, _, err := s.Read(id); err == nil || !strings.Contains(err.Error(), "invalid library id") {
			t.Fatalf("id %q: %v, want it refused", id, err)
		}
	}
	if _, err := s.CreateWith("  ", nil); err == nil {
		t.Fatal("blank name accepted")
	}
}

func TestSaveBumpsRevisionOnlyOnRealChange(t *testing.T) {
	s := Store{Root: t.TempDir()}
	lib, err := s.CreateWith("Kit", nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := readDoc(t, s, lib.ID)
	if err := Save(lib.Path, doc); err != nil {
		t.Fatal(err)
	}
	same, _, _ := s.Read(lib.ID)
	if same.Revision != 1 || same.ContentHash != lib.ContentHash {
		t.Fatalf("no-op save changed %d %s", same.Revision, same.ContentHash)
	}

	doc.AddChild(nil, ble.NewNode("button", "frame", map[string]any{"name": "Button", "reusable": true, "width": 120., "height": 40., "fill": "$primary", "cornerRadius": "$radius"}))
	if err := doc.AddContractToken("accent", "color", "Accent", "#FF8800"); err != nil {
		t.Fatal(err)
	}
	if err := Save(lib.Path, doc); err != nil {
		t.Fatal(err)
	}
	if err := Save(lib.Path, doc); err != nil {
		t.Fatal(err)
	}
	got, reopened, _ := s.Read(lib.ID)
	if got.Revision != 2 || got.ContentHash == lib.ContentHash || got.Contract != 4 {
		t.Fatalf("after change: %+v", got)
	}
	if reopened.Variables["accent"] == nil || reopened.Find("button") == nil {
		t.Fatal("content lost on reopen")
	}
}

func TestExportImport(t *testing.T) {
	src := Store{Root: t.TempDir()}
	lib, err := src.CreateWith("Kit", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(lib.Dir, "images"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib.Dir, "images", "logo.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "kit")
	if err := src.Export(lib.ID, out); err != nil {
		t.Fatal(err)
	}
	if err := src.Export(lib.ID, out); err == nil {
		t.Fatal("export overwrote an existing folder")
	}
	dst := Store{Root: filepath.Join(t.TempDir(), "libraries")}
	got, err := dst.Import(out)
	if err != nil || got.ID != lib.ID || got.Revision != lib.Revision || got.ContentHash != lib.ContentHash {
		t.Fatalf("import: %+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(got.Dir, "images", "logo.png")); err != nil {
		t.Fatal("asset not imported")
	}
	if _, err := dst.Import(out); err == nil {
		t.Fatal("duplicate import accepted")
	}
	if _, err := dst.Import(t.TempDir()); err == nil {
		t.Fatal("empty folder imported")
	}
}
