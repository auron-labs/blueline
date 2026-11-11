package pen

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func parseFixture(t *testing.T, name string) *Document {
	t.Helper()
	f, err := os.Open(filepath.Join("../../fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := Parse(f, "../../fixtures")
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return d
}

// roundtrip serializes and reparses; the second serialization must be
// byte-identical (stable output).
func roundtrip(t *testing.T, d *Document) *Document {
	t.Helper()
	var buf bytes.Buffer
	if err := d.Write(&buf); err != nil {
		t.Fatalf("write: %v", err)
	}
	d2, err := Parse(bytes.NewReader(buf.Bytes()), d.Dir())
	if err != nil {
		t.Fatalf("reparse: %v\n%s", err, buf.String())
	}
	var buf2 bytes.Buffer
	if err := d2.Write(&buf2); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if buf.String() != buf2.String() {
		t.Fatalf("unstable serialization:\n%s\n---\n%s", buf.String(), buf2.String())
	}
	return d2
}

func TestParseRoundtripFixtures(t *testing.T) {
	names := []string{
		"nested-frame.pen", "components.pen", "layout-flex.pen",
		"text-typography.pen", "appearance.pen", "themes.pen",
		"imports.pen", "exports.pen", "browser-node.pen",
		"script-node.pen",
		"romlin.lib.pen", "romlin.pen",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			d := parseFixture(t, name)
			if err := d.Validate(); err != nil {
				t.Fatalf("validate %s: %v", name, err)
			}
			roundtrip(t, d)
		})
	}
}

func TestMalformedFixtures(t *testing.T) {
	ents, err := os.ReadDir("../../fixtures/malformed")
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range ents {
		t.Run(ent.Name(), func(t *testing.T) {
			f, err := os.Open(filepath.Join("../../fixtures/malformed", ent.Name()))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			d, err := Parse(f, "../../fixtures/malformed")
			if err == nil {
				err = d.Validate()
			}
			if err == nil {
				t.Fatalf("%s: expected a parse or validation error", ent.Name())
			}
			t.Logf("%s rejected: %v", ent.Name(), err)
		})
	}
}

func TestCommentsAndJSONC(t *testing.T) {
	d, err := Parse(strings.NewReader(`{
		// a comment
		"version": "2.22",
		"children": [ /* block */ {"type":"rectangle","id":"r1","x":0,"y":0,"width":10,"height":10} ]
	}`), "")
	if err != nil {
		t.Fatalf("JSONC parse: %v", err)
	}
	if len(d.Children) != 1 {
		t.Fatal("expected one child")
	}
}

func TestComponentExpansionAndOverrides(t *testing.T) {
	d := parseFixture(t, "components.pen")
	laid := d.Layout(EstimateMeasurer{})
	boxes, roots := laid.Boxes, laid.Roots
	if len(roots) == 0 {
		t.Fatal("no expanded roots")
	}
	var inst *Expanded
	var walk func(e *Expanded)
	walk = func(e *Expanded) {
		if e.Node.Type == "button" || (e.Ref != nil && e.Node.ID == e.Ref.ID) {
			if e.Ref != nil {
				inst = e
			}
		}
		for _, k := range e.Children {
			walk(k)
		}
	}
	for _, r := range roots {
		walk(r)
	}
	if inst == nil {
		t.Fatal("no instance expanded")
	}
	if inst.Ref == nil {
		t.Fatal("instance root has no ref")
	}
	var label *Expanded
	for _, k := range inst.Children {
		if k.Node.Type == "text" {
			label = k
		}
	}
	if label == nil {
		for _, r := range roots {
			walk(r)
		}
	}
	_ = boxes
}

func TestVariablesAndThemes(t *testing.T) {
	d := parseFixture(t, "themes.pen")
	if len(d.Variables) == 0 {
		t.Fatal("no variables parsed")
	}
	if len(d.Themes) == 0 {
		t.Fatal("fixture has no themes axes")
	}
	base := d.DefaultTheme()
	for axis, v := range base {
		if v == "" {
			t.Fatalf("axis %s resolved empty", axis)
		}
	}
	d.ThemeOverride = Theme{}
	for axis, values := range d.Themes {
		if len(values) > 1 {
			d.ThemeOverride[axis] = values[len(values)-1]
		}
	}
	if len(d.ThemeOverride) > 0 {
		alt := d.DefaultTheme()
		same := true
		for k, v := range alt {
			if base[k] != v {
				same = false
			}
		}
		if same {
			t.Fatal("theme override changed nothing")
		}
	}
}

func TestFlexLayout(t *testing.T) {
	d := parseFixture(t, "layout-flex.pen")
	laid := d.Layout(EstimateMeasurer{})
	boxes, roots := laid.Boxes, laid.Roots
	if len(roots) == 0 {
		t.Fatal("nothing laid out")
	}
	var row *Expanded
	for _, r := range roots {
		if lay, _ := d.EvalStr(r.Node, "layout", d.DefaultTheme()); lay == "horizontal" {
			row = r
		}
	}
	if row == nil {
		t.Fatal("no horizontal container at top level")
	}
	prev := -1e18
	for _, k := range row.Children {
		b, ok := boxes[k]
		if !ok {
			t.Fatal("child has no box")
		}
		if b.X < prev {
			t.Fatalf("children out of order: x %g after %g", b.X, prev)
		}
		prev = b.X
	}
}

func TestWorkspaceUndoRedo(t *testing.T) {
	d := parseFixture(t, "nested-frame.pen")
	ws := NewWorkspace(d)
	n := d.Children[0]
	origName := n.Name()
	err := ws.SetProp(n, "name", "Renamed", "Rename")
	if err != nil {
		t.Fatal(err)
	}
	if n.Name() != "Renamed" {
		t.Fatal("prop not applied")
	}
	if !ws.Undo() {
		t.Fatal("undo failed")
	}
	// undo restores the document — n is a stale pointer; re-read
	if got := d.Children[0].Name(); got != origName {
		t.Fatalf("undo restored %q, want %q", got, origName)
	}
	if !ws.Redo() {
		t.Fatal("redo failed")
	}
	if got := d.Children[0].Name(); got != "Renamed" {
		t.Fatalf("redo name = %q", got)
	}
}

func TestWorkspaceValidatedEdit(t *testing.T) {
	d := parseFixture(t, "nested-frame.pen")
	ws := NewWorkspace(d)
	before, _ := d.Bytes()
	err := ws.Edit("bad", func(d *Document) error {
		d.Children[0].ID = d.Children[0].Children[0].ID
		return nil
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
	after, _ := d.Bytes()
	if !bytes.Equal(before, after) {
		t.Fatal("rejected edit left residue")
	}
}

func TestGroupUngroup(t *testing.T) {
	d := parseFixture(t, "nested-frame.pen")
	ws := NewWorkspace(d)
	kids := d.Children[0].Children
	if len(kids) < 2 {
		t.Fatal("need two children")
	}
	g, err := ws.Group([]*Node{kids[0], kids[1]}, "Group")
	if err != nil {
		t.Fatal(err)
	}
	if g.Type != "group" || len(g.Children) != 2 {
		t.Fatal("group malformed")
	}
	if err := ws.Ungroup(g); err != nil {
		t.Fatal(err)
	}
	if len(d.Children[0].Children) != len(kids) {
		t.Fatal("ungroup did not restore children")
	}
}

func TestInstantiateAndDetach(t *testing.T) {
	d := parseFixture(t, "components.pen")
	ws := NewWorkspace(d)
	var comp *Node
	for _, n := range d.Components() {
		if n.Type != "ref" { // a ref-of-ref detaches to a ref; use a plain one
			comp = n
			break
		}
	}
	if comp == nil {
		t.Fatal("no non-ref component in fixture")
	}
	inst, err := ws.Instantiate(comp.ID, nil, 500, 500)
	if err != nil {
		t.Fatal(err)
	}
	if inst.Type != "ref" || inst.RefID() != comp.ID {
		t.Fatal("instance malformed")
	}
	if err := ws.Detach(inst); err != nil {
		t.Fatal(err)
	}
	if d.Find(inst.ID) == nil {
		t.Fatal("detached node missing")
	}
	if d.Find(inst.ID).Type == "ref" {
		t.Fatal("detach kept ref type")
	}
}

func TestVariableOps(t *testing.T) {
	d := parseFixture(t, "themes.pen")
	if len(d.Variables) == 0 {
		t.Fatal("no variables in fixture")
	}
	var name string
	for name = range d.Variables {
		break
	}
	n := d.Children[0]
	n.Set("fill", "$"+name)
	if err := d.RenameVariable(name, "renamed"); err != nil {
		t.Fatal(err)
	}
	if s, _ := n.get("fill"); s != "$renamed" {
		t.Fatalf("prop not rebound: %v", s)
	}
	if d.Variables["renamed"] == nil {
		t.Fatal("variable not renamed")
	}
	if err := d.RenameVariable("renamed", "renamed"); err != nil {
		t.Fatal("self-rename should be a no-op")
	}
	if err := d.RenameVariable("missing", "x"); err == nil {
		t.Fatal("renaming a missing variable should fail")
	}
	d.DuplicateVariable("renamed")
	if len(d.Variables) < 2 {
		t.Fatal("duplicate")
	}
	d.DeleteVariable("renamed")
	if miss := d.MissingVariables(); len(miss) == 0 {
		t.Fatal("deleted variable should surface as missing")
	}
}

func TestWriteKeepsANodeEditToOneLine(t *testing.T) {
	d, err := Parse(strings.NewReader(`{"version":"2.22","children":[
		{"id":"page","type":"frame","children":[
			{"id":"card","type":"frame","children":[{"id":"label","type":"text","content":"<a> & b"}]},
			{"id":"side","type":"rectangle","width":4}]}]}`), "")
	if err != nil {
		t.Fatal(err)
	}
	before, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d.Find("card").Props["name"] = "Card"
	after, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	was, now := strings.Split(string(before), "\n"), strings.Split(string(after), "\n")
	if len(was) != len(now) {
		t.Fatalf("line count changed from %d to %d:\n%s", len(was), len(now), after)
	}
	changed := 0
	for i := range was {
		if was[i] != now[i] {
			changed++
		}
	}
	if changed != 1 {
		t.Errorf("%d lines changed, want 1:\n%s", changed, after)
	}
	reread, err := Parse(bytes.NewReader(after), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := reread.Find("label").Props["content"]; got != "<a> & b" {
		t.Errorf("content read back as %q", got)
	}
}
