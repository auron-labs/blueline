package editor

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"blueline/internal/session"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func htmlFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "markup", "testdata", "design.ble"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func htmlSession(t *testing.T) (*session.Session, string) { //nolint:unparam // callers only need the session
	t.Helper()
	dir := t.TempDir()
	photo, err := os.ReadFile(filepath.Join("..", "markup", "testdata", "photo.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), photo, 0o644); err != nil { //nolint:gosec // G703: test writes into t.TempDir()
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(htmlFixture(t)), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(doc)
	return s, dir
}

func TestExportHTMLWritesFiles(t *testing.T) {
	s, _ := htmlSession(t)
	out := filepath.Join(t.TempDir(), "site")
	warnings, err := s.ExportHTMLAs(out, markup.Options{Mode: markup.ModeTailwind, Scaffold: markup.ScaffoldProject, Assets: markup.AssetsFiles})
	if err != nil || len(warnings) != 0 {
		t.Fatalf("export: %v %v", warnings, err)
	}
	for _, name := range []string{"index.html", "styles.css", "input.css", "package.json", "assets/photo.png"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	single := filepath.Join(t.TempDir(), "page.html")
	if _, err := s.ExportHTMLAs(single, markup.Options{Assets: markup.AssetsFiles}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(single), "assets", "photo.png")); err != nil {
		t.Errorf("single file lacks assets beside it: %v", err)
	}
}
