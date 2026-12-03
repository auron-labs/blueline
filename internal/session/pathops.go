package session

// pathops.go: boolean operations and stroke outlining. Shapes become
// vec.Path values in their parent's coordinate frame, the path library
// combines or strokes them, and the result is written back as one `path`
// node. The library flattens curves to a tolerance of vec.Tolerance
// (0.01 document units), so results are polylines.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	vec "github.com/tdewolff/canvas"
)

// BooleanLabels names each boolean operation for the result layer and for
// the undo step.
var BooleanLabels = map[string]string{
	"union": "Union", "subtract": "Subtract", "intersect": "Intersect", "exclude": "Exclude",
}

var shapeTypes = map[string]bool{"rectangle": true, "ellipse": true, "polygon": true, "path": true}

// shapeStyleKeys are the appearance properties a combined shape takes from
// the bottom-most selected shape.
var shapeStyleKeys = []string{
	"fill", "stroke", "strokeWidth", "strokeLinecap", "strokeLinejoin", "strokeAlignment",
	"effect", "opacity", "theme",
}

type layer struct {
	e     *ble.Expanded
	chain ble.Chain
	box   ble.Rect
}

type pathContext struct {
	d     *ble.Document
	laid  *ble.LaidOut
	order map[*ble.Expanded]int
}

func newPathContext(d *ble.Document, meas ble.Measurer) *pathContext {
	laid := d.Layout(meas)
	c := &pathContext{d: d, laid: laid, order: map[*ble.Expanded]int{}}
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		c.order[e] = len(c.order)
		for _, k := range e.Children {
			walk(k)
		}
	}
	for _, r := range laid.Roots {
		walk(r)
	}
	return c
}

func (c *pathContext) shape(id string) (layer, error) {
	e := c.laid.Find(id)
	if e == nil {
		return layer{}, fmt.Errorf("no node %q", id)
	}
	if e.Ref != nil {
		return layer{}, errors.New("layers inside a component instance can't be combined or outlined. Detach the instance first")
	}
	if !shapeTypes[e.Node.Type] {
		if e.Node.Type == "text" {
			return layer{}, errors.New("text has no outline to combine. Use rectangles, ellipses, polygons or paths")
		}
		return layer{}, fmt.Errorf("%s can't be combined or outlined. Use rectangles, ellipses, polygons or paths", e.Node.Label())
	}
	return layer{e: e, chain: c.d.ChainOf(c.laid, e), box: c.laid.Boxes[e]}, nil
}

func (c *pathContext) outline(l layer) (*vec.Path, error) {
	n, t, b := l.e.Node, c.d.ThemeAt(l.e), l.box
	p := &vec.Path{}
	if err := render.Outline(p, c.d, n, t, b); err != nil {
		return nil, err
	}
	if rule, _ := c.d.EvalStr(n, "fillRule", t); n.Type == "path" && rule == "evenodd" {
		p = p.Settle(vec.EvenOdd)
	}
	return p, nil
}

// toParent maps points of l's layout frame into the frame that parent's
// children are laid out in, relative to the parent's origin.
func (c *pathContext) toParent(l layer, parent *ble.Expanded) func(x, y float64) (float64, float64) {
	var target ble.Chain
	var origin ble.Rect
	if parent != nil {
		target = c.d.ChainOf(c.laid, parent)
		origin = c.laid.Boxes[parent]
	}
	return func(x, y float64) (float64, float64) {
		p := target.ToLayout(l.chain.ToDoc(ble.Point{X: x, Y: y}))
		return p.X - origin.X, p.Y - origin.Y
	}
}

// closed returns p with every subpath closed and overlaps resolved, which is
// how a boolean operation reads a shape.
func closed(p *vec.Path) *vec.Path {
	out := &vec.Path{}
	for _, sub := range p.Split() {
		if !sub.Closed() {
			sub.Close()
		}
		out = out.Append(sub)
	}
	return out.Settle(vec.NonZero)
}

// BooleanShapes combines the shapes named by ids into one path layer that
// replaces them at the bottom-most shape's place, keeping its appearance.
// Subtract removes every other shape from the bottom-most one.
func BooleanShapes(d *ble.Document, meas ble.Measurer, op string, ids []string) (*ble.Node, error) {
	label, ok := BooleanLabels[op]
	if !ok {
		return nil, fmt.Errorf("unknown boolean operation %q: use union, subtract, intersect or exclude", op)
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) < 2 {
		return nil, errors.New("select two or more shapes to combine")
	}
	c := newPathContext(d, meas)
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
		return nil, errors.New("layers inside a component instance can't be combined. Detach the instance first")
	}

	var acc *vec.Path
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
			return nil, errors.New("the selected shapes don't overlap, so there is nothing to intersect")
		}
		return nil, errors.New("nothing is left after combining these shapes")
	}

	style := bottom.e.Node
	result, err := c.pathLayer(label, acc, parent)
	if err != nil {
		return nil, err
	}
	for _, key := range shapeStyleKeys {
		if v, ok := style.Get(key); ok {
			result.Set(key, ble.CloneValue(v))
		}
	}
	container, index := style.Parent(), style.Index()
	for _, l := range layers {
		l.e.Node.Remove()
	}
	d.Insert(container, index, result)
	return result, nil
}

// OutlineStroke replaces the stroke of the shape id with a filled path layer
// above it. The shape keeps its fill; a shape with no fill is replaced.
func OutlineStroke(d *ble.Document, meas ble.Measurer, id string) (*ble.Node, error) {
	c := newPathContext(d, meas)
	l, err := c.shape(id)
	if err != nil {
		return nil, err
	}
	n, t := l.e.Node, c.d.ThemeAt(l.e)
	if !hasPaint(n.Value("stroke")) {
		return nil, fmt.Errorf("%s has no stroke to outline", n.Label())
	}
	width := c.d.StrokeWidth(n, t)
	lineCap, join := strokeEnds(c.d, n, t)
	base, err := c.outline(l)
	if err != nil {
		return nil, err
	}

	// Only rectangles are drawn with an inside or outside stroke; the other
	// shapes always stroke on their edge, and so does their outline.
	align, _ := c.d.EvalStr(n, "strokeAlignment", t)
	var ring *vec.Path
	switch {
	case n.Type != "rectangle" || align == "" || align == "center":
		ring = base.Stroke(width, lineCap, join, vec.Tolerance)
	case align == "inner":
		ring = base.Stroke(2*width, lineCap, join, vec.Tolerance).And(closed(base))
	default:
		ring = base.Stroke(2*width, lineCap, join, vec.Tolerance).Not(closed(base))
	}
	if ring.Empty() {
		return nil, fmt.Errorf("%s has no visible stroke to outline", n.Label())
	}
	mapPoint := c.toParent(l, l.e.Parent)
	ring = ring.TransformFunc(mapPoint)

	result, err := c.pathLayer(n.Label()+" outline", ring, l.e.Parent)
	if err != nil {
		return nil, err
	}
	result.Set("fill", ble.CloneValue(n.Value("stroke")))
	for _, key := range []string{"opacity", "theme"} {
		if v, ok := n.Get(key); ok {
			result.Set(key, ble.CloneValue(v))
		}
	}
	if hasPaint(n.Value("fill")) {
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

func hasPaint(v any) bool {
	return slices.ContainsFunc(ble.FillList(v), ble.PaintEnabled)
}

func strokeEnds(d *ble.Document, n *ble.Node, t ble.Theme) (vec.Capper, vec.Joiner) {
	lineCap := vec.ButtCap
	switch s, _ := d.StrokeLinecap(n, t); s {
	case "round":
		lineCap = vec.RoundCap
	case "square":
		lineCap = vec.SquareCap
	}
	join := vec.MiterJoin
	switch s, _ := d.StrokeLinejoin(n, t); s {
	case "round":
		join = vec.RoundJoin
	case "bevel":
		join = vec.BevelJoin
	}
	return lineCap, join
}

// pathLayer builds the path node for p, whose points are in the frame that
// parent's children are laid out in. A parent that arranges its children
// would move the node, so the node is positioned absolutely there.
func (c *pathContext) pathLayer(name string, p *vec.Path, parent *ble.Expanded) (*ble.Node, error) {
	b := p.Bounds()
	if b.W() <= 0 || b.H() <= 0 {
		return nil, errors.New("the result has no area")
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
	return ble.NewNode(c.d.NewID("path"), "path", props), nil
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// pathData writes p as SVG path data with millesimal precision.
func pathData(p *vec.Path) string {
	var sb strings.Builder
	num := func(v float64) string { return strconv.FormatFloat(round3(v), 'f', -1, 64) }
	pt := func(q vec.Point) string { return num(q.X) + " " + num(q.Y) }
	for s := p.ReplaceArcs().Scanner(); s.Scan(); {
		switch s.Cmd() {
		case vec.MoveToCmd:
			sb.WriteString("M" + pt(s.End()))
		case vec.LineToCmd:
			sb.WriteString("L" + pt(s.End()))
		case vec.QuadToCmd:
			sb.WriteString("Q" + pt(s.CP1()) + " " + pt(s.End()))
		case vec.CubeToCmd:
			sb.WriteString("C" + pt(s.CP1()) + " " + pt(s.CP2()) + " " + pt(s.End()))
		case vec.CloseCmd:
			sb.WriteString("Z")
		}
	}
	return sb.String()
}

// PathEditable reports whether the expanded node e is a shape that the path
// operations (boolean combine, stroke outline) can work on.
func PathEditable(e *ble.Expanded) bool {
	return e.Ref == nil && shapeTypes[e.Node.Type]
}
