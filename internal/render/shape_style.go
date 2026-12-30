package render

// shape_style.go: the outlines of ellipses, polygons and paths, kept between
// paints. Artwork is mostly paths, and reading their SVG data anew for every
// paint costs more than drawing them.

import (
	"blueline/internal/ble"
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
}

// drawnPath is an outline as it was drawn over at, nil before that.
type drawnPath struct {
	path *ui.Path
	at   ui.Rect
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
	o.addTo(path, r)
	return path
}

// addTo adds the outline over r to path, which is empty.
func (o *shapeStyle) addTo(path *ui.Path, r ui.Rect) {
	b := uiBuilder{path}
	x, y, w, h := float64(r.X), float64(r.Y), float64(r.W), float64(r.H)
	switch o.nodeType {
	case "ellipse":
		ellipseShapeTo(b, x, y, w, h, o.inner, o.start, o.sweep)
	case "polygon":
		polygonTo(b, o.sides, ble.Rect{X: x, Y: y, W: w, H: h})
	case "path":
		dx, dy, sx, sy := FitViewBox(o.viewBox, ble.Rect{X: x, Y: y, W: w, H: h})
		o.geometry.emit(b, float64(float32(dx)), float64(float32(dy)), float64(float32(sx)), float64(float32(sy)))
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

// shapePath is the outline of e, whose style is s, over r, nil for a layer
// that has none. The path is kept and drawn into again: a caller may set how
// it is stroked, which every stroke sets, but not add to it, and has it only
// until the layer's outline is next asked for at the same depth. Painting the
// layer offscreen, as a shadow does while it holds the outline, is deeper.
func (st *drawState) shapePath(e *ble.Expanded, r ui.Rect, s *nodeStyle) *ui.Path {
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
	last := &o.drawn[st.depth]
	if last.path == nil {
		last.path = &ui.Path{}
	} else if last.at == r {
		return last.path
	}
	last.at = r
	o.addTo(last.path.Reset(), r)
	return last.path
}
