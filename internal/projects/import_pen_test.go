package projects

import (
	"blueline/internal/ble"
	"bytes"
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
	if want := filepath.Join(DesignDir(ps[0].Path), "home.ble"); imported != want {
		t.Fatalf("imported to %s, want %s", imported, want)
	}
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(imported)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := ble.Parse(f, filepath.Dir(imported))
	if err != nil {
		t.Fatalf("imported design does not load: %v", err)
	}
	if doc.Version != ble.FormatVersion {
		t.Fatalf("version %q", doc.Version)
	}
	if doc.Blueline == nil || doc.Blueline.DesignSystemAlias != "kit" {
		t.Fatalf("metadata not carried over: %+v", doc.Blueline)
	}
	if len(doc.LibErrors()) != 0 {
		t.Fatalf("library: %v", doc.LibErrors())
	}
	if !strings.HasSuffix(doc.Imports["kit"], ".lib.ble") {
		t.Fatalf("library import %q", doc.Imports["kit"])
	}
	if lib := doc.Library("kit"); lib == nil || lib.Blueline == nil || lib.Blueline.DesignSystem == nil || lib.Blueline.DesignSystem.Title != "Kit" {
		t.Fatal("library metadata not carried over")
	}
	fill := doc.Children[0].Value("fill").(map[string]any)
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
	defer func() { _ = f.Close() }()
	doc, err := ble.Parse(f, filepath.Dir(imported))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Blueline == nil || len(doc.LibErrors()) != 0 || len(doc.Imports) == 0 {
		t.Fatalf("imported fixture: metadata %+v, library errors %v, imports %v", doc.Blueline, doc.LibErrors(), doc.Imports)
	}
	if issues := doc.Validate(); issues != nil {
		t.Fatal(issues)
	}
}

func nodeIDs(doc *ble.Document) []string {
	var ids []string
	doc.EachNode(func(n *ble.Node) bool { ids = append(ids, n.ID); return true })
	return ids
}

func TestImportDesignRepairsDuplicatePenIDs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	writeFiles(t, source, map[string]string{
		"kit.lib.pen": `{"version":"2.22","penpoc":{"schemaVersion":1,"designSystem":{"title":"Kit"}},
  "children":[{"id":"badge","type":"frame","reusable":true,"children":[{"id":"x","type":"frame"},{"id":"x","type":"frame"}]}]}`,
		"home.pen": `{"version":"2.22","imports":{"kit":"./kit.lib.pen"},"penpoc":{"schemaVersion":1},
  "children":[
    {"id":"card","type":"frame","reusable":true,"children":[{"id":"label","type":"text","content":"first"}]},
    {"id":"card","type":"frame","reusable":true,"children":[{"id":"label","type":"text","content":"second"}]},
    {"id":"use","type":"ref","ref":"card"},
    {"id":"badge","type":"ref","ref":"kit:badge"}]}`,
	})
	imported, err := ImportDesign(ps[0], filepath.Join(source, "home.pen"))
	if err != nil {
		t.Fatalf("duplicate ids should be repaired: %v", err)
	}
	f, err := os.Open(imported)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := ble.Parse(f, filepath.Dir(imported))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, id := range nodeIDs(doc) {
		if seen[id] {
			t.Fatalf("id %q still duplicated in %v", id, nodeIDs(doc))
		}
		seen[id] = true
	}
	if got := doc.Children[0].ID; got != "card" {
		t.Fatalf("first occurrence renamed to %q", got)
	}
	if got := doc.Children[1].ID; got != "card-2" {
		t.Fatalf("second occurrence is %q, want card-2", got)
	}
	if got := doc.Children[2].Value("ref"); got != "card" {
		t.Fatalf("ref = %v", got)
	}
	if target := doc.Children[0].Children()[0].Value("content"); target != "first" {
		t.Fatalf("first card changed: %v", target)
	}
	lib := doc.Library("kit")
	if lib == nil {
		t.Fatalf("library missing: %v", doc.LibErrors())
	}
	libIDs := map[string]bool{}
	for _, id := range nodeIDs(lib) {
		if libIDs[id] {
			t.Fatalf("library id %q duplicated", id)
		}
		libIDs[id] = true
	}
	if !libIDs["x"] || !libIDs["x-2"] {
		t.Fatalf("library ids %v", libIDs)
	}
}

func TestImportDesignStillRejectsDuplicateNativeIDs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	writeFiles(t, source, map[string]string{
		"dup.ble": `{"version":"1","children":[{"id":"a","type":"frame"},{"id":"a","type":"frame"}]}`,
	})
	if _, err := ImportDesign(ps[0], filepath.Join(source, "dup.ble")); err == nil || !strings.Contains(err.Error(), "duplicate id") {
		t.Fatalf("want duplicate id error, got %v", err)
	}
}

func TestImportDesignMapsPenDevIconsToIconify(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	writeFiles(t, source, map[string]string{"icons.pen": `{"version":"2.22","children":[
  {"id":"btn","type":"frame","reusable":true,"children":[
    {"id":"glyph","type":"icon","library":"phosphor","icon":"house","weight":700,"width":24,"height":24}]},
  {"id":"use","type":"ref","ref":"btn","descendants":{"glyph":{"library":"Material Symbols Rounded","icon":"arrow_back"}}},
  {"id":"plain","type":"icon","library":"lucide","icon":"house","width":24,"height":24}]}`})

	imported, err := ImportDesign(ps[0], filepath.Join(source, "icons.pen"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(imported)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(bytes.NewReader(data), filepath.Dir(imported))
	if err != nil {
		t.Fatal(err)
	}
	glyph := doc.Find("glyph")
	if glyph.Value("library") != "ph" || glyph.Value("icon") != "house-bold" || glyph.Value("weight") != nil {
		t.Errorf("phosphor icon = %v %v weight %v", glyph.Value("library"), glyph.Value("icon"), glyph.Value("weight"))
	}
	override := doc.Find("use").Value("descendants").(map[string]any)["glyph"].(map[string]any)
	if override["library"] != "material-symbols" || override["icon"] != "arrow-back-outline-rounded" {
		t.Errorf("override = %v", override)
	}
	if plain := doc.Find("plain"); plain.Value("library") != "lucide" || plain.Value("icon") != "house" {
		t.Errorf("lucide icon changed: %v %v", plain.Value("library"), plain.Value("icon"))
	}
}
