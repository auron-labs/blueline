// Package render paints an expanded, laid-out document onto a mygo painter.
package render

// render.go paints an expanded, laid-out document tree. It interprets
// every appearance property of the schema that the mygo painter can
// express: solid/gradient fills, images, strokes (alignment/cap/join),
// corner radii, shadows, opacity, rotation, flips, clipping, blend modes,
// text and notes.

import (
	"blueline/internal/ble"
	"math"

	"github.com/egoist/mygo/ui"
)

// ParseColor converts a hex colour to ui.Color. Every colour of every node
// passes through it on each paint.
func ParseColor(s string) (ui.Color, bool) {
	r, g, b, a, ok := ble.ParseHexColor(s)
	if !ok {
		return ui.Color{}, false
	}
	return ui.RGBA(r, g, b, float32(a)/255), true
}

func UIColor(c ble.Color) ui.Color {
	return ui.RGBA(c.R, c.G, c.B, float32(c.A)/255)
}

// EvalColor resolves a fill-ish value to a color when it is a plain
// color string or a {type:"color"} fill.
func EvalColor(d *ble.Document, v any, t ble.Theme) (ui.Color, bool) {
	c, ok := ble.EvalColor(d, v, t)
	if !ok {
		return ui.Color{}, false
	}
	return UIColor(c), true
}

type drawState struct {
	d      *ble.Document
	boxes  map[*ble.Expanded]ble.Rect
	meas   ble.Measurer
	images *ImageCache
	// zoom is how many of the painter's units one document unit spans.
	zoom float64
	// baked says the painter has no scale: every length and position is
	// multiplied by zoom as it is drawn. A scaling transform would turn each
	// clip into a mask the GPU must rasterise on the CPU.
	baked  bool
	themes *ble.ThemeCache
	// visible, when set, is the document-space region being painted; nodes
	// whose visual bounds miss it are skipped. extents memoises those bounds.
	visible *ble.Rect
	extents map[*ble.Expanded]extent
	// transformed counts the rotated or flipped ancestors being painted
	// inside; their local frame is no longer the document's, so no culling.
	transformed int
}

// themeAt is the theme at e, memoised for this paint. The result is shared and
// must not be modified.
func (st *drawState) themeAt(e *ble.Expanded) ble.Theme {
	if st.themes == nil {
		st.themes = st.d.NewThemeCache()
	}
	return st.themes.At(e)
}

// Draw paints the whole document into p at origin (canvas transform
// is applied by the caller, which passes its scale as zoom).
func Draw(d *ble.Document, p *ui.Painter, boxes map[*ble.Expanded]ble.Rect, roots []*ble.Expanded, meas ble.Measurer, images *ImageCache, zoom float64) {
	DrawVisible(d, p, boxes, roots, meas, images, zoom, nil)
}

// DrawVisible is Draw for a painter that shows only the visible
// document region (nil paints everything); elements outside it are skipped.
func DrawVisible(d *ble.Document, p *ui.Painter, boxes map[*ble.Expanded]ble.Rect, roots []*ble.Expanded, meas ble.Measurer, images *ImageCache, zoom float64, visible *ble.Rect) {
	DrawScaled(d, p, boxes, roots, meas, images, zoom, visible, false)
}

// DrawScaled is DrawVisible for a painter whose only transform is a
// translation: the zoom is baked into the geometry instead of the painter.
func DrawScaled(d *ble.Document, p *ui.Painter, boxes map[*ble.Expanded]ble.Rect, roots []*ble.Expanded, meas ble.Measurer, images *ImageCache, zoom float64, visible *ble.Rect, baked bool) {
	DrawCached(d, p, boxes, roots, meas, images, zoom, visible, baked, nil)
}

// DrawCached is DrawScaled that measures where layers paint through
// extents, which keeps what it measured for later paints; nil measures
// afresh.
func DrawCached(d *ble.Document, p *ui.Painter, boxes map[*ble.Expanded]ble.Rect, roots []*ble.Expanded, meas ble.Measurer, images *ImageCache, zoom float64, visible *ble.Rect, baked bool, extents *Extents) {
	st := &drawState{d: d, boxes: boxes, meas: meas, images: images, zoom: zoom, visible: visible, baked: baked}
	extents.keep(roots)
	for _, e := range roots {
		if extents != nil {
			st.extents = extents.of(e)
		}
		st.node(p, e, 1)
	}
}

// Extents remembers where laid-out layers paint, so that a paint showing a
// small part of a large document need not measure all of it. What it knows of
// a top-level layer holds while its Expanded does: a relayout keeps the
// Expanded of a layer only when nothing about it changed.
type Extents struct {
	roots map[*ble.Expanded]map[*ble.Expanded]extent
}

// NewExtents returns an Extents that knows nothing yet.
func NewExtents() *Extents { return &Extents{roots: map[*ble.Expanded]map[*ble.Expanded]extent{}} }

func (x *Extents) of(root *ble.Expanded) map[*ble.Expanded]extent {
	m, ok := x.roots[root]
	if !ok {
		m = map[*ble.Expanded]extent{}
		x.roots[root] = m
	}
	return m
}

// keep forgets the layers a layout no longer has.
func (x *Extents) keep(roots []*ble.Expanded) {
	if x == nil || len(x.roots) == 0 {
		return
	}
	live := make(map[*ble.Expanded]bool, len(roots))
	for _, e := range roots {
		live[e] = true
	}
	for e := range x.roots {
		if !live[e] {
			delete(x.roots, e)
		}
	}
}

// Bounds is where the top-level layer root paints, in document space, and
// false when it paints nothing.
func (x *Extents) Bounds(d *ble.Document, boxes map[*ble.Expanded]ble.Rect, root *ble.Expanded) (ble.Rect, bool) {
	st := &drawState{d: d, boxes: boxes, extents: x.of(root)}
	return st.visualBounds(root)
}

func (st *drawState) px(v float64) float32 {
	if st.baked {
		v *= st.zoom
	}
	return float32(v)
}

// crispLine is how to draw a line w of the painter's units thick: the width
// the painter will really give it, and how much of the colour keeps the line's
// true weight. The painter draws borders in whole pixels and rounds the edges of
// rects, so that UI stays sharp. Applied after zoom that is not proportional: a
// baked line under a pixel would be drawn a full pixel in full colour, or not
// at all.
func (st *drawState) crispLine(w float32) (width, ink float32) {
	if !st.baked || w <= 0 {
		return w, 1
	}
	width = max(roundf(w), 1)
	return width, min(w/width, 1)
}

// edge is the pixel the painter will round a baked rect's edge to. Rounding
// first keeps a line's width when its two edges would round apart.
func (st *drawState) edge(v float32) float32 {
	if !st.baked {
		return v
	}
	return roundf(v)
}

func (st *drawState) scaleBox(b ble.Rect) ble.Rect {
	if !st.baked {
		return b
	}
	return ble.Rect{X: b.X * st.zoom, Y: b.Y * st.zoom, W: b.W * st.zoom, H: b.H * st.zoom}
}

func (st *drawState) culled(e *ble.Expanded) bool {
	if st.visible == nil || st.transformed > 0 {
		return false
	}
	b, ok := st.visualBounds(e)
	if !ok {
		return false
	}
	// A pixel of margin keeps anti-aliased edges of touching shapes.
	margin := 1 / st.zoom
	v := inflate(*st.visible, margin)
	return b.X > v.X+v.W || b.X+b.W < v.X || b.Y > v.Y+v.H || b.Y+b.H < v.Y
}

// tooSmall reports whether a layer covers under half a pixel both ways on a
// viewport paint. Exports paint at full detail.
func (st *drawState) tooSmall(box ble.Rect) bool {
	return st.visible != nil && box.W*st.zoom < 0.5 && box.H*st.zoom < 0.5
}

func (st *drawState) node(p *ui.Painter, e *ble.Expanded, opacity float32) {
	box, ok := st.boxes[e]
	if !ok {
		return
	}
	if st.culled(e) || st.tooSmall(box) {
		return
	}
	n := e.Node
	t := st.themeAt(e)

	if en, ok := st.d.EvalBool(n, "enabled", t); ok && !en {
		return
	}
	if op, ok := st.d.EvalNum(n, "opacity", t); ok {
		opacity *= float32(op)
	}
	if sigma := st.layerBlurSigma(e, t); sigma > 0 {
		st.blurredLayer(p, e, sigma, opacity)
		return
	}
	st.content(p, e, box, t, opacity)
}

func (st *drawState) content(p *ui.Painter, e *ble.Expanded, box ble.Rect, t ble.Theme, opacity float32) {
	xf := st.d.NodeTransform(e, box, st.themeAt(e))
	draw := func() {
		st.paint(p, e, box, t, opacity)
		if !xf.Identity() {
			st.transformed++
			defer func() { st.transformed-- }()
		}
		for _, k := range e.Children {
			st.node(p, k, opacity)
		}
	}
	if cl, ok := st.d.EvalBool(e.Node, "clip", t); ok && cl {
		radius, _, _ := st.d.CornerRadii(e.Node, t)
		p.Clip(boxRect(st.scaleBox(box)), st.px(radius), func() {
			st.withTransform(p, xf, draw)
		})
		return
	}
	st.withTransform(p, xf, draw)
}

// withTransform draws fn inside x, the transform that Transform.Invert undoes
// for hit testing: axis flips about the box centre, then clockwise rotation
// about the box's top-left corner.
func (st *drawState) withTransform(p *ui.Painter, x ble.Transform, fn func()) {
	if x.Identity() {
		fn()
		return
	}
	box := st.scaleBox(x.Box)
	p.Transform(ui.Rotation(float32(x.Rot)), float32(box.X), float32(box.Y), func() {
		if x.FlipX || x.FlipY {
			sx, sy := float32(1), float32(1)
			if x.FlipX {
				sx = -1
			}
			if x.FlipY {
				sy = -1
			}
			p.Transform(ui.Scaling(sx, sy), float32(box.X+box.W/2), float32(box.Y+box.H/2), fn)
		} else {
			fn()
		}
	})
}

func boxRect(b ble.Rect) ui.Rect {
	return ui.Rect{X: float32(b.X), Y: float32(b.Y), W: float32(b.W), H: float32(b.H)}
}

func (st *drawState) shapePath(e *ble.Expanded, r ui.Rect, t ble.Theme) *ui.Path {
	n := e.Node
	switch n.Type {
	case "ellipse":
		inner, _ := st.d.EvalNum(n, "innerRadius", t)
		start, _ := st.d.EvalNum(n, "startAngle", t)
		sweep, _ := st.d.EvalNum(n, "sweepAngle", t)
		if sweep == 0 {
			sweep = 360
		}
		if inner <= 0 && math.Abs(sweep) >= 360 {
			return ellipseFull(r)
		}
		return ellipsePath(r.X, r.Y, r.W, r.H, float32(inner), float32(start), float32(sweep))
	case "polygon":
		count, _ := st.d.EvalNum(n, "polygonCount", t)
		return polygonPath(r, count)
	case "path":
		return st.svgGeometry(n, r, t)
	}
	return nil
}

func (st *drawState) paint(p *ui.Painter, e *ble.Expanded, box ble.Rect, t ble.Theme, opacity float32) {
	n := e.Node
	world := box
	box = st.scaleBox(box)
	r := boxRect(box)
	maxR, _, _ := st.d.CornerRadii(n, t)
	maxR = float64(st.px(maxR))
	path := st.shapePath(e, r, t)

	st.effects(p, e, r, t, opacity, false)

	// Fills in order (text/icon use fill as ink, handled by their
	// type painters instead).
	switch n.Type {
	case "text", "icon":
	default:
		var buf [4]ble.Paint
		st.paintFills(p, e, r, path, float32(maxR), ble.ResolvePaints(buf[:0], st.d, n.Props["fill"], t), t, opacity)
	}

	switch n.Type {
	case "text":
		st.text(p, e, world, t, opacity)
	case "note":
		st.note(p, e, box, t, opacity)
	case "icon":
		st.icon(p, e, box, t, opacity)
	case "script":
		st.scriptPlaceholder(p, e, box, t, opacity)
	case "browser":
		st.browserNode(p, e, box, t, opacity)
	}

	st.stroke(p, e, r, path, float32(maxR), t, opacity)

	st.effects(p, e, r, t, opacity, true)
}

func (st *drawState) fill(p *ui.Painter, e *ble.Expanded, r ui.Rect, path *ui.Path, radius float32, pt *ble.Paint, t ble.Theme, opacity float32) {
	switch pt.Kind {
	case ble.SolidPaint:
		if pt.HasColor {
			st.paintFill(p, r, path, WithAlpha(UIColor(pt.Color), opacity), radius)
		}
	case ble.GradientPaint:
		st.gradientFill(p, r, path, radius, pt, opacity)
	case ble.ImagePaint:
		st.imageFill(p, e, r, radius, pt, t, opacity)
	case ble.MeshPaint:
		st.meshFill(p, r, path, radius, pt, t, opacity)
	case ble.ShaderPaint:
		// Approximation: flat tint + dashed outline so the fill's
		// presence is visible without shader support.
		st.paintFill(p, r, path, ui.RGBA(120, 90, 240, 0.1569), radius)
		p.StrokeDashed(r, ui.RGBA(120, 90, 240, 0.6275), radius, st.px(1))
	}
}

func (st *drawState) paintFill(p *ui.Painter, r ui.Rect, path *ui.Path, c ui.Color, radius float32) {
	if path != nil {
		p.FillPath(path, c)
	} else {
		p.Fill(r, c, radius)
	}
}

func (st *drawState) gradientFill(p *ui.Painter, r ui.Rect, path *ui.Path, radius float32, pt *ble.Paint, opacity float32) {
	if len(pt.Stops) == 0 {
		return
	}
	stops := make([]ui.GradientStop, len(pt.Stops))
	for i, s := range pt.Stops {
		stops[i] = ui.GradientStop{Color: WithAlpha(WithAlpha(UIColor(s.Color), opacity), float32(pt.Opacity)), At: float32(s.At)}
	}

	spec := pt.Gradient
	switch spec.Type {
	case "radial":
		if path != nil {
			p.FillPath(path, stops[0].Color)
			return
		}
		fillEllipseGradient(p, r, radius, spec, stops)
	case "angular":
		g := ui.ConicGradient{Center: ui.Point{X: float32(spec.CenterX), Y: float32(spec.CenterY)}, Angle: float32(360 - spec.Rotation), Stops: stops}
		if path != nil {
			p.FillPathConicGradient(path, g)
		} else {
			p.FillConicGradient(r, g, radius)
		}
	default:
		angle, from, to := ble.CSSLinear(spec, float64(r.W), float64(r.H))
		g := ui.LinearGradient{Angle: float32(angle), Stops: stretchStops(stops, from, to)}
		if path != nil {
			p.FillPathGradient(path, g)
		} else {
			p.FillGradient(r, g, radius)
		}
	}
}

func (st *drawState) imageFill(p *ui.Painter, e *ble.Expanded, r ui.Rect, radius float32, pt *ble.Paint, t ble.Theme, opacity float32) {
	m := pt.Object()
	if st.images == nil {
		p.Fill(r, ui.RGBA(160, 160, 170, 0.2353), radius)
		return
	}
	url, _ := st.d.ImageURI(m["url"], t)
	img := st.images.Get(st.d, url)
	if img == nil {
		p.Fill(r, ui.RGBA(160, 160, 170, 0.2353), radius)
		p.StrokeDashed(r, ui.RGBA(160, 160, 170, 0.7843), radius, st.px(1))
		return
	}
	mode, _ := m["mode"].(string)
	crop := ble.ReadCrop(m["transform"])
	alpha := opacity * float32(pt.Opacity)
	if crop != ble.IdentityCrop || alpha < 1 {
		drawCroppedImage(p, img, r, radius, mode, crop, alpha)
		return
	}
	var fit ui.Fit
	switch mode {
	case "contain":
		fit = ui.Contain
	case "stretch":
		fit = ui.FillBox
	default:
		fit = ui.Cover
	}
	p.Clip(r, radius, func() {
		p.Image(img, r, fit)
	})
}

func (st *drawState) stroke(p *ui.Painter, e *ble.Expanded, r ui.Rect, path *ui.Path, radius float32, t ble.Theme, opacity float32) {
	n := e.Node
	if !n.Has("stroke") {
		return
	}
	w, ok := st.d.EvalNum(n, "strokeWidth", t)
	if !ok || w <= 0 {
		w = 1
	}
	align, _ := st.d.EvalStr(n, "strokeAlignment", t)
	if m, isMap := n.Props["strokeWidth"].(map[string]any); isMap {
		sides := [4]float64{}
		w = 0
		for i, k := range []string{"top", "right", "bottom", "left"} {
			sides[i], _ = ble.Number(m[k])
			w = max(w, sides[i])
		}
		if path == nil && sides != [4]float64{w, w, w, w} {
			st.strokeSides(p, e, r, radius, sides, align, t, opacity)
			return
		}
	}
	if path != nil {
		st.strokeFills(p, e, r, path, radius, st.px(w), t, opacity)
		return
	}
	sw, ink := st.crispLine(st.px(w))
	opacity *= ink
	if align == "outer" {
		grown := ui.Rect{X: r.X - sw, Y: r.Y - sw, W: r.W + 2*sw, H: r.H + 2*sw}
		st.strokeFills(p, e, grown, nil, radius+sw, sw, t, opacity)
		return
	}
	st.strokeFills(p, e, r, nil, radius, sw, t, opacity)
}

// strokeSides paints only the sides of r that have a width, each at its own
// width (top, right, bottom, left), as strips along the edges. The top and
// bottom strips own the corners.
func (st *drawState) strokeSides(p *ui.Painter, e *ble.Expanded, r ui.Rect, radius float32, sides [4]float64, align string, t ble.Theme, opacity float32) {
	var w, ink, out [4]float32 // each side's width, colour share and how far it reaches outside r
	var reach float32
	for i, v := range sides {
		w[i], ink[i] = st.crispLine(st.px(max(v, 0)))
		switch align {
		case "inner":
		case "outer":
			out[i] = w[i]
		default:
			out[i] = w[i] / 2
		}
		reach = max(reach, out[i])
	}
	const top, right, bottom, left = 0, 1, 2, 3
	x0, x1 := st.edge(r.X-out[left]), st.edge(r.X+r.W+out[right])
	y0, y1 := st.edge(r.Y-out[top]), st.edge(r.Y+r.H+out[bottom])
	strips := []struct {
		rect ui.Rect
		ink  float32
	}{
		{ui.Rect{X: x0, Y: y0, W: x1 - x0, H: w[top]}, ink[top]},
		{ui.Rect{X: x0, Y: y1 - w[bottom], W: x1 - x0, H: w[bottom]}, ink[bottom]},
		{ui.Rect{X: x0, Y: y0 + w[top], W: w[left], H: y1 - w[bottom] - y0 - w[top]}, ink[left]},
		{ui.Rect{X: x1 - w[right], Y: y0 + w[top], W: w[right], H: y1 - w[bottom] - y0 - w[top]}, ink[right]},
	}
	clip, clipRadius := ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, radius+reach
	st.eachStrokeFill(p, e, inflateRect(clip, 1), t, opacity, func(cp *ui.Painter, c ui.Color) {
		paint := func() {
			for _, s := range strips {
				if s.rect.W > 0 && s.rect.H > 0 {
					cp.Fill(s.rect, WithAlpha(c, s.ink), 0)
				}
			}
		}
		if radius > 0 {
			cp.Clip(clip, clipRadius, paint)
			return
		}
		paint()
	})
}

func (st *drawState) strokeFills(p *ui.Painter, e *ble.Expanded, r ui.Rect, path *ui.Path, radius, width float32, t ble.Theme, opacity float32) {
	cap_, join := st.capJoin(e.Node, t)
	// Joins can reach past the stroke's width.
	area := inflateRect(r, 2*width+1)
	if path != nil {
		area = inflateRect(path.Bounds(), 2*width+1)
	}
	st.eachStrokeFill(p, e, area, t, opacity, func(cp *ui.Painter, c ui.Color) {
		st.paintStroke(cp, r, path, c, radius, width, cap_, join)
	})
}

// eachStrokeFill calls paint for each stroke fill entry with its colour,
// inside a blend layer over area when the fill has a blend mode. A gradient
// strokes with its first stop (the painter has no gradient stroke on rects);
// images, meshes and shaders do not stroke.
func (st *drawState) eachStrokeFill(p *ui.Painter, e *ble.Expanded, area ui.Rect, t ble.Theme, opacity float32, paint func(*ui.Painter, ui.Color)) {
	var buf [4]ble.Paint
	for _, pt := range ble.ResolvePaints(buf[:0], st.d, e.Node.Props["stroke"], t) {
		if !pt.HasColor {
			continue
		}
		c := WithAlpha(UIColor(pt.Color), opacity)
		if pt.Blend == ble.BlendModes[0] {
			paint(p, c)
			continue
		}
		st.blendedPaint(p, e, blendStage+2*pt.Index+1, area, pt.Blend, func(cp *ui.Painter) { paint(cp, c) })
	}
}

func (st *drawState) paintStroke(p *ui.Painter, r ui.Rect, path *ui.Path, c ui.Color, radius, width float32, cap_ ui.LineCap, join ui.LineJoin) {
	if path != nil {
		path.Cap(cap_).Join(join)
		p.StrokePath(path, width, c)
	} else {
		p.Stroke(r, c, radius, width)
	}
}

// innerShadow approximates an inner shadow with an inset dashed-dark
// edge (painter exposes outer shadows only).
func (st *drawState) innerShadow(p *ui.Painter, r ui.Rect, radius, x, y, blur float32, c ui.Color) {
	p.Clip(r, radius, func() {
		shrunk := ui.Rect{X: r.X + x, Y: r.Y + y, W: r.W, H: r.H}
		p.Stroke(shrunk, c, radius, max(st.px(1), blur/2))
	})
}

func WithAlpha(c ui.Color, k float32) ui.Color {
	if k >= 1 {
		return c
	}
	c.A = uint8(float32(c.A) * k)
	return c
}

func roundf(v float32) float32 { return float32(math.Round(float64(v))) }

func (st *drawState) capJoin(n *ble.Node, t ble.Theme) (ui.LineCap, ui.LineJoin) {
	cap_ := ui.ButtCap
	if s, ok := st.d.StrokeLinecap(n, t); ok {
		switch s {
		case "round":
			cap_ = ui.RoundCap
		case "square":
			cap_ = ui.SquareCap
		}
	}
	join := ui.MiterJoin
	if s, ok := st.d.StrokeLinejoin(n, t); ok {
		switch s {
		case "round":
			join = ui.RoundJoin
		case "bevel":
			join = ui.BevelJoin
		}
	}
	return cap_, join
}

type Measurer struct{ Painter *ui.Painter }

func (m Measurer) MeasureText(n *ble.Node, d *ble.Document, t ble.Theme, content string, wrap float64, growth string) (w, h float64) {
	st := &drawState{d: d}
	span := st.textSpan(n, t, content)
	var wrapF float32
	if growth == "fixed-width" || growth == "fixed-width-height" {
		wrapF = float32(wrap)
	}
	mw, mh, _ := st.measureSpan(m.Painter, n, t, span, wrapF)
	return float64(mw), float64(mh)
}
