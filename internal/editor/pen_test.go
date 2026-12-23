package editor

import (
	"archive/zip"
	"blueline/internal/ble"
	"blueline/internal/markup"
	"blueline/internal/render"
	"blueline/internal/session"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func parseFixture(t *testing.T, name string) *ble.Document {
	t.Helper()
	f, err := os.Open(filepath.Join("../../fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	d, err := ble.Parse(f, "../../fixtures")
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return d
}

func TestSVGPathParser(t *testing.T) {
	g, err := render.ParseSVGPath("M0 0 L10 0 L10 10 Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Cmds) != 4 {
		t.Fatalf("cmds = %d", len(g.Cmds))
	}
	if g.Bounds.W != 10 || g.Bounds.H != 10 {
		t.Fatalf("bounds = %+v", g.Bounds)
	}
	g2, err := render.ParseSVGPath("m5 5 c0 10 20 10 20 0 z")
	if err != nil {
		t.Fatal(err)
	}
	if len(g2.Cmds) != 3 {
		t.Fatalf("relative cmds = %d", len(g2.Cmds))
	}
	g3, err := render.ParseSVGPath("M5 5 L-3 8 L4 20")
	if err != nil {
		t.Fatal(err)
	}
	if want := (ui.Rect{X: -3, Y: 5, W: 8, H: 15}); g3.Bounds != want {
		t.Fatalf("off-origin bounds = %+v, want %+v", g3.Bounds, want)
	}
}

func TestImportSVGWithRepeatedElements(t *testing.T) {
	s := newCanvas(ble.NewDocument())
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/><rect x="20" width="10" height="10"/></svg>`
	if err := s.ImportSVGString(svg, "two.svg"); err != nil {
		t.Fatal(err)
	}
	if got := s.Doc.NodeCount(); got != 3 {
		t.Fatalf("nodes = %d, want the group and two rectangles", got)
	}
}

// TestEditorOps exercises arrange/clipboard/align/flip/rotate/select
// operations on a session.
func TestEditorOps(t *testing.T) {
	d := parseFixture(t, "nested-frame.ble")
	s := newCanvas(d)

	// select the outer frame then everything at top level
	var top string
	for _, e := range s.layout().Roots {
		top = e.Path()
		break
	}
	s.Sel = []string{top}
	s.selectAll()
	if len(s.Sel) != len(s.layout().Roots) {
		t.Fatalf("selectAll: %d sel, want %d", len(s.Sel), len(s.layout().Roots))
	}

	raw, n, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}
	before := d.NodeCount()
	s.Sel = []string{top}
	s.pasteRaw(raw, false)
	if d.NodeCount() <= before || d.NodeCount()-before < n {
		t.Fatalf("paste: %d nodes (was %d, payload %d)", d.NodeCount(), before, n)
	}
	if !s.WS.Undo() || d.NodeCount() != before {
		t.Fatal("undo did not restore node count after paste")
	}

	s.Sel = []string{top}
	s.flip(true)
	e := s.FindPath(top)
	if v, _ := d.EvalBool(e.Node, "flipX", s.Doc.ThemeAt(e)); !v {
		t.Fatal("flip did not set flipX")
	}
	s.WS.Undo()
	s.InvalidateLayout() // a "frame": undo restores fresh nodes

	// align moves the node to the union's left edge (itself → no-op-ish but no error)
	s.alignSelection("hcenter")
	s.InvalidateLayout()
	if s.Status != "" {
		t.Fatalf("align status: %s", s.Status)
	}

	s.Sel = []string{top}
	s.beginRotate(ble.Point{X: 50, Y: 50})
	if s.drag == nil {
		t.Fatal("beginRotate did not start a gesture")
	}
	s.applyRotate(s.drag, ble.Point{X: 50, Y: 90}, false)
	s.drop(ble.Point{X: 50, Y: 90}, ui.InputEvent{})
	s.InvalidateLayout()
	e = s.FindPath(top)
	rot, _ := d.EvalNum(e.Node, "rotation", s.Doc.ThemeAt(e))
	if rot == 0 {
		t.Fatal("rotation not applied")
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("doc invalid after rotate: %v", err)
	}
	if !s.WS.Undo() {
		t.Fatal("rotate undo missing")
	}
}

// TestPenToolAndPathEdit exercises the pen tool commit, geometry
// round-trip, node-edit mode, point moves/inserts/deletes, and smooth
// toggling.
func TestPenToolAndPathEdit(t *testing.T) {
	d := ble.NewDocument()
	s := newCanvas(d)

	// pen: three corner points + one smooth, closed
	s.Tool = session.ToolPen
	s.penPress(ble.Point{X: 0, Y: 0})
	s.penPress(ble.Point{X: 100, Y: 0})
	s.penPress(ble.Point{X: 100, Y: 100})
	s.penDragPull(ble.Point{X: 140, Y: 100}) // smooth handles on the last point
	if s.drag == nil {
		t.Fatal("pen drag not active")
	}
	s.drag = nil
	s.pen.closed = true
	s.commitPen()
	if d.NodeCount() != 1 {
		t.Fatalf("pen commit: %d nodes", d.NodeCount())
	}
	s.InvalidateLayout()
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

	g, err := render.ParseSVGPath(geom)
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

	e := s.FindPath(s.layout().Roots[0].Path())
	s.enterPathEdit(e)
	if !s.pathEdit.active() || len(s.pathEdit.pts) != 3 {
		t.Fatalf("enterPathEdit: %q %d", s.pathEdit.path, len(s.pathEdit.pts))
	}
	s.pathEdit.pts[1].P = ble.Point{X: 120, Y: 0}
	s.writeBackPoints("move")
	s.InvalidateLayout()
	if n2 := s.FindPath(s.pathEdit.path); n2 == nil {
		t.Fatal("path edit lost node")
	}
	if g2, _ := render.ParseSVGPath(s.FindPath(s.pathEdit.path).Node.Str("geometry")); g2 == nil {
		t.Fatal("geometry invalid after move")
	}

	before := len(s.pathEdit.pts)
	s.insertPoint(0, 0.5)
	if len(s.pathEdit.pts) != before+1 {
		t.Fatalf("insert: %d pts", len(s.pathEdit.pts))
	}
	s.pathEdit.sel = 1
	s.deletePoint()
	if len(s.pathEdit.pts) != before {
		t.Fatalf("delete: %d pts", len(s.pathEdit.pts))
	}

	s.togglePointSmooth(0)
	s.exitPathEdit()
	if s.pathEdit.active() {
		t.Fatal("exitPathEdit")
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("doc invalid: %v", err)
	}
}

// TestPathSplit covers closed-loop opening and open-path splitting.
func TestPathSplit(t *testing.T) {
	d := ble.NewDocument()
	s := newCanvas(d)
	root := ble.NewNode("p1", "path", map[string]any{
		"x": 0.0, "y": 0.0, "width": 100.0, "height": 100.0,
		"geometry": "M0 0 L100 0 L100 100 L0 100 Z",
		"stroke":   "#202430",
	})
	d.AddChild(nil, root)
	s.InvalidateLayout()

	e := s.FindPath(s.layout().Roots[0].Path())
	s.enterPathEdit(e)
	s.pathEdit.sel = 1
	s.splitAtPoint()
	s.InvalidateLayout()
	if n := d.Find("p1"); n == nil || strings.HasSuffix(n.Str("geometry"), "Z") {
		t.Fatalf("closed split should open the path: %v", n)
	}
	if !s.WS.Undo() {
		t.Fatal("split undo")
	}
	s.InvalidateLayout()
	s.exitPathEdit()
	if !s.WS.Redo() {
		t.Fatal("split redo")
	}
	s.InvalidateLayout()

	// split the open path at a middle point → two nodes
	e = s.FindPath(s.layout().Roots[0].Path())
	s.enterPathEdit(e)
	s.pathEdit.sel = 2
	s.splitAtPoint()
	if d.NodeCount() != 2 {
		t.Fatalf("open split: %d nodes", d.NodeCount())
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("invalid after split: %v", err)
	}
}

// TestComponentFlows covers duplicate→instance, slot insertion,
// paste-into-slot and go-to-component.
func TestComponentFlows(t *testing.T) {
	d := parseFixture(t, "components.ble")
	s := newCanvas(d)

	var origin *ble.Expanded
	var visit func(list []*ble.Expanded)
	visit = func(list []*ble.Expanded) {
		for _, e := range list {
			if e.Node.Reusable() && origin == nil {
				origin = e
			}
			visit(e.Children)
		}
	}
	visit(s.Layout().Roots)
	if origin == nil {
		t.Fatal("no reusable origin in fixture")
	}

	// duplicating an origin creates an instance, not a copy
	before := d.NodeCount()
	s.Sel = []string{origin.Path()}
	s.duplicate()
	s.InvalidateLayout()
	var ref *ble.Node
	d.EachNode(func(n *ble.Node) bool {
		if n.Type == "ref" && n.RefID() == origin.Node.ID {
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
	exp := s.FindPath(ref.ID)
	var slot *ble.Expanded
	visit2 := func(_ []*ble.Expanded) {}
	_ = visit2
	var findSlot func(list []*ble.Expanded)
	findSlot = func(list []*ble.Expanded) {
		for _, e := range list {
			if slot == nil {
				if _, _, ok := s.slotTarget(e); ok {
					slot = e
				}
			}
			findSlot(e.Children)
		}
	}
	findSlot(exp.Children)
	if slot != nil {
		s.Sel = []string{slot.Path()}
		if comp := s.Doc.Components()[0]; comp != nil {
			s.insertIntoSlot(comp.ID)
			s.InvalidateLayout()
			desc, _ := ref.Get("descendants")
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

	s.Sel = []string{s.FindPath(ref.ID).Path()}
	s.goToComponent()
	if len(s.Sel) != 1 {
		t.Fatalf("goToComponent sel=%v", s.Sel)
	}
	if s.FindPath(s.Sel[0]).Node != origin.Node && s.FindPath(s.Sel[0]).Source != origin.Node {
		t.Fatal("goToComponent did not select the origin")
	}
}

// TestCrossDocClipboard pastes a component ref + variables from one
// document into another and verifies defs/vars travel and conflicts
// keep both values.
func TestCrossDocClipboard(t *testing.T) {
	src := parseFixture(t, "components.ble")
	s := newCanvas(src)

	// copy an instance node if any ref exists, else the origin
	var target *ble.Expanded
	var visit func(list []*ble.Expanded)
	visit = func(list []*ble.Expanded) {
		for _, e := range list {
			if target == nil && (e.Node.Type == "ref" || e.Node.Reusable()) {
				target = e
			}
			visit(e.Children)
		}
	}
	visit(s.Layout().Roots)
	if target == nil {
		t.Fatal("no component in fixture")
	}
	// source doc gets a variable the copy needs
	src.Variables = map[string]*ble.Variable{"brand": {Type: "color", Value: "#FF0000"}}
	target.Node.Set("fill", "$brand")
	s.Sel = []string{target.Path()}
	raw, _, err := s.clipboardString()
	if err != nil {
		t.Fatal(err)
	}

	dst := ble.NewDocument()
	// conflicting variable of a different value stays; incoming renames
	dst.Variables = map[string]*ble.Variable{"brand": {Type: "color", Value: "#0000FF"}}
	s2 := newCanvas(dst)
	s2.pasteRaw(raw, false)

	if dst.Variables["brand"].Value != "#0000FF" {
		t.Fatal("existing variable was clobbered")
	}
	if len(dst.Variables) != 2 {
		t.Fatalf("conflicting var not kept both: %v", dst.Variables)
	}
	// if the copied node was a ref, its origin must have been imported
	if target.Node.Type == "ref" && dst.Reusable(target.Node.RefID()) == nil {
		t.Fatal("ref origin was not carried into destination doc")
	}
	if err := dst.Validate(); err != nil {
		t.Fatalf("destination invalid after paste: %v", err)
	}
}

// TestImportExport exercises SVG import into editable layers plus
// SVG/HTML/PNG export round-trips.
func TestImportExport(t *testing.T) {
	dir := t.TempDir()
	svg := `<svg width="100" height="60"><rect x="0" y="0" width="100" height="60" fill="#FF0000"/><circle cx="30" cy="30" r="10" fill="#00FF00"/><text x="5" y="20" font-size="12">Hi</text><path d="M0 0 L10 10 Z" stroke="#000" stroke-width="2"/></svg>`
	sp := filepath.Join(dir, "in.svg")
	_ = os.WriteFile(sp, []byte(svg), 0o644)

	d := ble.NewDocument()
	d.SetDir(dir)
	s := newCanvas(d)
	if err := s.ImportSVGFile(sp); err != nil {
		t.Fatal(err)
	}
	if d.NodeCount() < 4 {
		t.Fatalf("svg import produced %d nodes", d.NodeCount())
	}
	var kinds []string
	d.Children[0].Each(func(n *ble.Node) bool { kinds = append(kinds, n.Type); return true })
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
	if err := s.Export(out, "svg", 0); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	if !strings.Contains(string(data), "<rect") || !strings.Contains(string(data), "<ellipse") {
		t.Fatalf("svg export lacks shapes:\n%s", data)
	}
	h := filepath.Join(dir, "out.html")
	if _, err := s.ExportHTMLAs(h, markup.Options{}); err != nil {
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

// TestCSSTokenSync covers exporting design variables as CSS custom properties.
func TestCSSTokenSync(t *testing.T) {
	dir := t.TempDir()
	d := ble.NewDocument()
	d.SetDir(dir)
	d.Variables = map[string]*ble.Variable{
		"accent": {Type: "color", Value: "#3366FF"},
		"pad":    {Type: "number", Value: 12.0},
	}
	s := session.New(d)

	h := filepath.Join(dir, "out.html")
	if _, err := s.ExportHTMLAs(h, markup.Options{}); err != nil {
		t.Fatal(err)
	}
	out := must(os.ReadFile(h))
	if !strings.Contains(out, "--accent:#3366FF") || !strings.Contains(out, "--pad:12px") {
		t.Fatalf("html export missing tokens:\n%s", out[:400])
	}
}

// TestScriptNode covers declared inputs, isolated run,
// generated children, error surfacing, and convert-to-layers undo.
func TestScriptNode(t *testing.T) {
	f, err := os.Open("../../fixtures/script-node.ble")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	abs, _ := filepath.Abs("../../fixtures")
	d, err := ble.Parse(f, abs)
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(d)

	var sn *ble.Expanded
	for _, r := range s.Layout().Roots {
		if r.Node.Type == "script" {
			sn = r
		}
	}
	if sn == nil {
		t.Fatal("no script node")
	}
	if len(sn.Children) != 3 {
		t.Fatalf("generator produced %d kids", len(sn.Children))
	}
	if b, ok := s.Layout().Boxes[sn.Children[2]]; !ok || b.Y <= 0 {
		t.Fatalf("generated kid layout wrong: %v", b)
	}
	// Inputs flow through: count=3 honored; a rerun with different
	// inputs regenerates.
	sn.Node.Set("inputs", map[string]any{"count": 2, "label": "X"})
	s.InvalidateLayout()
	sn = s.Layout().Roots[0]
	if len(sn.Children) != 2 {
		t.Fatalf("inputs rerun produced %d", len(sn.Children))
	}

	// Convert to layers: one undoable transaction.
	before := s.Layout().Roots[0].Node.Type
	if err := s.WS.ConvertScript(s.Layout().Roots[0].Node, s.Measurer()); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	if g := s.Layout().Roots[0].Node; g.Type != "group" || len(g.Children()) != 2 {
		t.Fatalf("converted: %s kids=%d", g.Type, len(g.Children()))
	}
	s.WS.Undo()
	s.InvalidateLayout()
	if s.Layout().Roots[0].Node.Type != before {
		t.Fatalf("undo did not restore script node: %s", s.Layout().Roots[0].Node.Type)
	}
}

// TestScriptErrors covers containment of missing file,
// infinite loop, and no-host-access errors surface without mutating
// the document.
func TestScriptErrors(t *testing.T) {
	dir := t.TempDir()
	d := ble.NewDocument()
	d.SetDir(dir)
	s := session.New(d)

	mk := func(uri string) *ble.Expanded {
		n := ble.NewNode(d.NewID("s"), "script", map[string]any{
			"x": 0.0, "y": 0.0, "width": 100.0, "height": 100.0, "scriptUri": uri,
		})
		d.AddChild(nil, n)
		s.InvalidateLayout()
		return s.FindPath(s.Layout().Roots[len(s.Layout().Roots)-1].Path())
	}
	e := mk("nope.ts")
	if e.ScriptError == nil {
		t.Fatal("missing file should error")
	}
	_ = os.WriteFile(filepath.Join(dir, "loop.ts"), []byte(`export default { generate() { for(;;){} } }`), 0o644)
	e = mk("loop.ts")
	if e.ScriptError == nil || !strings.Contains(e.ScriptError.Error(), "limit") {
		t.Fatalf("loop not contained: %v", e.ScriptError)
	}
	_ = os.WriteFile(filepath.Join(dir, "io.ts"), []byte(`export default { generate() { return {children: fetch('x')} } }`), 0o644)
	e = mk("io.ts")
	if e.ScriptError == nil {
		t.Fatal("fetch must not exist in the sandbox")
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("doc invalid after script errors: %v", err)
	}
}

// TestSlides covers slide ordering, presentation nav/exit,
// and ZIP export.
func TestSlides(t *testing.T) {
	d := ble.NewDocument()
	d.SetDir(t.TempDir())
	for i := range 2 {
		d.AddChild(nil, ble.NewNode(fmt.Sprintf("f%d", i), "frame", map[string]any{
			"name": fmt.Sprintf("Slide %d", i), "x": float64(i * 200), "y": 0.0, "width": 100.0, "height": 100.0,
		}))
	}
	d.AddChild(nil, ble.NewNode("notaslide", "rectangle", map[string]any{"x": 0.0, "y": 0.0, "width": 5.0, "height": 5.0}))
	s := newCanvas(d)
	if len(s.Slides()) != 2 {
		t.Fatalf("slides=%d", len(s.Slides()))
	}
	s.startPresent()
	if !s.present.active() || s.presentSlide().Node.ID != "f0" {
		t.Fatal("present start")
	}
	s.presentNav(1)
	if s.presentSlide().Node.ID != "f1" {
		t.Fatal("nav")
	}
	s.presentNav(1)
	if s.present.active() {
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

func TestImportSVGKeepsRectAndTextPositions(t *testing.T) {
	s := newCanvas(ble.NewDocument())
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><text x="5" y="8">Hi</text><rect x="20" y="30" width="10" height="10"/></svg>`
	if err := s.ImportSVGString(svg, "pos.svg"); err != nil {
		t.Fatal(err)
	}
	group := s.Doc.Children[0]
	text, rect := group.Children()[0], group.Children()[1]
	if dx, dy := rect.NumOr("x", 0)-text.NumOr("x", 0), rect.NumOr("y", 0)-text.NumOr("y", 0); dx != 15 || dy != 22 {
		t.Errorf("rect offset from text = %v,%v, want 15,22", dx, dy)
	}
	if text.Str("width") != "fit_content" || text.Str("height") != "fit_content" {
		t.Errorf("text sizing = %v x %v, want fit_content", text.Value("width"), text.Value("height"))
	}
	if len(s.Sel) != 1 || s.FindPath(s.Sel[0]) == nil || s.FindPath(s.Sel[0]).Node != group {
		t.Errorf("selection after import = %v, want the imported group", s.Sel)
	}
}

func TestPathEditInsideAFrameKeepsItsPosition(t *testing.T) {
	s := nestedSession(t)
	p := s.Doc.FindLocal("p")
	s.enterPathEdit(s.FindPath("box/p"))
	if x, y := p.NumOr("x", -1), p.NumOr("y", -1); x != 10 || y != 100 {
		t.Fatalf("entering path edit moved the path to %v,%v, want 10,100", x, y)
	}
	s.writeBackPoints("Edit path")
	if x, y := p.NumOr("x", -1), p.NumOr("y", -1); x != 10 || y != 100 {
		t.Fatalf("writing points back moved the path to %v,%v, want 10,100", x, y)
	}
	s.pathEdit.sel = 1
	s.splitAtPoint()
	box := s.Doc.FindLocal("box")
	tail := box.Children()[len(box.Children())-1]
	if x, y := p.NumOr("x", -1), p.NumOr("y", -1); x != 10 || y != 100 {
		t.Errorf("split head at %v,%v, want 10,100", x, y)
	}
	if tail == p || tail.Parent() != box || tail.NumOr("x", -1) != 35 || tail.NumOr("y", -1) != 100 {
		t.Errorf("split tail %s at %v,%v, want a new path at 35,100 in box", tail.ID, tail.NumOr("x", -1), tail.NumOr("y", -1))
	}
}

func TestPenPathInsideAnEnteredFrameIsParentRelative(t *testing.T) {
	s := nestedSession(t)
	s.Enter = "box"
	s.Tool = session.ToolPen
	s.penPress(ble.Point{X: 120, Y: 70})
	s.penPress(ble.Point{X: 160, Y: 70})
	s.penPress(ble.Point{X: 160, Y: 110})
	s.drag = nil
	s.commitPen()
	if len(s.Sel) != 1 || !strings.HasPrefix(s.Sel[0], "box/") {
		t.Fatalf("selection after pen commit = %v, want the path inside box", s.Sel)
	}
	n := s.FindPath(s.Sel[0]).Node
	if x, y := n.NumOr("x", -1), n.NumOr("y", -1); x != 20 || y != 20 {
		t.Errorf("pen path at %v,%v, want 20,20 within box", x, y)
	}
}

func TestPathEditKeepsAStraightLineInPlace(t *testing.T) {
	d, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"path","id":"line","x":40,"y":30,"width":60,"height":0,"geometry":"M10 5 L70 5","stroke":"#000000"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(d)
	s.enterPathEdit(s.layout().Roots[0])
	if len(s.pathEdit.pts) != 2 {
		t.Fatalf("points = %d", len(s.pathEdit.pts))
	}
	if a, b := s.pathEdit.pts[0].P, s.pathEdit.pts[1].P; a != (ble.Point{X: 40, Y: 30}) || b != (ble.Point{X: 100, Y: 30}) {
		t.Errorf("line runs from %v to %v, want (40,30) to (100,30)", a, b)
	}
}

func TestPenGeometryWritesPlainNumbers(t *testing.T) {
	pts := []penPoint{{P: ble.Point{X: 0, Y: 0}}, {P: ble.Point{X: 1_200_000.25, Y: 1.0049}}}
	if got, want := penGeometry(pts, false, 0, 0), "M0 0L1200000.25 1.005"; got != want {
		t.Fatalf("geometry = %q, want %q", got, want)
	}
}

func TestPathEditDragsAPointWithItsHandlesAndMirrorsAHandle(t *testing.T) {
	d, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"path","id":"wave","x":0,"y":0,"width":60,"height":10,"geometry":"M0 0C10 0 20 10 30 10C40 10 50 0 60 0","stroke":"#000000"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(d)
	s.enterPathEdit(s.layout().Roots[0])
	drag := func(from, to ble.Point, alt bool) {
		t.Helper()
		if !s.pathEditPress(from, mods{}) {
			t.Fatalf("no grip at %v", from)
		}
		ev := ui.InputEvent{}
		if alt {
			ev.Mods = ui.Alt
		}
		s.pathEdit.drag(s, s.drag, ble.Point{X: (from.X + to.X) / 2, Y: (from.Y + to.Y) / 2}, ev)
		s.pathEdit.drag(s, s.drag, to, ev)
		s.pathEdit.release(s, s.drag)
		s.drag = nil
	}
	drag(ble.Point{X: 30, Y: 10}, ble.Point{X: 30, Y: 30}, false)
	pt := s.pathEdit.pts[1]
	if pt.P != (ble.Point{X: 30, Y: 30}) || *pt.C1 != (ble.Point{X: 20, Y: 30}) || *pt.C2 != (ble.Point{X: 40, Y: 30}) {
		t.Fatalf("moved point = %v, handles %v %v, want (30,30) with handles (20,30) (40,30)", pt.P, *pt.C1, *pt.C2)
	}
	drag(ble.Point{X: 40, Y: 30}, ble.Point{X: 40, Y: 40}, false)
	if pt := s.pathEdit.pts[1]; *pt.C2 != (ble.Point{X: 40, Y: 40}) || *pt.C1 != (ble.Point{X: 20, Y: 20}) {
		t.Fatalf("handles %v %v, want the outgoing at (40,40) and the incoming mirrored to (20,20)", *pt.C1, *pt.C2)
	}
	drag(ble.Point{X: 20, Y: 20}, ble.Point{X: 10, Y: 20}, true)
	if pt := s.pathEdit.pts[1]; *pt.C1 != (ble.Point{X: 10, Y: 20}) || *pt.C2 != (ble.Point{X: 40, Y: 40}) {
		t.Fatalf("handles %v %v, want only the incoming moved with Alt", *pt.C1, *pt.C2)
	}
}

func TestGoToComponentSelectsTheOriginNotAnEarlierInstance(t *testing.T) {
	d, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"ref","id":"copy","ref":"button","x":0,"y":0},
 {"type":"frame","id":"button","reusable":true,"x":200,"y":0,"width":80,"height":32}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(d)
	s.Sel = []string{"copy"}
	s.goToComponent()
	if !slices.Equal(s.Sel, []string{"button"}) {
		t.Fatalf("selection = %v, want the component button", s.Sel)
	}
}
