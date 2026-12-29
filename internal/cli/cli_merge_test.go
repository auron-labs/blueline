package cli

import (
	"blueline/internal/ble"
	"blueline/internal/cliexit"
	"blueline/internal/designfile"
	"blueline/internal/implementation"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mergeSystem(t *testing.T, color string) string {
	t.Helper()
	return `{"version":"1","variables":{"ink":{"type":"color","value":"` + color + `"}},
"children":[{"type":"frame","id":"button","reusable":true,"width":100,"height":40,"children":[
 {"type":"text","id":"label","content":"Go"}]}],
"blueline":{"schemaVersion":1,"designSystem":{"title":"System"}}}`
}

func writeMergeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, filepath.Join(root, ".blueline"), files)
	return root
}

// writeFiles writes each file, named by its path under dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const mergeDesign = `{"version":"1","imports":{"SYSTEM":"PATH"},"children":[
 {"type":"frame","id":"card","reusable":true,"x":0,"y":0,"width":200,"height":100,"children":[
  {"type":"text","id":"title","content":"NAME","fill":"$SYSTEM:ink"}]},
 {"type":"frame","id":"screen","x":0,"y":0,"width":400,"height":800,"children":[
  {"type":"ref","id":"use","ref":"card","descendants":{"title":{"content":"Mine NAME"}}},
  {"type":"ref","id":"go","ref":"SYSTEM:button","blueline":{"link":{"to":"screen"}}}]}],
"blueline":{"schemaVersion":1,"designSystemAlias":"SYSTEM",
 "comments":[{"id":"c1","text":"NAME","author":"person","created":"2026-01-01T00:00:00Z","nodeId":"use/title"}]}}`

func mergeInput(name, system, path string) string {
	return strings.NewReplacer("NAME", name, "SYSTEM", system, "PATH", path).Replace(mergeDesign)
}

func TestMergeRenamesClashesAndUsesTheFirstSystem(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := writeMergeFiles(t, map[string]string{
		"A.lib.ble":   mergeSystem(t, "#ff0000"),
		"B.lib.ble":   mergeSystem(t, "#00ff00"),
		"One.ble":     mergeInput("one", "A", "A.lib.ble"),
		"sub/Two.ble": mergeInput("two", "B", "../B.lib.ble"),
	})
	if err := implementation.SetEnabled(root, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "two.go"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	two, err := implementation.LoadDesign(root, "sub/Two.ble")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := implementation.Mark(root, root, "sub/Two.ble", two.FindLocal("screen"), []string{"two.go"}); err != nil {
		t.Fatal(err)
	}

	if code := Run([]string{"merge", "--project", root, "--output-name", "my name", "--delete-merged", "One.ble", "sub/Two"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	d, err := designfile.Load(filepath.Join(root, ".blueline", "my name.ble"))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Imports) != 1 || d.Imports["A"] != "A.lib.ble" {
		t.Errorf("imports %v", d.Imports)
	}
	use := d.FindLocal("use-2")
	if use == nil || use.RefID() != "card-2" || use.Override("title-2")["content"] != "Mine two" {
		t.Fatalf("the second instance did not follow its renamed component: %v", use)
	}
	if got := d.FindLocal("title-2").Str("fill"); got != "$A:ink" {
		t.Errorf("fill %q", got)
	}
	if got := d.FindLocal("go-2").RefID(); got != "A:button" {
		t.Errorf("ref %q", got)
	}
	if link, _ := d.FindLocal("go-2").Link(); link.To != "screen-2" {
		t.Errorf("link %+v", link)
	}
	if c := d.Comments(); len(c) != 2 || c[1].ID == c[0].ID || c[1].NodeID != "use-2/title-2" {
		t.Errorf("comments %+v", c)
	}
	first, second := d.FindLocal("screen"), d.FindLocal("screen-2")
	box := func(n *ble.Node) ble.Rect {
		return ble.Rect{X: n.NumOr("x", 0), Y: n.NumOr("y", 0), W: n.NumOr("width", 0), H: n.NumOr("height", 0)}
	}
	if a, b := box(first), box(second); a.Y != b.Y || b.X < a.X+a.W {
		t.Errorf("screens were not tidied in order: %v %v", a, b)
	}
	for _, name := range []string{"One.ble", "sub/Two.ble"} {
		if _, err := os.Stat(filepath.Join(root, ".blueline", name)); !os.IsNotExist(err) {
			t.Errorf("%s was not deleted: %v", name, err)
		}
	}
	file, err := implementation.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	link, ok := file.Find("my name.ble", "screen-2")
	if !ok {
		t.Fatalf("link not moved: %+v", file.Links)
	}
	check, err := link.Check(root, d)
	if err != nil {
		t.Fatal(err)
	}
	if check.Status != implementation.InSync {
		t.Errorf("moved link is %s", check.Status)
	}
}

func TestMergeRefusesAnExistingName(t *testing.T) {
	root := writeMergeFiles(t, map[string]string{"A.ble": exportDoc, "B.ble": exportDoc, "Taken.ble": "keep"})
	if code := Run([]string{"merge", "--project", root, "--output-name", "Taken.ble", "A", "B"}); code != cliexit.Failed {
		t.Fatalf("exit %d", code)
	}
	if got, err := os.ReadFile(filepath.Join(root, ".blueline", "Taken.ble")); err != nil || string(got) != "keep" {
		t.Errorf("Taken.ble = %q, %v", got, err)
	}
}
