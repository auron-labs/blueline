package projects

import (
	"maquette/internal/mqt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestImportDesignConvertsPenDevFilesToNative(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	writeFiles(t, source, map[string]string{
		"assets/logo.png": "logo",
		"kit.lib.pen": `{"version":"2.22",
  "penpoc":{"schemaVersion":1,"designSystem":{"title":"Kit"}},
  "children":[{"id":"badge","type":"frame","reusable":true,"width":40,"height":40,"fill":{"type":"image","url":"assets/logo.png"}}]}`,
		"home.pen": `// a pen.dev document with a comment
{"version":"2.22","imports":{"kit":"./kit.lib.pen"},
  "penpoc":{"schemaVersion":1,"designSystemAlias":"kit"},
  "children":[{"id":"screen","type":"frame","width":100,"height":100,"fill":{"type":"image","url":"assets/logo.png"},
    "children":[{"id":"use","type":"ref","ref":"kit:badge"}]}]}`,
	})

	imported, err := ImportDesign(ps[0], filepath.Join(source, "home.pen"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(DesignDir(ps[0].Path), "home.mqt"); imported != want {
		t.Fatalf("imported to %s, want %s", imported, want)
	}
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(imported)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := mqt.Parse(f, filepath.Dir(imported))
	if err != nil {
		t.Fatalf("imported design does not load: %v", err)
	}
	if doc.Version != mqt.FormatVersion {
		t.Fatalf("version %q", doc.Version)
	}
	if doc.Maquette == nil || doc.Maquette.DesignSystemAlias != "kit" {
		t.Fatalf("metadata not carried over: %+v", doc.Maquette)
	}
	if len(doc.LibErrors()) != 0 {
		t.Fatalf("library: %v", doc.LibErrors())
	}
	if !strings.HasSuffix(doc.Imports["kit"], ".lib.mqt") {
		t.Fatalf("library import %q", doc.Imports["kit"])
	}
	if lib := doc.Library("kit"); lib == nil || lib.Maquette == nil || lib.Maquette.DesignSystem == nil || lib.Maquette.DesignSystem.Title != "Kit" {
		t.Fatal("library metadata not carried over")
	}
	fill := doc.Children[0].Props["fill"].(map[string]any)
	asset, err := doc.ResolveURI(fill["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(asset); err != nil || string(data) != "logo" {
		t.Fatalf("image not carried along: %q %v", data, err)
	}

	text, err := os.ReadFile(imported)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "penpoc") || strings.Contains(string(text), ".pen\"") {
		t.Fatalf("imported file still names the pen.dev format:\n%s", text)
	}
}

func TestImportDesignRejectsUnknownVersion(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "old.pen")
	writeFiles(t, filepath.Dir(source), map[string]string{"old.pen": `{"version":"1.0","children":[]}`})
	if _, err := ImportDesign(ps[0], source); err == nil || !strings.Contains(err.Error(), "unsupported version") {
		t.Fatalf("got %v", err)
	}
}

func TestImportDesignBringsInThePenDevFixture(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	imported, err := ImportDesign(ps[0], filepath.Join("..", "..", "fixtures", "pen", "romlin.pen"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(imported)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := mqt.Parse(f, filepath.Dir(imported))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Maquette == nil || len(doc.LibErrors()) != 0 || len(doc.Imports) == 0 {
		t.Fatalf("imported fixture: metadata %+v, library errors %v, imports %v", doc.Maquette, doc.LibErrors(), doc.Imports)
	}
	if issues := doc.Validate(); issues != nil {
		t.Fatal(issues)
	}
}
