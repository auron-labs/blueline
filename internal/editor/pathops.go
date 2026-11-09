package editor

// pathops.go: boolean operations and stroke outlining. Shapes become
// canvas.Path values in their parent's coordinate frame, the path library
// combines or strokes them, and the result is written back as one `path`
// node. The library flattens curves to a tolerance of canvas.Tolerance
// (0.01 document units), so results are polylines.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/tdewolff/canvas"

	"penpoc/internal/pen"
)

// booleanLabels names each boolean operation for the result layer and for
// the undo step.
var booleanLabels = map[string]string{
	"union": "Union", "subtract": "Subtract", "intersect": "Intersect", "exclude": "Exclude",
}

// shapeTypes are the layer types with a fillable outline.
var shapeTypes = map[string]bool{"rectangle": true, "ellipse": true, "polygon": true, "path": true}

// shapeStyleKeys are the appearance properties a combined shape takes from
// the bottom-most selected shape.
var shapeStyleKeys = []string{
	"fill", "stroke", "strokeWidth", "strokeLinecap", "strokeLinejoin", "strokeAlignment",
	"effect", "opacity", "theme",
}

// layer is a laid-out layer that a path operation reads.
type layer struct {
	e     *pen.Expanded
	chain xchain
	box   pen.Rect
}

// pathContext lays out a document once for a path operation.
type pathContext struct {
	d     *pen.Document
	boxes map[*pen.Expanded]pen.Rect
	index *layoutIndex
	order map[*pen.Expanded]int
}

func newPathContext(d *pen.Document) *pathContext {
	boxes, roots := d.Layout(pen.TextMeasure)
	c := &pathContext{d: d, boxes: boxes, index: newLayoutIndex(boxes, roots), order: map[*pen.Expanded]int{}}
	var walk func(e *pen.Expanded)
	walk = func(e *pen.Expanded) {
		c.order[e] = len(c.order)
		for _, k := range e.Children {
			walk(k)
		}
	}
	for _, r := range roots {
		walk(r)
	}
	return c
}

// shape resolves id to a layer that can be turned into a path.
func (c *pathContext) shape(id string) (layer, error) {
	e := c.index.find(c.d, id)
	if e == nil {
		return layer{}, fmt.Errorf("no node %q", id)
	}
	if e.Ref != nil {
		return layer{}, errors.New("Layers inside a component instance can't be combined or outlined. Detach the instance first.")
	}
	if !shapeTypes[e.Node.Type] {
		if e.Node.Type == "text" {
			return layer{}, errors.New("Text has no outline to combine. Use rectangles, ellipses, polygons or paths.")
		}
		return layer{}, fmt.Errorf("%s can't be combined or outlined. Use rectangles, ellipses, polygons or paths.", e.Node.Label())
	}
	return layer{e: e, chain: xchainFor(c.d, c.boxes, e), box: c.boxes[e]}, nil
}

// outline is the layer's silhouette in its own layout frame.
func (c *pathContext) outline(l layer) (*canvas.Path, error) {
	n, t, b := l.e.Node, c.d.ThemeAt(l.e), l.box
	p := &canvas.Path{}
	switch n.Type {
	case "rectangle":
		_, radii, _ := cornerRadii(c.d, n, t)
		roundedRectTo(p, b.X, b.Y, b.W, b.H, radii)
	case "ellipse":
		inner, _ := c.d.EvalNum(n, "innerRadius", t)
		start, _ := c.d.EvalNum(n, "startAngle", t)
		sweep, _ := c.d.EvalNum(n, "sweepAngle", t)
		ellipseShapeTo(p, b.X, b.Y, b.W, b.H, inner, start, sweep)
	case "polygon":
		count, _ := c.d.EvalNum(n, "polygonCount", t)
		polygonTo(p, b.X, b.Y, b.W, b.H, int(math.Max(count, 3)+0.5))
	case "path":
		g, vb, err := nodeGeometry(c.d, n, t)
		if err != nil {
			return nil, fmt.Errorf("%s has no usable geometry: %w", n.Label(), err)
		}
		sx, sy := scaleOf(vb.w, vb.h, float32(b.W), float32(b.H))
		g.emit(p, b.X-float64(vb.x*sx), b.Y-float64(vb.y*sy), float64(sx), float64(sy))
		if rule, _ := c.d.EvalStr(n, "fillRule", t); rule == "evenodd" {
			p = p.Settle(canvas.EvenOdd)
		}
	}
	return p, nil
}

// toParent maps points of l's layout frame into the frame that parent's
// children are laid out in, relative to the parent's origin.
func (c *pathContext) toParent(l layer, parent *pen.Expanded) func(x, y float64) (float64, float64) {
	var target xchain
	var origin pen.Rect
	if parent != nil {
		target = xchainFor(c.d, c.boxes, parent)
		origin = c.boxes[parent]
	}
	return func(x, y float64) (float64, float64) {
		p := target.toLayout(l.chain.toDoc(P{x, y}))
		return p.X - origin.X, p.Y - origin.Y
	}
}

// closed returns p with every subpath closed and overlaps resolved, which is
// how a boolean operation reads a shape.
func closed(p *canvas.Path) *canvas.Path {
	out := &canvas.Path{}
	for _, sub := range p.Split() {
		if !sub.Closed() {
			sub.Close()
		}
		out = out.Append(sub)
	}
	return out.Settle(canvas.NonZero)
}

// booleanShapes combines the shapes named by ids into one path layer that
// replaces them at the bottom-most shape's place, keeping its appearance.
// Subtract removes every other shape from the bottom-most one.
func booleanShapes(d *pen.Document, op string, ids []string) (*pen.Node, error) {
	label, ok := booleanLabels[op]
	if !ok {
		return nil, fmt.Errorf("unknown boolean operation %q: use union, subtract, intersect or exclude", op)
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) < 2 {
		return nil, errors.New("Select two or more shapes to combine.")
	}
	c := newPathContext(d)
	layers := make([]layer, len(ids))
	for i, id := range ids {
		l, err := c.shape(id)
		if err != nil {
			return nil, err
		}
		layers[i] = l
	}
	slices.SortFunc(layers, func(a, b layer) int { return c.order[a.e] - c.order[b.e] })
	bottom := layers[0]
	parent := bottom.e.Parent
	if parent != nil && parent.Ref != nil {
		return nil, errors.New("Layers inside a component instance can't be combined. Detach the instance first.")
	}

	var acc *canvas.Path
	for _, l := range layers {
		p, err := c.outline(l)
		if err != nil {
			return nil, err
		}
		mapPoint := c.toParent(l, parent)
		p = closed(p.TransformFunc(mapPoint))
		switch {
		case acc == nil:
			acc = p
		case op == "union":
			acc = acc.Or(p)
		case op == "subtract":
			acc = acc.Not(p)
		case op == "intersect":
			acc = acc.And(p)
		case op == "exclude":
			acc = acc.Xor(p)
		}
	}
	if acc.Empty() {
		if op == "intersect" {
			return nil, errors.New("The selected shapes don't overlap, so there is nothing to intersect.")
		}
		return nil, errors.New("Nothing is left after combining these shapes.")
	}

	style := bottom.e.Node
	result, err := c.pathLayer(label, acc, parent)
	if err != nil {
		return nil, err
	}
	for _, key := range shapeStyleKeys {
		if v, ok := style.Props[key]; ok {
			result.Set(key, pen.CloneValue(v))
		}
	}
	container, index := style.Parent(), style.Index()
	for _, l := range layers {
		l.e.Node.Remove()
	}
	d.Insert(container, index, result)
	return result, nil
}

// outlineStroke replaces the stroke of the shape id with a filled path layer
// above it. The shape keeps its fill; a shape with no fill is replaced.
func outlineStroke(d *pen.Document, id string) (*pen.Node, error) {
	c := newPathContext(d)
	l, err := c.shape(id)
	if err != nil {
		return nil, err
	}
	n, t := l.e.Node, c.d.ThemeAt(l.e)
	if !hasPaint(n.Props["stroke"]) {
		return nil, fmt.Errorf("%s has no stroke to outline.", n.Label())
	}
	width := strokeWidth(c.d, n, t)
	cap, join := strokeEnds(c.d, n, t)
	base, err := c.outline(l)
	if err != nil {
		return nil, err
	}

	// Only rectangles are drawn with an inside or outside stroke; the other
	// shapes always stroke on their edge, and so does their outline.
	align, _ := c.d.EvalStr(n, "strokeAlignment", t)
	var ring *canvas.Path
	switch {
	case n.Type != "rectangle" || align == "" || align == "center":
		ring = base.Stroke(width, cap, join, canvas.Tolerance)
	case align == "inner":
		ring = base.Stroke(2*width, cap, join, canvas.Tolerance).And(closed(base))
	default:
		ring = base.Stroke(2*width, cap, join, canvas.Tolerance).Not(closed(base))
	}
	if ring.Empty() {
		return nil, fmt.Errorf("%s has no visible stroke to outline.", n.Label())
	}
	mapPoint := c.toParent(l, l.e.Parent)
	ring = ring.TransformFunc(mapPoint)

	result, err := c.pathLayer(n.Label()+" outline", ring, l.e.Parent)
	if err != nil {
		return nil, err
	}
	result.Set("fill", pen.CloneValue(n.Props["stroke"]))
	for _, key := range []string{"opacity", "theme"} {
		if v, ok := n.Props[key]; ok {
			result.Set(key, pen.CloneValue(v))
		}
	}
	if hasPaint(n.Props["fill"]) {
		for _, key := range []string{"stroke", "strokeWidth", "strokeLinecap", "strokeLinejoin", "strokeAlignment"} {
			n.Set(key, nil)
		}
		d.Insert(n.Parent(), n.Index()+1, result)
	} else {
		container, index := n.Parent(), n.Index()
		n.Remove()
		d.Insert(container, index, result)
	}
	return result, nil
}

// hasPaint reports whether a fill or stroke value has an enabled paint.
func hasPaint(v any) bool {
	return slices.ContainsFunc(fillList(v), pen.PaintEnabled)
}

// strokeWidth is the thickness the canvas draws a shape's stroke with: the
// widest side when sides differ, and 1 when unset.
func strokeWidth(d *pen.Document, n *pen.Node, t pen.Theme) float64 {
	if m, ok := n.Props["strokeWidth"].(map[string]any); ok {
		w := 0.0
		for _, side := range []string{"top", "right", "bottom", "left"} {
			if f, ok := pen.Number(m[side]); ok {
				w = math.Max(w, f)
			}
		}
		return w
	}
	if w, ok := d.EvalNum(n, "strokeWidth", t); ok && w > 0 {
		return w
	}
	return 1
}

// strokeEnds resolves the stroke's line cap and join.
func strokeEnds(d *pen.Document, n *pen.Node, t pen.Theme) (canvas.Capper, canvas.Joiner) {
	cap := canvas.ButtCap
	switch s, _ := d.StrokeLinecap(n, t); s {
	case "round":
		cap = canvas.RoundCap
	case "square":
		cap = canvas.SquareCap
	}
	join := canvas.MiterJoin
	switch s, _ := d.StrokeLinejoin(n, t); s {
	case "round":
		join = canvas.RoundJoin
	case "bevel":
		join = canvas.BevelJoin
	}
	return cap, join
}

// pathLayer builds the path node for p, whose points are in the frame that
// parent's children are laid out in. A parent that arranges its children
// would move the node, so the node is positioned absolutely there.
func (c *pathContext) pathLayer(name string, p *canvas.Path, parent *pen.Expanded) (*pen.Node, error) {
	b := p.Bounds()
	if b.W() <= 0 || b.H() <= 0 {
		return nil, errors.New("The result has no area.")
	}
	props := map[string]any{
		"name": name, "x": round3(b.X0), "y": round3(b.Y0),
		"width": round3(b.W()), "height": round3(b.H()),
		"geometry": pathData(p.Translate(-b.X0, -b.Y0)),
	}
	if parent != nil && parent.Node.Type == "frame" {
		if layout, _ := c.d.EvalStr(parent.Node, "layout", c.d.ThemeAt(parent)); layout != "none" {
			props["layoutPosition"] = "absolute"
		}
	}
	return &pen.Node{Type: "path", ID: c.d.NewID("path"), Props: props}, nil
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// pathData writes p as SVG path data with millesimal precision.
func pathData(p *canvas.Path) string {
	var sb strings.Builder
	num := func(v float64) string { return strconv.FormatFloat(round3(v), 'f', -1, 64) }
	pt := func(q canvas.Point) string { return num(q.X) + " " + num(q.Y) }
	for s := p.ReplaceArcs().Scanner(); s.Scan(); {
		switch s.Cmd() {
		case canvas.MoveToCmd:
			sb.WriteString("M" + pt(s.End()))
		case canvas.LineToCmd:
			sb.WriteString("L" + pt(s.End()))
		case canvas.QuadToCmd:
			sb.WriteString("Q" + pt(s.CP1()) + " " + pt(s.End()))
		case canvas.CubeToCmd:
			sb.WriteString("C" + pt(s.CP1()) + " " + pt(s.CP2()) + " " + pt(s.End()))
		case canvas.CloseCmd:
			sb.WriteString("Z")
		}
	}
	return sb.String()
}

// ---------- editor commands ----------

// pathEditable reports whether e is a shape the path operations accept.
func pathEditable(e *pen.Expanded) bool {
	return e.Ref == nil && shapeTypes[e.Node.Type]
}

// combineSelection merges the selected shapes with a boolean operation as one
// undo step and selects the result.
func (s *session) combineSelection(op string) {
	sel := s.selectionNodes()
	ids := make([]string, len(sel))
	for i, e := range sel {
		ids[i] = e.Node.ID
	}
	s.runPathEdit(booleanLabels[op], func(d *pen.Document) (*pen.Node, error) { return booleanShapes(d, op, ids) })
}

// outlineSelection turns the selected shape's stroke into a filled path.
func (s *session) outlineSelection() {
	sel := s.selectionNodes()
	if len(sel) != 1 {
		s.status = "Select one shape to outline its stroke."
		return
	}
	id := sel[0].Node.ID
	s.runPathEdit("Outline stroke", func(d *pen.Document) (*pen.Node, error) { return outlineStroke(d, id) })
}

func (s *session) runPathEdit(label string, edit func(d *pen.Document) (*pen.Node, error)) {
	var created *pen.Node
	err := s.ws.Edit(label, func(d *pen.Document) (err error) {
		created, err = edit(d)
		return err
	})
	s.refresh()
	if err != nil {
		s.status = err.Error()
		return
	}
	_ = s.selectByID([]string{created.ID})
}
