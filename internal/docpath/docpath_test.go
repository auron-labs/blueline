package docpath

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDocumentKindsMatchExtensionsInAnyCase(t *testing.T) {
	for _, c := range []struct {
		name            string
		document, isLib bool
		title           string
	}{
		{"Home.ble", true, false, "Home"},
		{"Home.BLE", true, false, "Home"},
		{"Brand.lib.ble", true, true, "Brand"},
		{"Brand.LIB.BLE", true, true, "Brand"},
		{"folder/Brand.lib.ble", true, true, "folder/Brand"},
		{"Brand.lib", false, false, "Brand.lib"},
		{"notes.txt", false, false, "notes.txt"},
	} {
		if got := IsDocument(c.name); got != c.document {
			t.Errorf("IsDocument(%q) = %v", c.name, got)
		}
		if got := IsLibrary(c.name); got != c.isLib {
			t.Errorf("IsLibrary(%q) = %v", c.name, got)
		}
		if got := Title(c.name); got != c.title {
			t.Errorf("Title(%q) = %q, want %q", c.name, got, c.title)
		}
	}
}

func TestCanonicalResolvesLinksAboveMissingFiles(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	want := filepath.Join(Canonical(target), "missing", "Home.ble")
	if got := Canonical(filepath.Join(link, "missing", "Home.ble")); got != want {
		t.Fatalf("Canonical = %s, want %s", got, want)
	}
}

func TestIsNameRefusesPathsOnEveryPlatform(t *testing.T) {
	for name, want := range map[string]bool{
		"Home": true, "My designs": true, "..Home": true,
		"": false, ".": false, "..": false, "a/b": false, `a\b`: false, "../x": false,
	} {
		if got := IsName(name); got != want {
			t.Errorf("IsName(%q) = %v, want %v", name, got, want)
		}
	}
}
