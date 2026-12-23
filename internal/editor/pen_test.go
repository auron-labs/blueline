package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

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
