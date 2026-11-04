package main

// pen_test.go: engine tests — parse/serialize roundtrip, validation,
// expansion with descendant overrides, variables/themes, flex layout,
// workspace transactions (undo/redo), and v1 migration.

import (
	"archive/zip"
	"fmt"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func parseFixture(t *testing.T, name string) *Document {
	t.Helper()
	f, err := os.Open(filepath.Join("fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := Parse(f, "fixtures")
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
	ents, err := os.ReadDir("fixtures/malformed")
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range ents {
		t.Run(ent.Name(), func(t *testing.T) {
			f, err := os.Open(filepath.Join("fixtures/malformed", ent.Name()))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			d, err := Parse(f, "fixtures/malformed")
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

func TestTypedTreeAndGeometry(t *testing.T) {
	d := parseFixture(t, "nested-frame.pen")
	if len(d.Children) == 0 {
		t.Fatal("empty document")
	}
	root := d.Children[0]
	if root.Type != "frame" {
		t.Fatalf("root type = %q, want frame", root.Type)
	}
	if len(root.Children) == 0 {
		t.Fatal("frame has no children")
	}
	for _, c := range root.Children {
		if c.Parent() != root {
			t.Fatalf("child %s parent not set", c.ID)
		}
	}
}

func TestComponentExpansionAndOverrides(t *testing.T) {
	d := parseFixture(t, "components.pen")
	boxes, roots := d.Layout(estimateMeasure{})
	if len(roots) == 0 {
		t.Fatal("no expanded roots")
	}
	// find the instance
	var inst *expanded
	var walk func(e *expanded)
	walk = func(e *expanded) {
		if e.node.Type == "button" || (e.ref != nil && e.node.ID == e.ref.ID) {
			if e.ref != nil {
				inst = e
			}
		}
		for _, k := range e.kids {
			walk(k)
		}
	}
	for _, r := range roots {
		walk(r)
	}
	if inst == nil {
		t.Fatal("no instance expanded")
	}
	if inst.ref == nil {
		t.Fatal("instance root has no ref")
	}
	// descendant override: instance changes label text
	var label *expanded
	for _, k := range inst.kids {
		if k.node.Type == "text" {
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
		t.Skip("fixture has no themes axes")
	}
	base := d.defaultTheme()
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
		alt := d.defaultTheme()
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
	boxes, roots := d.Layout(estimateMeasure{})
	if len(roots) == 0 {
		t.Fatal("nothing laid out")
	}
	var row *expanded
	for _, r := range roots {
		if lay, _ := d.EvalStr(r.node, "layout", d.defaultTheme()); lay == "horizontal" {
			row = r
		}
	}
	if row == nil {
		t.Skip("no horizontal container at top level")
	}
	prev := -1e18
	for _, k := range row.kids {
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
		d.Children[0].ID = d.Children[0].Children[0].ID // force duplicate ids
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
		t.Skip("need two children")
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
		t.Skip("no non-ref component in fixture")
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

func TestMigration(t *testing.T) {
	raw := []byte(`{"Layers":[{"ID":1,"Name":"Welcome card","X":100,"Y":100,"W":360,"H":220,"Style":{"Text":"Hello","Blue":false}}],"Components":[{"ID":2,"Name":"Primary","X":0,"Y":0,"W":200,"H":56,"Style":{"Text":"Go","Blue":true}}],"Next":3}`)
	d, err := migrateV1(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("migrated doc invalid: %v", err)
	}
	if len(d.Children) != 2 {
		t.Fatalf("migrated %d children, want 2", len(d.Children))
	}
	var comp *Node
	for _, n := range d.Components() {
		comp = n
	}
	if comp == nil {
		t.Fatal("component not migrated as reusable")
	}
	roundtrip(t, d)
}

func TestSVGPathParser(t *testing.T) {
	g, err := parseSVGPath("M0 0 L10 0 L10 10 Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.cmds) != 4 {
		t.Fatalf("cmds = %d", len(g.cmds))
	}
	if g.bounds.w != 10 || g.bounds.h != 10 {
		t.Fatalf("bounds = %+v", g.bounds)
	}
	g2, err := parseSVGPath("m5 5 c0 10 20 10 20 0 z")
	if err != nil {
		t.Fatal(err)
	}
	if len(g2.cmds) != 3 {
		t.Fatalf("relative cmds = %d", len(g2.cmds))
	}
}

// TestEditorOps exercises arrange/clipboard/align/flip/rotate/select
// operations on a session — the EDIT-05..07 surface.
func TestEditorOps(t *testing.T) {
	d := parseFixture(t, "nested-frame.pen")
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()

	// select the outer frame then everything at top level
	var top string
	for _, e := range s.roots {
		top = s.pathOf(e)
		break
	}
	s.sel = []string{top}
	s.selectAll()
	if len(s.sel) != len(s.roots) {
		t.Fatalf("selectAll: %d sel, want %d", len(s.sel), len(s.roots))
	}

	// clipboard round-trip
	raw, n, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}
	before := d.NodeCount()
	s.sel = []string{top}
	s.pasteRaw(raw, false)
	if d.NodeCount() <= before || d.NodeCount()-before < n {
		t.Fatalf("paste: %d nodes (was %d, payload %d)", d.NodeCount(), before, n)
	}
	if !s.ws.Undo() || d.NodeCount() != before {
		t.Fatal("undo did not restore node count after paste")
	}

	// flip writes flipX on the doc node
	s.sel = []string{top}
	s.flip(true)
	e := s.findPath(top)
	if v, _ := d.EvalBool(e.node, "flipX", s.themeOf(e)); !v {
		t.Fatal("flip did not set flipX")
	}
	s.ws.Undo()
	s.refresh() // a "frame": undo restores fresh nodes

	// align moves the node to the union's left edge (itself → no-op-ish but no error)
	s.alignSelection("hcenter")
	s.refresh()
	if s.status != "" {
		t.Fatalf("align status: %s", s.status)
	}

	// rotate writes a rotation prop and keeps the document valid
	s.sel = []string{top}
	s.beginRotate(P{50, 50})
	if s.drag == nil {
		t.Fatal("beginRotate did not start a gesture")
	}
	s.applyRotate(s.drag, P{50, 90}, false)
	s.drop(P{50, 90}, ui.InputEvent{})
	s.refresh()
	e = s.findPath(top)
	rot, _ := d.EvalNum(e.node, "rotation", s.themeOf(e))
	if rot == 0 {
		t.Fatal("rotation not applied")
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("doc invalid after rotate: %v", err)
	}
	if !s.ws.Undo() {
		t.Fatal("rotate undo missing")
	}
}

// TestPenToolAndPathEdit exercises the pen tool commit, geometry
// round-trip, node-edit mode, point moves/inserts/deletes, and smooth
// toggling (DRAW-01).
func TestPenToolAndPathEdit(t *testing.T) {
	d := NewDocument()
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()

	// pen: three corner points + one smooth, closed
	s.tool = toolPen
	s.penPress(P{0, 0})
	s.penPress(P{100, 0})
	s.penPress(P{100, 100})
	s.penDragPull(P{140, 100}) // smooth handles on the last point
	if s.drag == nil {
		t.Fatal("pen drag not active")
	}
	s.drag = nil
	s.penClosed = true
	s.commitPen()
	if d.NodeCount() != 1 {
		t.Fatalf("pen commit: %d nodes", d.NodeCount())
	}
	s.refresh()
	if len(d.Children) != 1 {
		t.Fatalf("roots = %d", len(d.Children))
	}
	n := d.Children[0]
	if n.Type != "path" {
		t.Fatalf("type = %s", n.Type)
	}
	geom := n.Str("geometry")
	if geom == "" || geom[0] != 'M' {
		t.Fatalf("geometry = %q", geom)
	}

	// round-trip through geoToPen
	g, err := parseSVGPath(geom)
	if err != nil {
		t.Fatal(err)
	}
	pts, closed, ok := geoToPen(g)
	if !ok || !closed || len(pts) != 3 {
		t.Fatalf("geoToPen: %v %v %d", ok, closed, len(pts))
	}
	if pts[2].C2 == nil {
		t.Fatal("smooth point lost C2 in round-trip")
	}

	// enter node-edit mode and move a point
	e := s.findPath(s.pathOf(s.roots[0]))
	s.enterPathEdit(e)
	if s.pathEdit == "" || len(s.editPts) != 3 {
		t.Fatalf("enterPathEdit: %q %d", s.pathEdit, len(s.editPts))
	}
	s.editPts[1].P = P{120, 0}
	s.writeBackPoints("move")
	s.refresh()
	if n2 := s.byPath[s.pathEdit]; n2 == nil {
		t.Fatal("path edit lost node")
	}
	if g2, _ := parseSVGPath(s.byPath[s.pathEdit].node.Str("geometry")); g2 == nil {
		t.Fatal("geometry invalid after move")
	}

	// insert on segment 0→1, then delete it again
	before := len(s.editPts)
	s.insertPoint(0, 0.5)
	if len(s.editPts) != before+1 {
		t.Fatalf("insert: %d pts", len(s.editPts))
	}
	s.editSel = 1
	s.deletePoint()
	if len(s.editPts) != before {
		t.Fatalf("delete: %d pts", len(s.editPts))
	}

	// smooth toggle and exit
	s.togglePointSmooth(0)
	s.exitPathEdit()
	if s.pathEdit != "" {
		t.Fatal("exitPathEdit")
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("doc invalid: %v", err)
	}
}

// TestPathSplit covers closed-loop opening and open-path splitting.
func TestPathSplit(t *testing.T) {
	d := NewDocument()
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()
	root := &Node{Type: "path", ID: "p1", Props: map[string]any{
		"x": 0.0, "y": 0.0, "width": 100.0, "height": 100.0,
		"geometry": "M0 0 L100 0 L100 100 L0 100 Z",
		"stroke":   "#202430",
	}}
	d.AddChild(nil, root)
	s.refresh()

	// open the closed loop at corner 1 (100,0)
	e := s.byPath[s.pathOf(s.roots[0])]
	s.enterPathEdit(e)
	s.editSel = 1
	s.splitAtPoint()
	s.refresh()
	if n := d.Find("p1"); n == nil || strings.HasSuffix(n.Str("geometry"), "Z") {
		t.Fatalf("closed split should open the path: %v", n)
	}
	if !s.ws.Undo() {
		t.Fatal("split undo")
	}
	s.refresh()
	s.exitPathEdit()
	if !s.ws.Redo() {
		t.Fatal("split redo")
	}
	s.refresh()

	// split the open path at a middle point → two nodes
	e = s.byPath[s.pathOf(s.roots[0])]
	s.enterPathEdit(e)
	s.editSel = 2
	s.splitAtPoint()
	if d.NodeCount() != 2 {
		t.Fatalf("open split: %d nodes", d.NodeCount())
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("invalid after split: %v", err)
	}
}

// TestComponentFlows covers duplicate→instance, slot insertion,
// paste-into-slot and go-to-component (COMP-01/04/06).
func TestComponentFlows(t *testing.T) {
	d := parseFixture(t, "components.pen")
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()

	// find a reusable origin on the canvas
	var origin *expanded
	var visit func(list []*expanded)
	visit = func(list []*expanded) {
		for _, e := range list {
			if e.node.Reusable() && origin == nil {
				origin = e
			}
			visit(e.kids)
		}
	}
	visit(s.roots)
	if origin == nil {
		t.Skip("no reusable origin in fixture")
	}

	// duplicating an origin creates an instance, not a copy
	before := d.NodeCount()
	s.sel = []string{s.pathOf(origin)}
	s.duplicate()
	s.refresh()
	var ref *Node
	d.EachNode(func(n *Node) bool {
		if n.Type == "ref" && n.RefID() == origin.node.ID {
			ref = n
		}
		return true
	})
	if ref == nil {
		t.Fatal("duplicate of origin did not create a ref instance")
	}
	if d.NodeCount() != before+1 {
		t.Fatalf("duplicate should add one node, got %d (was %d)", d.NodeCount(), before)
	}

	// instance + an empty frame descendant = slot → insert component
	exp := d.expandRef(ref)
	var slot *expanded
	visit2 := func(list []*expanded) {}
	_ = visit2
	var findSlot func(list []*expanded)
	findSlot = func(list []*expanded) {
		for _, e := range list {
			if slot == nil {
				if _, _, ok := s.slotTarget(e); ok {
					slot = e
				}
			}
			findSlot(e.kids)
		}
	}
	findSlot(exp.kids)
	if slot != nil {
		s.sel = []string{s.pathOf(slot)}
		if comp := s.doc.Components()[0]; comp != nil {
			s.insertIntoSlot(comp)
			s.refresh()
			desc, _ := ref.get("descendants")
			m, _ := desc.(map[string]any)
			foundKids := false
			for _, v := range m {
				if spec, ok := v.(map[string]any); ok {
					if _, has := spec["children"]; has {
						foundKids = true
					}
				}
			}
			if !foundKids {
				t.Fatal("insertIntoSlot wrote no children replacement")
			}
		}
	}

	// goToComponent selects the origin
	s.sel = []string{s.pathOf(s.byPath[ref.ID])}
	s.goToComponent()
	if len(s.sel) != 1 {
		t.Fatalf("goToComponent sel=%v", s.sel)
	}
	if s.byPath[s.sel[0]].node != origin.node && s.byPath[s.sel[0]].source != origin.node {
		t.Fatal("goToComponent did not select the origin")
	}
}

// TestVariableOps covers add/rename/duplicate/delete and missing-ref
// reporting (TOKEN-01).
func TestVariableOps(t *testing.T) {
	d := parseFixture(t, "themes.pen")
	if len(d.Variables) == 0 {
		t.Skip("no variables in fixture")
	}
	var name string
	for name = range d.Variables {
		break
	}
	// bind a prop to it, then rename — the binding must follow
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

// TestCrossDocClipboard pastes a component ref + variables from one
// document into another and verifies defs/vars travel and conflicts
// keep both values (LIB-03).
func TestCrossDocClipboard(t *testing.T) {
	src := parseFixture(t, "components.pen")
	TextMeasure = estimateMeasure{}
	s := newSession(src)
	s.refresh()

	// copy an instance node if any ref exists, else the origin
	var target *expanded
	var visit func(list []*expanded)
	visit = func(list []*expanded) {
		for _, e := range list {
			if target == nil && (e.node.Type == "ref" || e.node.Reusable()) {
				target = e
			}
			visit(e.kids)
		}
	}
	visit(s.roots)
	if target == nil {
		t.Skip("no component in fixture")
	}
	// source doc gets a variable the copy needs
	src.Variables = map[string]*Variable{"brand": {Type: "color", Value: "#FF0000"}}
	target.node.Set("fill", "$brand")
	s.sel = []string{s.pathOf(target)}
	raw, _, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}

	dst := NewDocument()
	// conflicting variable of a different value stays; incoming renames
	dst.Variables = map[string]*Variable{"brand": {Type: "color", Value: "#0000FF"}}
	s2 := newSession(dst)
	s2.refresh()
	s2.pasteRaw(raw, false)

	if dst.Variables["brand"].Value != "#0000FF" {
		t.Fatal("existing variable was clobbered")
	}
	if len(dst.Variables) != 2 {
		t.Fatalf("conflicting var not kept both: %v", dst.Variables)
	}
	// if the copied node was a ref, its origin must have been imported
	if target.node.Type == "ref" && dst.Reusable(target.node.RefID()) == nil {
		t.Fatal("ref origin was not carried into destination doc")
	}
	if err := dst.Validate(); err != nil {
		t.Fatalf("destination invalid after paste: %v", err)
	}
}

// TestImportExport exercises SVG import into editable layers plus
// SVG/HTML/PNG export round-trips (IO-01/04/05).
func TestImportExport(t *testing.T) {
	dir := t.TempDir()
	svg := `<svg width="100" height="60"><rect x="0" y="0" width="100" height="60" fill="#FF0000"/><circle cx="30" cy="30" r="10" fill="#00FF00"/><text x="5" y="20" font-size="12">Hi</text><path d="M0 0 L10 10 Z" stroke="#000" stroke-width="2"/></svg>`
	sp := filepath.Join(dir, "in.svg")
	os.WriteFile(sp, []byte(svg), 0644)

	d := NewDocument()
	d.SetDir(dir)
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()
	if err := s.ImportSVGFile(sp); err != nil {
		t.Fatal(err)
	}
	if d.NodeCount() < 4 {
		t.Fatalf("svg import produced %d nodes", d.NodeCount())
	}
	var kinds []string
	d.Children[0].Each(func(n *Node) bool { kinds = append(kinds, n.Type); return true })
	joined := strings.Join(kinds, ",")
	for _, want := range []string{"rectangle", "ellipse", "text", "path"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %s in %s", want, joined)
		}
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("invalid after import: %v", err)
	}

	out := filepath.Join(dir, "out.svg")
	if err := s.ExportSVG(out); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	if !strings.Contains(string(data), "<rect") || !strings.Contains(string(data), "<ellipse") {
		t.Fatalf("svg export lacks shapes:\n%s", data)
	}
	h := filepath.Join(dir, "out.html")
	if err := s.ExportHTML(h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(must(os.ReadFile(h)), "font-size") {
		t.Fatal("html export missing text styles")
	}
}

func must(b []byte, err error) string {
	if err != nil {
		panic(err)
	}
	return string(b)
}

// TestDOMCaptureImport covers the browser/extension DOM-capture →
// editable layers path (IO-03/08).
func TestDOMCaptureImport(t *testing.T) {
	d := NewDocument()
	d.SetDir(t.TempDir())
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()
	payload := `{"w":800,"h":600,"nodes":[
		{"tag":"div","x":0,"y":0,"w":800,"h":80,"bg":"rgb(30,30,40)","color":"rgb(255,255,255)","fs":16,"fw":"400","radius":8,"text":""},
		{"tag":"h1","x":20,"y":20,"w":400,"h":40,"bg":"rgba(0,0,0,0)","color":"rgb(255,0,0)","fs":24,"fw":"700","radius":0,"text":"Hello"}
	]}`
	if err := s.ImportDOMCapture([]byte(payload), "test", 10, 10); err != nil {
		t.Fatal(err)
	}
	g := d.Children[0]
	if len(g.Children) != 2 {
		t.Fatalf("got %d children", len(g.Children))
	}
	h := g.Children[1]
	if h.Type != "text" || h.Str("content") != "Hello" {
		t.Fatalf("h1 became %v %q", h.Type, h.Str("content"))
	}
	if w, _ := g.Num("width"); w != 800 {
		t.Fatalf("group w=%g", w)
	}
	if got := cssColor("rgba(10,20,30,0.5)"); got != "#0A141E7F" {
		t.Fatalf("cssColor rgba: %s", got)
	}
	if got := cssColor("transparent"); got != "" {
		t.Fatalf("cssColor transparent: %q", got)
	}
	// Garbage payloads must fail without mutating the doc.
	before := d.NodeCount()
	if err := s.ImportDOMCapture([]byte("{bad"), "x", 0, 0); err == nil {
		t.Fatal("expected error")
	}
	if d.NodeCount() != before {
		t.Fatal("failed import mutated document")
	}
}

// TestCSSTokenSync covers code↔design variable exchange (IO-06).
func TestCSSTokenSync(t *testing.T) {
	dir := t.TempDir()
	d := NewDocument()
	d.SetDir(dir)
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()

	css := `:root{ --accent: #3366FF; --pad: 12px; --dark: true; --label: hello; }`
	cp := filepath.Join(dir, "tokens.css")
	os.WriteFile(cp, []byte(css), 0644)
	if err := s.ImportCSSVariables(cp); err != nil {
		t.Fatal(err)
	}
	if v := d.Variables["accent"]; v == nil || v.Type != "color" || v.Value != "#3366FF" {
		t.Fatalf("accent: %+v", d.Variables["accent"])
	}
	if v := d.Variables["pad"]; v == nil || v.Type != "number" || v.Value != 12.0 {
		t.Fatalf("pad: %+v", d.Variables["pad"])
	}
	if v := d.Variables["dark"]; v == nil || v.Value != true {
		t.Fatalf("dark: %+v", d.Variables["dark"])
	}

	h := filepath.Join(dir, "out.html")
	if err := s.ExportHTML(h); err != nil {
		t.Fatal(err)
	}
	out := must(os.ReadFile(h))
	if !strings.Contains(out, "--accent:#3366FF") || !strings.Contains(out, "--pad:12px") {
		t.Fatalf("html export missing tokens:\n%s", out[:400])
	}
	// Round-trip: importing the exported CSS yields the same variables.
	d2 := NewDocument()
	d2.SetDir(dir)
	s2 := newSession(d2)
	s2.refresh()
	if err := s2.ImportCSSVariables(h); err != nil {
		t.Fatal(err)
	}
	if v := d2.Variables["accent"]; v == nil || v.Value != "#3366FF" {
		t.Fatalf("round-trip accent: %+v", d2.Variables["accent"])
	}
}

// TestScriptNode covers SCRIPT-01..03: header inputs, isolated run,
// generated children, error surfacing, and convert-to-layers undo.
func TestScriptNode(t *testing.T) {
	f, err := os.Open("fixtures/script-node.pen")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	abs, _ := filepath.Abs("fixtures")
	d, err := Parse(f, abs)
	if err != nil {
		t.Fatal(err)
	}
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()

	var sn *expanded
	for _, r := range s.roots {
		if r.node.Type == "script" {
			sn = r
		}
	}
	if sn == nil {
		t.Fatal("no script node")
	}
	if len(sn.kids) != 3 {
		t.Fatalf("generator produced %d kids", len(sn.kids))
	}
	if b, ok := s.boxes[sn.kids[2]]; !ok || b.Y <= 0 {
		t.Fatalf("generated kid layout wrong: %v", b)
	}
	// Inputs flow through: count=3 honored; a rerun with different
	// inputs regenerates.
	sn.node.Set("inputs", map[string]any{"count": 2, "label": "X"})
	s.refresh()
	sn = s.roots[0]
	if len(sn.kids) != 2 {
		t.Fatalf("inputs rerun produced %d", len(sn.kids))
	}

	// Convert to layers: one undoable transaction (SCRIPT-03).
	before := s.roots[0].node.Type
	if err := s.convertScript(s.roots[0]); err != nil {
		t.Fatal(err)
	}
	s.refresh()
	if g := s.roots[0].node; g.Type != "group" || len(g.Children) != 2 {
		t.Fatalf("converted: %s kids=%d", g.Type, len(g.Children))
	}
	s.ws.Undo()
	s.refresh()
	if s.roots[0].node.Type != before {
		t.Fatalf("undo did not restore script node: %s", s.roots[0].node.Type)
	}
}

// TestScriptErrors covers SCRIPT-02 containment: missing file,
// infinite loop, and no-host-access errors surface without mutating
// the document.
func TestScriptErrors(t *testing.T) {
	dir := t.TempDir()
	d := NewDocument()
	d.SetDir(dir)
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()

	mk := func(uri string) *expanded {
		n := &Node{Type: "script", ID: d.newID("s"), Props: map[string]any{
			"x": 0.0, "y": 0.0, "width": 100.0, "height": 100.0, "scriptUri": uri,
		}}
		d.AddChild(nil, n)
		s.refresh()
		return s.byPath[s.pathOf(s.roots[len(s.roots)-1])]
	}
	e := mk("nope.js")
	if e.scriptErr == nil {
		t.Fatal("missing file should error")
	}
	os.WriteFile(filepath.Join(dir, "loop.js"), []byte(`function generate(){ for(;;){} }`), 0644)
	e = mk("loop.js")
	if e.scriptErr == nil || !strings.Contains(e.scriptErr.Error(), "limit") {
		t.Fatalf("loop not contained: %v", e.scriptErr)
	}
	os.WriteFile(filepath.Join(dir, "io.js"), []byte(`function generate(){ return {children: fetch('x')} }`), 0644)
	e = mk("io.js")
	if e.scriptErr == nil {
		t.Fatal("fetch must not exist in the sandbox")
	}
	// Errors never corrupted the tree.
	if err := d.Validate(); err != nil {
		t.Fatalf("doc invalid after script errors: %v", err)
	}
}

// TestToolHost covers MCP-01/02: get_app_state, execute over the
// tool-request protocol, get_style, read_skill.
func TestToolHost(t *testing.T) {
	d := NewDocument()
	d.SetDir(t.TempDir())
	TextMeasure = estimateMeasure{}
	s := newSession(d)
	s.refresh()
	h := &toolHost{sessions: map[string]*session{"/tmp/a.pen": s}}

	st, err := h.call("get_app_state", nil)
	if err != nil || st.(map[string]any)["app"] != "penpoc" {
		t.Fatalf("app state: %v %v", st, err)
	}
	res, err := h.call("execute", json.RawMessage(
		`{"filePath":"/tmp/a.pen","input":"doc.create('rectangle',{x:1,y:2,width:5,height:6,fill:'#FF0000'})"}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.NodeCount() != 1 {
		t.Fatalf("execute added %d nodes", d.NodeCount())
	}
	r := res.(map[string]any)
	if r["ok"] != true {
		t.Fatalf("execute result: %v", r)
	}
	// Bad input reports an error and leaves the doc alone.
	before := d.NodeCount()
	if _, err := h.call("execute", json.RawMessage(
		`{"filePath":"/tmp/a.pen","input":"syntax((("}`)); err == nil {
		t.Fatal("expected execute error")
	}
	if d.NodeCount() != before {
		t.Fatal("failed execute mutated document")
	}
	if _, err := h.call("execute", json.RawMessage(
		`{"filePath":"/tmp/missing.pen","input":"1"}`)); err == nil {
		t.Fatal("expected doc-not-open error")
	}
	st2, err := h.call("get_style", json.RawMessage(`{"name":"starter"}`))
	if err != nil || st2.(map[string]any)["name"] != "starter" {
		t.Fatalf("get_style: %v %v", st2, err)
	}
	if txt := readSkill(""); !strings.Contains(txt, "execute") {
		t.Fatal("SKILL.md missing")
	}
}

// TestHeadlessCLI covers CLI-01/02: validate, info, export.
func TestHeadlessCLI(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.pen")
	os.WriteFile(bad, []byte(`{"version":"2.22","children":[{"id":"a","type":"nope"}]}`), 0644)
	if handled, code := runCLI([]string{"validate", bad}); !handled || code == 0 {
		t.Fatalf("validate bad: handled=%v code=%d", handled, code)
	}
	good := filepath.Join(dir, "ok.pen")
	os.WriteFile(good, []byte(`{"version":"2.22","children":[{"id":"r","type":"rectangle","x":0,"y":0,"width":10,"height":10,"fill":"#F00"}]}`), 0644)
	if _, code := runCLI([]string{"validate", good}); code != 0 {
		t.Fatalf("validate good: %d", code)
	}
	out := filepath.Join(dir, "out.svg")
	if _, code := runCLI([]string{"export", good, "-f", "svg", "-o", out}); code != 0 {
		t.Fatalf("export: %d", code)
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "<rect") {
		t.Fatalf("cli export: %v", err)
	}
}

// TestSlides covers SLIDE-01: slide ordering, presentation nav/exit,
// and ZIP export.
func TestSlides(t *testing.T) {
	d := NewDocument()
	d.SetDir(t.TempDir())
	TextMeasure = estimateMeasure{}
	for i := 0; i < 2; i++ {
		d.AddChild(nil, &Node{Type: "frame", ID: fmt.Sprintf("f%d", i), Props: map[string]any{
			"name": fmt.Sprintf("Slide %d", i), "x": float64(i * 200), "y": 0.0, "width": 100.0, "height": 100.0,
		}})
	}
	d.AddChild(nil, &Node{Type: "rectangle", ID: "notaslide", Props: map[string]any{"x": 0.0, "y": 0.0, "width": 5.0, "height": 5.0}})
	s := newSession(d)
	s.refresh()
	if len(s.slides()) != 2 {
		t.Fatalf("slides=%d", len(s.slides()))
	}
	s.startPresent()
	if !s.presenting() || s.presentSlide().node.ID != "f0" {
		t.Fatal("present start")
	}
	s.presentNav(1)
	if s.presentSlide().node.ID != "f1" {
		t.Fatal("nav")
	}
	s.presentNav(1) // past end exits
	if s.presenting() {
		t.Fatal("should have exited")
	}
	out := filepath.Join(t.TempDir(), "slides.zip")
	if err := s.ExportSlides(out, 1); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("zip entries=%d", len(zr.File))
	}
}
