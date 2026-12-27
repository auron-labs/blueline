package ble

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
	defer func() { _ = f.Close() }()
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

func TestDocumentInstanceID(t *testing.T) {
	d := NewDocument()
	id := d.InstanceID()
	if id == 0 || d.InstanceID() != id {
		t.Fatalf("unstable instance id: %d then %d", id, d.InstanceID())
	}
	other := NewDocument()
	if other.InstanceID() == id {
		t.Fatal("new documents share an instance id")
	}
	if clone := d.Clone(); clone.InstanceID() == id {
		t.Fatal("clone shares its source's instance id")
	}
	d.ReplaceWith(other)
	if d.InstanceID() != id {
		t.Fatal("ReplaceWith changed the document's instance id")
	}
}

func TestParseRoundtripFixtures(t *testing.T) {
	names := []string{
		"nested-frame.ble", "components.ble", "layout-flex.ble",
		"text-typography.ble", "text-multilingual.ble", "appearance.ble", "themes.ble",
		"imports.ble", "exports.ble", "browser-node.ble",
		"script-node.ble",
		"romlin.lib.ble", "romlin.ble",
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
			defer func() { _ = f.Close() }()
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
		"version":"1",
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
	d := parseFixture(t, "components.ble")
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
	d := parseFixture(t, "themes.ble")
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
	d := parseFixture(t, "layout-flex.ble")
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
		b, ok := boxes.Get(k)
		if !ok {
			t.Fatal("child has no box")
		}
		if b.X < prev {
			t.Fatalf("children out of order: x %g after %g", b.X, prev)
		}
		prev = b.X
	}
}

func TestFitHeightFramesHoldTheirWrappedText(t *testing.T) {
	const long = "A paragraph long enough to wrap over several lines in a narrow column of text."
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
{"type":"frame","id":"col","width":300,"height":"fit_content","layout":"vertical","padding":16,"children":[
 {"type":"frame","id":"col-body","width":"fill_container","height":"fit_content","layout":"vertical","children":[
  {"type":"text","id":"col-text","content":"`+long+`","width":"fill_container","textGrowth":"fixed-width","fontSize":14}]}]},
{"type":"frame","id":"row","x":400,"width":300,"height":"fit_content","layout":"horizontal","padding":16,"gap":8,"children":[
 {"type":"rectangle","id":"mark","width":40,"height":40},
 {"type":"frame","id":"row-body","width":"fill_container","height":"fit_content","layout":"vertical","children":[
  {"type":"text","id":"row-text","content":"`+long+`","width":"fill_container","textGrowth":"fixed-width","fontSize":14}]}]}]}`), "")
	if err != nil {
		t.Fatal(err)
	}
	l := d.Layout(EstimateMeasurer{})
	box := func(path string) Rect { return l.Boxes.At(l.ByPath(path)) }
	for _, c := range []struct{ outer, body, text string }{{"col", "col/col-body", "col/col-body/col-text"}, {"row", "row/row-body", "row/row-body/row-text"}} {
		text, body, outer := box(c.text), box(c.body), box(c.outer)
		if text.H <= 20 {
			t.Fatalf("%s did not wrap: %+v", c.text, text)
		}
		if body.H != text.H || outer.H != text.H+32 {
			t.Fatalf("%s: text %g tall, body %g, frame %g", c.outer, text.H, body.H, outer.H)
		}
	}
}

func TestConvertScriptGroupOutputAtTopLevel(t *testing.T) {
	dir := t.TempDir()
	script := `export default { generate() { return {children: [
		{id: "g", type: "group", children: [{id: "r", type: "rectangle", width: 10, height: 10}]}]} } }`
	if err := os.WriteFile(filepath.Join(dir, "gen.ts"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"s","type":"script","width":100,"height":100,"scriptUri":"./gen.ts"}]}`), dir)
	if err != nil {
		t.Fatal(err)
	}
	ws := NewWorkspace(d)
	if err := ws.ConvertScript(d.Find("s"), EstimateMeasurer{}); err != nil {
		t.Fatal(err)
	}
	g := d.Children[0]
	if g.Type != "group" || len(g.Children()) != 1 || g.Children()[0].Type != "group" {
		t.Fatalf("converted tree = %s with %d children", g.Type, len(g.Children()))
	}
	if g.Index() != 0 {
		t.Fatalf("converted group index = %d", g.Index())
	}
	g.Remove()
	if len(d.Children) != 0 {
		t.Fatal("converted group could not be removed")
	}
}

func TestValidateRefTargets(t *testing.T) {
	cases := map[string]string{
		"forward ref": "",
		"missing":     `ref "i" targets missing node "nope"`,
		"plain":       `ref "i" targets non-reusable node "p"`,
		"no library":  `ref "i" targets missing node "lib:c"`,
	}
	targets := map[string]string{"forward ref": "c", "missing": "nope", "plain": "p", "no library": "lib:c"}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			src := `{"version":"1","children":[
				{"id":"i","type":"ref","ref":"` + targets[name] + `"},
				{"id":"p","type":"rectangle"},
				{"id":"wrap","type":"frame","children":[{"id":"c","type":"frame","reusable":true}]}]}`
			_, err := Parse(strings.NewReader(src), t.TempDir())
			if want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || err.Error() != want {
				t.Fatalf("error = %v, want %q", err, want)
			}
		})
	}
}

func TestGroupUngroup(t *testing.T) {
	d := parseFixture(t, "nested-frame.ble")
	ws := NewWorkspace(d)
	kids := d.Children[0].Children()
	if len(kids) < 2 {
		t.Fatal("need two children")
	}
	g, err := ws.Group([]*Node{kids[0], kids[1]}, "Group")
	if err != nil {
		t.Fatal(err)
	}
	if g.Type != "group" || len(g.Children()) != 2 {
		t.Fatal("group malformed")
	}
	if err := ws.Ungroup(g); err != nil {
		t.Fatal(err)
	}
	if len(d.Children[0].Children()) != len(kids) {
		t.Fatal("ungroup did not restore children")
	}
}

func TestInstantiateAndDetach(t *testing.T) {
	d := parseFixture(t, "components.ble")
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
	d := parseFixture(t, "themes.ble")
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
	d, err := Parse(strings.NewReader(`{"version":"1","children":[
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
	d.Find("card").Set("name", "Card")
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
	if got := reread.Find("label").Value("content"); got != "<a> & b" {
		t.Errorf("content read back as %q", got)
	}
}

func TestRenameThemeModeAndAxis(t *testing.T) {
	doc, err := Parse(strings.NewReader(`{"version":"1","themes":{"mode":["Light","Dark"]},
	 "variables":{"ink":{"type":"color","value":[{"value":"#000000"},{"value":"#FFFFFF","theme":{"mode":"Dark"}}]}},
	 "children":[{"id":"screen","type":"frame","reusable":true,"theme":{"mode":"Dark"},"width":10,"height":10},
	  {"id":"use","type":"ref","ref":"screen","descendants":{"x":{"theme":{"mode":"Dark"}}}}]}`), "")
	if err != nil {
		t.Fatal(err)
	}
	doc.ThemeOverride = Theme{"mode": "Dark"}
	if err := doc.RenameThemeMode("mode", "Dark", "Light"); err == nil {
		t.Fatal("renamed onto another mode")
	}
	if err := doc.RenameThemeMode("mode", "Dark", "Night"); err != nil {
		t.Fatal(err)
	}
	if err := doc.RenameThemeAxis("mode", "scheme"); err != nil {
		t.Fatal(err)
	}
	if !doc.UsesTheme("scheme", "Night") || doc.UsesTheme("mode", "") {
		t.Fatal("the document still names the old mode or axis")
	}
	if value, err := doc.Eval("$ink", Theme{"scheme": "Night"}); err != nil || value != "#FFFFFF" {
		t.Fatal("the token lost its mode value", value, err)
	}
	data, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "Dark") || doc.ThemeOverride["scheme"] != "Night" {
		t.Fatalf("old name left behind: %s", data)
	}
}

func TestParseRejectsDataAfterTheDocument(t *testing.T) {
	if _, err := Parse(strings.NewReader(`{"version":"1","children":[]} {"version":"1"}`), ""); err == nil {
		t.Fatal("trailing document accepted")
	}
	if _, err := ParseNode([]byte(`{"id":"a","type":"frame"} []`)); err == nil {
		t.Fatal("trailing node data accepted")
	}
}
