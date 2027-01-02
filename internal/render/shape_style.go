package render

// shape_style.go: the outlines of ellipses, polygons and paths, kept between
// paints. Artwork is mostly paths, and reading their SVG data anew for every
// paint costs more than drawing them.

import (
	"blueline/internal/ble"
	"math"
	"unsafe"

	"github.com/auron-labs/mygo/ui"
	"github.com/jellydator/ttlcache/v3"
)

// maxGeometryBytes bounds the parsed paths kept, by what they hold; past it
// the least recently used are parsed again when next shown.
const maxGeometryBytes = 32 << 20

// geometries are parsed paths by their data. An edit lays the whole of its
// screen or artboard out anew and drops what was kept of every layer in it,
// though it changes few paths, and instances of one drawing share theirs.
var geometries = ttlcache.New(ttlcache.WithMaxCost(maxGeometryBytes, func(item ttlcache.CostItem[string, *Geometry]) uint64 {
	return uint64(len(item.Key)) + uint64(len(item.Value.Cmds))*uint64(unsafe.Sizeof(Cmd{}))
}))

// cachedGeometry is ParseSVGPath, kept for the next paint. The result is
// shared and must not be modified.
func cachedGeometry(data string) (*Geometry, error) {
	if it := geometries.Get(data); it != nil {
		return it.Value(), nil
	}
	g, err := ParseSVGPath(data)
	if err != nil {
		return nil, err
	}
	geometries.Set(data, g, ttlcache.NoTTL)
	return g, nil
}

// shapeStyle is the outline of an ellipse, polygon or path as its properties
// give it. It is part of the layer's nodeStyle, and kept as long.
type shapeStyle struct {
	nodeType string
	// inner, start and sweep are an ellipse's, sides a polygon's count.
	inner, start, sweep, sides float64
	// geometry is a path's, nil when it has none that can be read, viewBox
	// the part of it that fills the layer's box, and evenOdd its fill rule.
	geometry *Geometry
	viewBox  ui.Rect
	evenOdd  bool

	// drawn are the outlines last drawn, by how deep in offscreen paints
	// (drawState.depth), and size the bounds over sizeAt. A pan, and a frame
	// that fills, strokes and shades a layer, ask for one place again and
	// again.
	drawn        []drawnPath
	sized        bool
	size, sizeAt ui.Rect
	// points is about how many points the outline last drawn has.
	points int
	// parts is the outline last filled a part at a time (partPaths).
	parts *outlineParts
}

// outlineParts is a large outline over at, flattened for pixels of fine, as
// the parts of it that can be filled one at a time (flatOutline.parts).
type outlineParts struct {
	at   ui.Rect
	fine float64
	flat *flatOutline
	// How the geometry is laid over at.
	dx, dy, sx, sy float64
	evenOdd        bool
	// paths are the parts drawn so far, nil for the others, points how many
	// points each has, and boxes the boxes of them all.
	paths  []*ui.Path
	points []int
	boxes  []ui.Rect
}

// path is part i as a path.
func (pp *outlineParts) path(i int) *ui.Path {
	if pp.paths[i] == nil {
		path := &ui.Path{}
		pp.points[i] = pp.flat.addPart(path, i, pp.dx, pp.dy, pp.sx, pp.sy)
		if pp.evenOdd {
			path.FillRule(ui.EvenOdd)
		}
		pp.paths[i] = path
	}
	return pp.paths[i]
}

// partPaths is the outline over r as parts for p to fill one at a time, nil
// for an outline that is not flattened here.
func (o *shapeStyle) partPaths(p *ui.Painter, r ui.Rect) *outlineParts {
	fine := o.fineness(p)
	if fine == 0 {
		return nil
	}
	if pp := o.parts; pp != nil && pp.at == r && pp.fine == fine {
		return pp
	}
	dx, dy, sx, sy := FitViewBox(o.viewBox, ble.Rect{X: float64(r.X), Y: float64(r.Y), W: float64(r.W), H: float64(r.H)})
	dx, dy, sx, sy = float64(float32(dx)), float64(float32(dy)), float64(float32(sx)), float64(float32(sy))
	stretch := max(math.Abs(sx), math.Abs(sy))
	if !(stretch > 0) {
		return nil
	}
	flat := o.geometry.flattened(fine / stretch)
	n := len(flat.parts)
	pp := &outlineParts{
		at: r, fine: fine, flat: flat, dx: dx, dy: dy, sx: sx, sy: sy, evenOdd: o.evenOdd,
		paths: make([]*ui.Path, n), points: make([]int, n), boxes: make([]ui.Rect, n),
	}
	for i, b := range flat.boxes {
		x0, x1 := dx+float64(b[0])*sx, dx+float64(b[2])*sx
		y0, y1 := dy+float64(b[1])*sy, dy+float64(b[3])*sy
		pp.boxes[i] = ui.Rect{X: float32(min(x0, x1)), Y: float32(min(y0, y1)), W: float32(math.Abs(x1 - x0)), H: float32(math.Abs(y1 - y0))}
	}
	o.parts = pp
	return pp
}

// drawnPath is an outline as it was drawn over at, nil before that. fine is
// the size of the pixels it was flattened for, 0 for an outline left as curves.
type drawnPath struct {
	path *ui.Path
	at   ui.Rect
	fine float64
}

// shape is e's outline, read once for its style s; it draws nothing for a
// layer of another type.
func (st *drawState) shape(e *ble.Expanded, s *nodeStyle) *shapeStyle {
	if s.outline != nil {
		return s.outline
	}
	n, t := e.Node, s.theme
	o := &shapeStyle{nodeType: n.Type}
	switch n.Type {
	case "ellipse":
		o.inner, _ = st.d.EvalNum(n, "innerRadius", t)
		o.start, _ = st.d.EvalNum(n, "startAngle", t)
		o.sweep, _ = st.d.EvalNum(n, "sweepAngle", t)
	case "polygon":
		o.sides, _ = st.d.EvalNum(n, "polygonCount", t)
	case "path":
		if g, vb, err := nodeGeometry(st.d, n, t); err == nil {
			o.geometry, o.viewBox = g, vb
		}
		o.evenOdd = EvenOdd(st.d, n, t)
	}
	s.outline = o
	return o
}

// exists reports whether there is anything to draw.
func (o *shapeStyle) exists() bool {
	switch o.nodeType {
	case "ellipse", "polygon":
		return true
	case "path":
		return o.geometry != nil
	}
	return false
}

// path is a new path of the outline over r, nil when there is none.
func (o *shapeStyle) path(r ui.Rect) *ui.Path {
	if !o.exists() {
		return nil
	}
	path := &ui.Path{}
	o.addTo(path, r, 0)
	return path
}

// fineness is the size of p's pixels in its units, for flattening a large
// path's outline to, and 0 for an outline the painter flattens.
func (o *shapeStyle) fineness(p *ui.Painter) float64 {
	if o.geometry == nil || len(o.geometry.Cmds) < flattenFrom {
		return 0
	}
	return 1 / float64(p.Scale())
}

// addTo adds the outline over r to path, which is empty: as its curves, or
// flattened for pixels of fine when that is set (fineness).
func (o *shapeStyle) addTo(path *ui.Path, r ui.Rect, fine float64) {
	b := uiBuilder{path}
	x, y, w, h := float64(r.X), float64(r.Y), float64(r.W), float64(r.H)
	switch o.nodeType {
	case "ellipse":
		ellipseShapeTo(b, x, y, w, h, o.inner, o.start, o.sweep)
	case "polygon":
		polygonTo(b, o.sides, ble.Rect{X: x, Y: y, W: w, H: h})
	case "path":
		dx, dy, sx, sy := FitViewBox(o.viewBox, ble.Rect{X: x, Y: y, W: w, H: h})
		dx, dy, sx, sy = float64(float32(dx)), float64(float32(dy)), float64(float32(sx)), float64(float32(sy))
		// The coarser way of the two is the one the tolerance is kept in.
		if stretch := max(math.Abs(sx), math.Abs(sy)); fine > 0 && stretch > 0 {
			flat := o.geometry.flattened(fine / stretch)
			flat.addTo(path, dx, dy, sx, sy)
			o.points = len(flat.pts)
		} else {
			o.geometry.emit(b, dx, dy, sx, sy)
			o.points = len(o.geometry.Cmds)
		}
		if o.evenOdd {
			path.FillRule(ui.EvenOdd)
		}
	}
}

// bounds is the box of the points of the outline over r, false when there is
// none.
func (o *shapeStyle) bounds(r ui.Rect) (ui.Rect, bool) {
	if !o.sized || o.sizeAt != r {
		path := o.path(r)
		if path == nil {
			return ui.Rect{}, false
		}
		o.sized, o.sizeAt, o.size = true, r, path.Bounds()
	}
	return o.size, true
}

// shapePath is the outline of e, whose style is s, over r for p to draw, nil
// for a layer that has none. The path is kept and drawn into again: a caller may set how
// it is stroked, which every stroke sets, but not add to it, and has it only
// until the layer's outline is next asked for at the same depth. Painting the
// layer offscreen, as a shadow does while it holds the outline, is deeper.
func (st *drawState) shapePath(p *ui.Painter, e *ble.Expanded, r ui.Rect, s *nodeStyle) *ui.Path {
	switch e.Node.Type {
	case "ellipse", "polygon", "path":
	default:
		return nil
	}
	o := st.shape(e, s)
	if !o.exists() {
		return nil
	}
	for len(o.drawn) <= st.depth {
		o.drawn = append(o.drawn, drawnPath{})
	}
	fine := o.fineness(p)
	last := &o.drawn[st.depth]
	if last.path == nil {
		last.path = &ui.Path{}
	} else if last.at == r && last.fine == fine {
		return last.path
	}
	last.at, last.fine = r, fine
	o.addTo(last.path.Reset(), r, fine)
	return last.path
}
