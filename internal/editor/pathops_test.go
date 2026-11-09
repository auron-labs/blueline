package editor

import (
	"math"
	"strings"
	"testing"

	"penpoc/internal/pen"
)

func pathSession(t *testing.T, document string) *session {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(document), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return s
}

// pagedSession puts children in a 300 by 300 white page frame at (200, 100).
func pagedSession(t *testing.T, children string) *session {
	return pathSession(t, `{"version":"2.22","variables":{"ink":{"type":"color","value":"#112233"}},"children":[
	  {"id":"page","type":"frame","layout":"none","x":200,"y":100,"width":300,"height":300,"fill":"#FFFFFF","children":[`+children+`]}]}`)
}

// pathArea is the area enclosed by a path node's geometry, curves sampled.
func pathArea(t *testing.T, n *pen.Node) float64 {
	t.Helper()
	g, err := parseSVGPath(n.Str("geometry"))
	if err != nil {
		t.Fatalf("geometry %q: %v", n.Str("geometry"), err)
	}
	var area, x0, y0, cx, cy float64
	for _, c := range g.cmds {
		p := func(i int) (float64, float64) { return float64(c.pts[i]), float64(c.pts[i+1]) }
		switch c.op {
		case 'M':
			x0, y0 = p(0)
			cx, cy = x0, y0
		case 'L':
			x, y := p(0)
			area += cx*y - x*cy
			cx, cy = x, y
		case 'C':
			x1, y1 := p(0)
			x2, y2 := p(2)
			x3, y3 := p(4)
			const steps = 64
			sx, sy := cx, cy
			for i := 1; i <= steps; i++ {
				u := float64(i) / steps
				v := 1 - u
				x := v*v*v*sx + 3*v*v*u*x1 + 3*v*u*u*x2 + u*u*u*x3
				y := v*v*v*sy + 3*v*v*u*y1 + 3*v*u*u*y2 + u*u*u*y3
				area += cx*y - x*cy
				cx, cy = x, y
			}
		case 'Z':
			area += cx*y0 - x0*cy
			cx, cy = x0, y0
		}
	}
	return math.Abs(area) / 2
}

// selectIDs selects children of the page frame by id.
func (s *session) selectIDs(ids ...string) {
	s.sel = nil
	for _, id := range ids {
		s.sel = append(s.sel, "page/"+id)
	}
}

func nodeByID(t *testing.T, s *session, id string) *pen.Node {
	t.Helper()
	n := s.doc.FindLocal(id)
	if n == nil {
		t.Fatalf("no node %q", id)
	}
	return n
}

func checkArea(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > want*0.003 {
		t.Errorf("%s area = %.2f, want %.2f", name, got, want)
	}
}

const squares = `{"id":"a","type":"rectangle","x":0,"y":0,"width":100,"height":100,"fill":"#FF0000"},
	{"id":"b","type":"rectangle","x":50,"y":0,"width":100,"height":100,"fill":"#00FF00"}`

func TestBooleanOperationsOfOverlappingSquares(t *testing.T) {
	for op, want := range map[string]float64{"union": 15000, "subtract": 5000, "intersect": 5000, "exclude": 10000} {
		s := pagedSession(t, squares)
		s.selectIDs("a", "b")
		s.combineSelection(op)
		if s.status != "" {
			t.Fatalf("%s: %s", op, s.status)
		}
		page := nodeByID(t, s, "page")
		if len(page.Children) != 1 || page.Children[0].Type != "path" {
			t.Fatalf("%s left %d children", op, len(page.Children))
		}
		checkArea(t, op, pathArea(t, page.Children[0]), want)
	}
}

func TestBooleanOperationsKeepCurvesAccurate(t *testing.T) {
	big := `{"id":"big","type":"rectangle","x":-50,"y":-50,"width":300,"height":300,"fill":"#FF0000"}`
	cases := []struct {
		name, shape string
		want        float64
	}{
		{"circle", `{"id":"s","type":"ellipse","x":0,"y":0,"width":100,"height":100}`, math.Pi * 2500},
		{"ellipse", `{"id":"s","type":"ellipse","x":0,"y":0,"width":120,"height":60}`, math.Pi * 60 * 30},
		{"half pie", `{"id":"s","type":"ellipse","x":0,"y":0,"width":100,"height":100,"startAngle":0,"sweepAngle":180}`, math.Pi * 2500 / 2},
		{"ring", `{"id":"s","type":"ellipse","x":0,"y":0,"width":100,"height":100,"innerRadius":0.5}`, math.Pi * 2500 * 0.75},
		{"rounded rectangle", `{"id":"s","type":"rectangle","x":0,"y":0,"width":100,"height":100,"cornerRadius":20}`, 10000 - (4-math.Pi)*400},
		{"per-corner radii", `{"id":"s","type":"rectangle","x":0,"y":0,"width":100,"height":100,"cornerRadius":[40,0,0,0]}`, 10000 - (1-math.Pi/4)*1600},
		{"hexagon", `{"id":"s","type":"polygon","x":0,"y":0,"width":100,"height":100,"polygonCount":6}`, 3 * math.Sqrt(3) / 2 * 2500},
		{"bezier path", `{"id":"s","type":"path","x":0,"y":0,"width":100,"height":100,"viewBox":[0,0,100,100],"geometry":"M0 50C0 -16.67 100 -16.67 100 50C100 116.67 0 116.67 0 50Z"}`, 0},
	}
	for _, c := range cases {
		s := pagedSession(t, big+","+c.shape)
		want := c.want
		if want == 0 { // measured on the original geometry
			want = pathArea(t, nodeByID(t, s, "s"))
		}
		s.selectIDs("big", "s")
		s.combineSelection("intersect")
		if s.status != "" {
			t.Fatalf("%s: %s", c.name, s.status)
		}
		checkArea(t, c.name, pathArea(t, nodeByID(t, s, "page").Children[0]), want)
	}
}

func TestSubtractCutsAHoleThatRendersAsOne(t *testing.T) {
	s := pagedSession(t, `{"id":"disc","type":"ellipse","x":50,"y":50,"width":200,"height":200,"fill":"#FF0000"},
	  {"id":"hole","type":"ellipse","x":100,"y":100,"width":100,"height":100,"fill":"#0000FF"}`)
	s.selectIDs("disc", "hole")
	s.combineSelection("subtract")
	if s.status != "" {
		t.Fatal(s.status)
	}
	checkArea(t, "ring", pathArea(t, nodeByID(t, s, "page").Children[0]), math.Pi*(100*100-50*50))

	img := s.renderRegion(pen.Rect{X: 200, Y: 100, W: 300, H: 300}, 1)
	at := func(x, y int) [3]uint8 { c := img.RGBAAt(x, y); return [3]uint8{c.R, c.G, c.B} }
	if got := at(150, 70); got != [3]uint8{255, 0, 0} {
		t.Errorf("ring pixel = %v, want red", got)
	}
	if got := at(150, 150); got != [3]uint8{255, 255, 255} {
		t.Errorf("hole pixel = %v, want the page showing through", got)
	}
	if got := at(5, 5); got != [3]uint8{255, 255, 255} {
		t.Errorf("outside pixel = %v, want the page", got)
	}
}

func TestBooleanHonoursRotationAndFlips(t *testing.T) {
	s := pagedSession(t, `{"id":"anchor","type":"rectangle","x":0,"y":0,"width":10,"height":10,"fill":"#FF0000"},
	  {"id":"bar","type":"rectangle","x":50,"y":0,"width":100,"height":20,"rotation":90}`)
	s.selectIDs("anchor", "bar")
	s.combineSelection("union")
	if s.status != "" {
		t.Fatal(s.status)
	}
	n := nodeByID(t, s, "page").Children[0]
	// The bar turns clockwise about its top-left corner onto x 30..50, y 0..100.
	got := [4]float64{n.NumOr("x", -1), n.NumOr("y", -1), n.NumOr("width", -1), n.NumOr("height", -1)}
	if got != [4]float64{0, 0, 50, 100} {
		t.Errorf("rotated union box = %v, want [0 0 50 100]", got)
	}
	if n.Has("rotation") {
		t.Error("the result still carries a rotation")
	}

	for _, flip := range []struct {
		prop string
		want float64
	}{{"", 1250}, {`,"flipX":true`, 2500}} {
		s := pagedSession(t, `{"id":"tri","type":"path","x":0,"y":0,"width":100,"height":100,"geometry":"M0 0L100 0L0 100Z"`+flip.prop+`},
		  {"id":"box","type":"rectangle","x":50,"y":0,"width":50,"height":50}`)
		s.selectIDs("tri", "box")
		s.combineSelection("intersect")
		if s.status != "" {
			t.Fatal(s.status)
		}
		checkArea(t, "triangle"+flip.prop, pathArea(t, nodeByID(t, s, "page").Children[0]), flip.want)
	}
}

func TestBooleanResultKeepsParentZOrderAndBottomStyle(t *testing.T) {
	s := pagedSession(t, `{"id":"below","type":"rectangle","x":0,"y":0,"width":10,"height":10},
	  {"id":"a","type":"rectangle","x":0,"y":0,"width":100,"height":100,"fill":"$ink","stroke":"#FF0000","strokeWidth":3,"opacity":0.5},
	  {"id":"between","type":"rectangle","x":0,"y":0,"width":10,"height":10},
	  {"id":"b","type":"ellipse","x":50,"y":50,"width":100,"height":100,"fill":"#00FF00"},
	  {"id":"above","type":"rectangle","x":0,"y":0,"width":10,"height":10}`)
	s.selectIDs("b", "a")
	s.combineSelection("union")
	if s.status != "" {
		t.Fatal(s.status)
	}
	page := nodeByID(t, s, "page")
	var order []string
	for _, c := range page.Children {
		order = append(order, c.ID)
	}
	if got := strings.Join(order, " "); got != "below path-1 between above" {
		t.Fatalf("children = %s", got)
	}
	r := page.Children[1]
	if r.Props["fill"] != "$ink" || r.Props["stroke"] != "#FF0000" || r.NumOr("opacity", 0) != 0.5 || r.NumOr("strokeWidth", 0) != 3 {
		t.Errorf("result did not take the bottom shape's appearance: %v", r.Props)
	}
	if len(s.sel) != 1 || s.sel[0] != "page/"+r.ID {
		t.Errorf("selection = %v, want the result", s.sel)
	}
	// Placed relative to its parent, not the canvas.
	if x, y := r.NumOr("x", -1), r.NumOr("y", -1); x != 0 || y != 0 {
		t.Errorf("result at %v,%v, want 0,0 in the page", x, y)
	}
}

func TestBooleanInsideAutoLayoutStaysWhereTheShapesWere(t *testing.T) {
	s := pathSession(t, `{"version":"2.22","children":[{"id":"row","type":"frame","layout":"horizontal","gap":10,"padding":20,"x":0,"y":0,"width":400,"height":200,"children":[
	  {"id":"a","type":"rectangle","width":50,"height":50},{"id":"b","type":"rectangle","width":50,"height":50}]}]}`)
	s.sel = []string{"row/a", "row/b"}
	s.combineSelection("union")
	if s.status != "" {
		t.Fatal(s.status)
	}
	r := nodeByID(t, s, "row").Children[0]
	if r.Str("layoutPosition") != "absolute" || r.NumOr("x", -1) != 20 || r.NumOr("y", -1) != 20 || r.NumOr("width", 0) != 110 {
		t.Errorf("result = %v", r.Props)
	}
}

func TestBooleanIsOneUndoStep(t *testing.T) {
	s := pagedSession(t, squares)
	before, _ := s.doc.Bytes()
	depth := s.ws.UndoDepth()
	s.selectIDs("a", "b")
	s.combineSelection("exclude")
	if got := s.ws.UndoDepth() - depth; got != 1 {
		t.Fatalf("added %d undo steps", got)
	}
	s.ws.Undo()
	after, _ := s.doc.Bytes()
	if string(before) != string(after) {
		t.Error("undo did not restore the shapes")
	}
}

func TestBooleanRefusesWithoutChangingTheDesign(t *testing.T) {
	cases := []struct {
		name, children, op, want string
		ids                      []string
	}{
		{"disjoint intersect", `{"id":"a","type":"rectangle","x":0,"y":0,"width":10,"height":10},{"id":"b","type":"rectangle","x":100,"y":100,"width":10,"height":10}`, "intersect", "don't overlap", []string{"a", "b"}},
		{"subtract everything", `{"id":"a","type":"rectangle","x":10,"y":10,"width":10,"height":10},{"id":"b","type":"rectangle","x":0,"y":0,"width":50,"height":50}`, "subtract", "Nothing is left", []string{"a", "b"}},
		{"one shape", `{"id":"a","type":"rectangle","x":0,"y":0,"width":10,"height":10}`, "union", "two or more", []string{"a"}},
		{"text", `{"id":"a","type":"rectangle","x":0,"y":0,"width":10,"height":10},{"id":"t","type":"text","content":"Hi","x":0,"y":0}`, "union", "Text", []string{"a", "t"}},
		{"frame", `{"id":"a","type":"rectangle","x":0,"y":0,"width":10,"height":10},{"id":"f","type":"frame","x":0,"y":0,"width":10,"height":10}`, "union", "can't be combined", []string{"a", "f"}},
	}
	for _, c := range cases {
		s := pagedSession(t, c.children)
		before, _ := s.doc.Bytes()
		depth := s.ws.UndoDepth()
		s.selectIDs(c.ids...)
		s.combineSelection(c.op)
		after, _ := s.doc.Bytes()
		if !strings.Contains(s.status, c.want) {
			t.Errorf("%s: status %q, want %q", c.name, s.status, c.want)
		}
		if string(before) != string(after) || s.ws.UndoDepth() != depth {
			t.Errorf("%s changed the design", c.name)
		}
	}
}

func TestBooleanSelfIntersectingPathResolvesItsOverlap(t *testing.T) {
	// A bow tie crosses itself; its two lobes are 2500 each.
	s := pagedSession(t, `{"id":"bow","type":"path","x":0,"y":0,"width":100,"height":100,"geometry":"M0 0L100 100L100 0L0 100Z"},
	  {"id":"cover","type":"rectangle","x":-10,"y":-10,"width":200,"height":200}`)
	s.selectIDs("bow", "cover")
	s.combineSelection("intersect")
	if s.status != "" {
		t.Fatal(s.status)
	}
	checkArea(t, "bow tie", pathArea(t, nodeByID(t, s, "page").Children[0]), 5000)
}

func TestOutlineStrokeAreaIsWidthTimesLength(t *testing.T) {
	cases := []struct {
		name, props string
		want        float64
	}{
		{"butt cap", ``, 1000},
		{"square cap", `,"strokeLinecap":"square"`, 1100},
		{"round cap", `,"strokeLinecap":"round"`, 1000 + math.Pi*25},
	}
	for _, c := range cases {
		s := pagedSession(t, `{"id":"line","type":"path","x":0,"y":0,"width":100,"height":0.001,"geometry":"M0 0L100 0","stroke":"#FF0000","strokeWidth":10`+c.props+`}`)
		s.selectIDs("line")
		s.outlineSelection()
		if s.status != "" {
			t.Fatalf("%s: %s", c.name, s.status)
		}
		page := nodeByID(t, s, "page")
		if len(page.Children) != 1 {
			t.Fatalf("%s: %d children, want the line replaced by its outline", c.name, len(page.Children))
		}
		checkArea(t, c.name, pathArea(t, page.Children[0]), c.want)
	}
}

func TestOutlineStrokeHonoursAlignmentAndKeepsTheFill(t *testing.T) {
	for align, want := range map[string]float64{"center": 4000, "inner": 3600, "outer": 4400} {
		s := pagedSession(t, `{"id":"box","type":"rectangle","x":20,"y":20,"width":100,"height":100,"fill":"#FFFFFF","stroke":"#FF0000","strokeWidth":10,"strokeAlignment":"`+align+`"}`)
		s.selectIDs("box")
		s.outlineSelection()
		if s.status != "" {
			t.Fatalf("%s: %s", align, s.status)
		}
		page := nodeByID(t, s, "page")
		if len(page.Children) != 2 || page.Children[0].ID != "box" {
			t.Fatalf("%s: children %v", align, page.Children)
		}
		if page.Children[0].Has("stroke") || !page.Children[0].Has("fill") {
			t.Errorf("%s: the shape should keep its fill and lose its stroke: %v", align, page.Children[0].Props)
		}
		ring := page.Children[1]
		checkArea(t, align, pathArea(t, ring), want)
		if ring.Props["fill"] != "#FF0000" {
			t.Errorf("%s: outline fill = %v", align, ring.Props["fill"])
		}
	}
}

func TestOutlineStrokeKeepsTheTokenBinding(t *testing.T) {
	s := pagedSession(t, `{"id":"ring","type":"ellipse","x":20,"y":20,"width":100,"height":100,"stroke":"$ink","strokeWidth":6,"rotation":30}`)
	s.selectIDs("ring")
	depth := s.ws.UndoDepth()
	s.outlineSelection()
	if s.status != "" {
		t.Fatal(s.status)
	}
	if got := s.ws.UndoDepth() - depth; got != 1 {
		t.Errorf("added %d undo steps", got)
	}
	out := nodeByID(t, s, "page").Children[0]
	if out.Props["fill"] != "$ink" {
		t.Errorf("outline fill = %v, want the bound token", out.Props["fill"])
	}
	want := math.Pi * (53*53 - 47*47)
	checkArea(t, "ellipse ring", pathArea(t, out), want)
}

func TestOutlineStrokeNeedsAStroke(t *testing.T) {
	s := pagedSession(t, `{"id":"box","type":"rectangle","x":0,"y":0,"width":10,"height":10,"fill":"#FFFFFF"}`)
	before, _ := s.doc.Bytes()
	s.selectIDs("box")
	s.outlineSelection()
	after, _ := s.doc.Bytes()
	if !strings.Contains(s.status, "no stroke") || string(before) != string(after) {
		t.Errorf("status %q, changed %v", s.status, string(before) != string(after))
	}
}

func TestAgentsCombineAndOutlineThroughExecute(t *testing.T) {
	f := newInspectFixture(t)
	f.mustExecute(`doc.create("rectangle", {x: 0, y: 0, width: 100, height: 100, fill: "#FF0000"}); doc.create("ellipse", {x: 50, y: 0, width: 100, height: 100, fill: "#00FF00"})`)
	var ids []string
	f.s.doc.EachNode(func(n *pen.Node) bool { ids = append(ids, n.ID); return true })
	f.editsOne(`const id = doc.boolean("union", ["` + ids[0] + `", "` + ids[1] + `"]); doc.set(id, "stroke", "#000000"); doc.outlineStroke(id)`)
	var types []string
	f.s.doc.EachNode(func(n *pen.Node) bool { types = append(types, n.Type); return true })
	if strings.Join(types, " ") != "path path" {
		t.Fatalf("types after union and outline = %v", types)
	}
	f.rejects(`doc.boolean("union", ["nothing", "nowhere"])`, "no node")
	f.rejects(`doc.boolean("blend", ["`+ids[0]+`"])`, "unknown boolean operation")
}

func TestAgentSubtractRendersAHoleInTheScreenshot(t *testing.T) {
	f := newInspectFixture(t)
	f.editsOne(`const page = doc.create("frame", {x: 0, y: 0, width: 200, height: 200, layout: "none", fill: "#FFFFFF"});
	  const disc = doc.create("ellipse", {x: 20, y: 20, width: 160, height: 160, fill: "#FF0000"}, page);
	  const hole = doc.create("ellipse", {x: 60, y: 60, width: 80, height: 80, fill: "#0000FF"}, page);
	  doc.boolean("subtract", [disc, hole])`)
	_, _, px := decodePNG(t, f.screenshot(map[string]any{}))
	if got := px(100, 40); got != [3]uint8{255, 0, 0} {
		t.Errorf("ring pixel = %v, want red", got)
	}
	if got := px(100, 100); got != [3]uint8{255, 255, 255} {
		t.Errorf("hole pixel = %v, want the page", got)
	}
}

func TestInspectorOffersTheOperationsForShapesOnly(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	a.sess = pagedSession(t, squares+`,{"id":"t","type":"text","content":"Hi","x":0,"y":0}`)
	a.sess.selectIDs("a", "b")
	tt.Frame()
	if err := tt.Click("Subtract"); err != nil {
		t.Fatal(err)
	}
	if page := nodeByID(t, a.sess, "page"); len(page.Children) != 2 || page.Children[0].Type != "path" {
		t.Fatalf("subtract from the inspector left %v", page.Children)
	}

	a.sess.selectIDs("path-1", "t")
	a.sess.refresh()
	tt.Frame()
	if tt.HasText("Combine shapes") {
		t.Error("the inspector offered shape operations for a selection with text")
	}
}

func TestInspectorOutlinesAShapesStroke(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	a.sess = pagedSession(t, `{"id":"box","type":"rectangle","x":0,"y":0,"width":100,"height":100,"stroke":"#FF0000","strokeWidth":4}`)
	a.sess.selectIDs("box")
	tt.Frame()
	if err := tt.Click("Outline stroke"); err != nil {
		t.Fatal(err)
	}
	if page := nodeByID(t, a.sess, "page"); len(page.Children) != 1 || page.Children[0].Type != "path" {
		t.Fatalf("outline left %v", page.Children)
	}
}
