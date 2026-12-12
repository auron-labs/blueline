package implementation

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const homeDesign = `{
  "version": "1",
  "variables": {
    "color.text": {"type": "color", "value": "#333333"},
    "color.accent": {"type": "color", "value": "#0055FF"}
  },
  "children": [
    {"id": "home", "type": "frame", "name": "Home", "x": 0, "y": 0, "width": 320, "height": 200, "fill": "#FFFFFF", "children": [
      {"id": "title", "type": "text", "name": "Title", "content": "Welcome", "fill": "$color.text"},
      {"id": "cta", "type": "ref", "name": "Call to action", "ref": "button"}
    ]},
    {"id": "button", "type": "frame", "reusable": true, "x": 400, "y": 0, "width": 120, "height": 40, "children": [
      {"id": "button-label", "type": "text", "content": "Go"}
    ]}
  ]
}`

func parseDesign(t *testing.T) *ble.Document {
	t.Helper()
	d, err := ble.Parse(strings.NewReader(homeDesign), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func hashOf(t *testing.T, change func(*ble.Document)) string {
	t.Helper()
	d := parseDesign(t)
	change(d)
	hash, err := DesignHash(d.FindLocal("home"))
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestDesignHashFollowsHowTheNodeRenders(t *testing.T) {
	base := hashOf(t, func(*ble.Document) {})
	same := map[string]func(*ble.Document){
		"moving the root": func(d *ble.Document) { d.FindLocal("home").Set("x", 900.0) },
		"renaming layers": func(d *ble.Document) {
			d.FindLocal("home").Set("name", "Landing")
			d.FindLocal("title").Set("name", "Heading")
		},
		"a token's value":          func(d *ble.Document) { d.Variables["color.text"].Value = "#000000" },
		"the referenced component": func(d *ble.Document) { d.FindLocal("button-label").Set("content", "Start") },
	}
	for name, change := range same {
		if got := hashOf(t, change); got != base {
			t.Errorf("%s changed the hash", name)
		}
	}
	different := map[string]func(*ble.Document){
		"a fill":             func(d *ble.Document) { d.FindLocal("home").Set("fill", "#000000") },
		"text":               func(d *ble.Document) { d.FindLocal("title").Set("content", "Hello") },
		"a token binding":    func(d *ble.Document) { d.FindLocal("title").Set("fill", "$color.accent") },
		"a child's position": func(d *ble.Document) { d.FindLocal("title").Set("x", 10.0) },
		"an instance override": func(d *ble.Document) {
			d.FindLocal("cta").Set("descendants", map[string]any{"button-label": map[string]any{"content": "Buy"}})
		},
	}
	for name, change := range different {
		if got := hashOf(t, change); got == base {
			t.Errorf("%s did not change the hash", name)
		}
	}
}

func TestLinkableNodesAreScreensAndComponents(t *testing.T) {
	d := parseDesign(t)
	nested := ble.NewNode("nested-component", "frame", map[string]any{"reusable": true})
	d.AddChild(d.FindLocal("home"), nested)
	for _, id := range []string{"home", "button", "nested-component"} {
		if _, err := Linkable(d, id); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, id := range []string{"title", "button-label", "missing"} {
		if _, err := Linkable(d, id); err == nil {
			t.Errorf("%s was linkable", id)
		}
	}
	if got := len(LinkableNodes(d)); got != 3 {
		t.Errorf("%d linkable nodes, want 3", got)
	}
}

type project struct {
	root   string
	design string
}

// newProject is a project folder with the Home design, optionally with tracking on.
func newProject(t *testing.T, tracking bool) project {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".blueline"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := project{root: root, design: "Home.ble"}
	p.write(t, filepath.Join(".blueline", "Home.ble"), homeDesign)
	p.write(t, "src/Button.tsx", "export const Button = () => null\n")
	if err := SetEnabled(root, tracking); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p project) write(t *testing.T, rel, content string) {
	t.Helper()
	path := filepath.Join(p.root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (p project) mark(t *testing.T, node string, code ...string) Link {
	t.Helper()
	d, err := LoadDesign(p.root, p.design)
	if err != nil {
		t.Fatal(err)
	}
	n, err := Linkable(d, node)
	if err != nil {
		t.Fatal(err)
	}
	link, err := Mark(p.root, p.design, n, code)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func (p project) check(t *testing.T) Check {
	const node = "button"
	t.Helper()
	f, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	link, ok := f.Find(p.design, node)
	if !ok {
		t.Fatalf("no link for %s", node)
	}
	d, err := LoadDesign(p.root, p.design)
	if err != nil {
		t.Fatal(err)
	}
	result, err := link.Check(p.root, d)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestStatusIsDerivedFromDesignAndCode(t *testing.T) {
	p := newProject(t, true)
	p.mark(t, "button", "src/Button.tsx")
	if got := p.check(t); got.Status != InSync {
		t.Fatalf("a fresh stamp is %s", got.Status)
	}

	p.write(t, "src/Button.tsx", "export const Button = () => 1\n")
	got := p.check(t)
	if got.Status != Unverified || len(got.Changed()) != 1 || got.Changed()[0] != "src/Button.tsx" || !got.Code[0].Changed || got.Code[0].Missing {
		t.Fatalf("changed code: %+v", got)
	}

	if err := os.Remove(filepath.Join(p.root, "src/Button.tsx")); err != nil {
		t.Fatal(err)
	}
	if got := p.check(t); got.Status != Unverified || !got.Code[0].Missing {
		t.Fatalf("missing code: %+v", got)
	}

	// The design changing wins over the code changing.
	p.write(t, ".blueline/Home.ble", strings.Replace(homeDesign, `"content": "Go"`, `"content": "Start"`, 1))
	if got := p.check(t); got.Status != DesignAhead {
		t.Fatalf("changed design: %+v", got)
	}

	p.write(t, ".blueline/Home.ble", strings.NewReplacer(`"id": "button"`, `"id": "primary"`, `"ref": "button"`, `"ref": "primary"`).Replace(homeDesign))
	if got := p.check(t); got.Status != DesignMissing {
		t.Fatalf("missing node: %+v", got)
	}
	if err := os.Remove(DesignPath(p.root, p.design)); err != nil {
		t.Fatal(err)
	}
	if got := p.check(t); got.Status != DesignMissing {
		t.Fatalf("missing design: %+v", got)
	}
}

func TestTrackingDefaultsOn(t *testing.T) {
	root := t.TempDir()
	if !Enabled(root) {
		t.Fatal("a project without implementation.json should track")
	}
}

func TestEnablingKeepsLinks(t *testing.T) {
	p := newProject(t, false)
	if err := SetEnabled(p.root, false); err != nil {
		t.Fatal(err)
	}
	if Enabled(p.root) {
		t.Fatal("tracking still on after turning it off")
	}
	d, _ := LoadDesign(p.root, p.design)
	if _, err := Mark(p.root, p.design, d.FindLocal("home"), []string{"src/Button.tsx"}); err == nil {
		t.Fatal("marked a node in a project that does not track")
	}

	if err := SetEnabled(p.root, true); err != nil {
		t.Fatal(err)
	}
	p.mark(t, "home", "src/Button.tsx")
	if err := SetEnabled(p.root, false); err != nil {
		t.Fatal(err)
	}
	f, err := Load(p.root)
	if err != nil || f.Enabled || len(f.Links) != 1 || Enabled(p.root) {
		t.Fatalf("after turning off: %+v, %v", f, err)
	}
	if err := SetEnabled(p.root, true); err != nil {
		t.Fatal(err)
	}
	if f, _ := Load(p.root); !f.Enabled || len(f.Links) != 1 {
		t.Fatalf("after turning on again: %+v", f)
	}
}

func TestMarkCodePaths(t *testing.T) {
	p := newProject(t, true)
	d, _ := LoadDesign(p.root, p.design)
	home := d.FindLocal("home")
	if _, err := Mark(p.root, p.design, home, nil); err == nil {
		t.Error("a new link needs code files")
	}
	outside := filepath.Join(t.TempDir(), "other.ts")
	if err := os.WriteFile(outside, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, "../outside.ts", "src/Missing.tsx", "src"} {
		if _, err := Mark(p.root, p.design, home, []string{path}); err == nil {
			t.Errorf("accepted %q", path)
		}
	}

	link := p.mark(t, "home", filepath.Join(p.root, "src", "Button.tsx"))
	if len(link.Code) != 1 || link.Code[0].Path != "src/Button.tsx" {
		t.Fatalf("an absolute path was stored as %+v", link.Code)
	}
	p.write(t, "src/Card.tsx", "card")
	if got := p.mark(t, "home"); len(got.Code) != 1 || got.Code[0].Path != "src/Button.tsx" {
		t.Errorf("re-stamping without paths changed the files: %+v", got.Code)
	}
	if got := p.mark(t, "home", "src/Card.tsx"); len(got.Code) != 1 || got.Code[0].Path != "src/Card.tsx" {
		t.Errorf("paths did not replace the files: %+v", got.Code)
	}
	if f, _ := Load(p.root); len(f.Links) != 1 {
		t.Errorf("re-stamping added a link: %+v", f.Links)
	}

	if removed, err := Unlink(p.root, p.design, "home"); err != nil || !removed {
		t.Fatalf("unlink: %v, %v", removed, err)
	}
	if removed, _ := Unlink(p.root, p.design, "home"); removed {
		t.Error("unlinked a node twice")
	}
}

func TestFindProjectRoot(t *testing.T) {
	p := newProject(t, false)
	deep := filepath.Join(p.root, "src", "ui")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindProjectRoot(deep); got != p.root {
		t.Errorf("found %q, want %q", got, p.root)
	}
}

func TestFindProjectRootSkipsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(filepath.Join(home, ".blueline", "socket"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "Code", "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindProjectRoot(dir); got != "" {
		t.Errorf("found %q, want no project", got)
	}
}

// A registered project is found before its first design.
func TestFindProjectRootFindsARegisteredProject(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := projects.Register(nil, "Site", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(ps[0].Path, "src")
	if err := os.Mkdir(deep, 0o750); err != nil {
		t.Fatal(err)
	}
	if got := FindProjectRoot(deep); got != ps[0].Path {
		t.Errorf("found %q, want %q", got, ps[0].Path)
	}
}

func TestRenameKeepsLinksOnTheirDesigns(t *testing.T) {
	p := newProject(t, true)
	p.write(t, filepath.Join(".blueline", "mobile", "Home.ble"), homeDesign)
	root := p.mark(t, "button", "src/Button.tsx")
	p.design = "mobile/Home.ble"
	p.mark(t, "button", "src/Button.tsx")
	if err := SetNodeIgnored(p.root, p.design, "screen", true); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(p.root, ".blueline", "mobile"), filepath.Join(p.root, ".blueline", "phone")); err != nil {
		t.Fatal(err)
	}
	if err := Rename(p.root, "mobile", "phone"); err != nil {
		t.Fatal(err)
	}
	p.design = "phone/Home.ble"
	if got := p.check(t); got.Status != InSync {
		t.Fatalf("link after renaming: %+v", got)
	}
	f, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if !f.ignoresNode(p.design, "screen") {
		t.Fatalf("ignored screens: %+v", f.Ignore.Nodes)
	}
	if _, ok := f.Find(root.Design, root.Node); !ok {
		t.Fatal("moved the link of a design outside the folder")
	}
	// A single design moves the same way.
	if err := Rename(p.root, p.design, "web/Start.ble"); err != nil {
		t.Fatal(err)
	}
	f, err = Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.Find("web/Start.ble", "button"); !ok || !f.ignoresNode("web/Start.ble", "screen") {
		t.Fatalf("links after moving a design: %+v", f.Links)
	}
}
