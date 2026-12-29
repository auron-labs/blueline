// Package render paints an expanded, laid-out document onto a mygo painter.
package render

// render.go paints an expanded, laid-out document tree. It interprets
// every appearance property of the schema that the mygo painter can
// express: solid/gradient fills, images, strokes (alignment/cap/join),
// corner radii, shadows, opacity, rotation, flips, clipping, blend modes,
// text and notes.

import (
	"blueline/internal/ble"
	"blueline/internal/rgba"
	"maps"
	"math"

	mygostyle "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// UIColor converts a document color, its alpha 0 to 255, to a painter color,
// its alpha 0 to 1.
func UIColor(c rgba.Color) mygostyle.Color {
	return mygostyle.RGBA(c.R, c.G, c.B, float32(c.A)/255)
}

// EvalColor resolves a fill-ish value to a color when it is a plain
// color string or a {type:"color"} fill.
func EvalColor(d *ble.Document, v any, t ble.Theme) (mygostyle.Color, bool) {
	c, ok := ble.EvalColor(d, v, t)
	if !ok {
		return mygostyle.Color{}, false
	}
	return UIColor(c), true
}

type drawState struct {
	d      *ble.Document
	boxes  ble.Boxes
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
	// turned says the painter is rotated off the pixel grid: by anything but
	// quarter turns.
	turned bool
	// styles, when set, keeps what layers' properties were read as for
	// later paints (Extents).
	styles map[*ble.Expanded]*nodeStyle
	// roots are the top-level layers being painted, until readAhead has asked
	// for their pictures.
	roots []*ble.Expanded
	// whole is set when something painted depends on more than its own pixels
	// (DrawBand).
	whole bool
	// banded says several paints run at once, each of one band of a picture.
	banded bool
	// within tells apart the offscreen paints this one is inside (offscreen),
	// and bare is the layer painted there without its own effects.
	within uint64
	bare   *ble.Expanded
	// inSource says this paint is inside the source picture of a shadow.
	inSource bool
	// cast keeps the shadows this paint has worked out, so that nested ones
	// are not worked out again for every shadow that includes them.
	cast map[castKey]castShadow
	// once says the paint keeps no layer canvases for a later one. Exports
	// make the pixels of one picture while they paint the next, so a canvas
	// shared between them would change while it is read.
	once bool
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
func Draw(d *ble.Document, p *ui.Painter, boxes ble.Boxes, roots []*ble.Expanded, meas ble.Measurer, images *ImageCache, zoom float64) {
	DrawCached(d, p, boxes, roots, meas, images, zoom, nil, false, nil)
}

// DrawCached is Draw for a painter that shows only the visible document
// region (nil paints everything), skipping elements outside it. baked is for
// a painter whose only transform is a translation: the zoom is baked into the
// geometry instead of the painter. It measures where layers paint through
// extents, which keeps what it measured for later paints; nil measures
// afresh.
func DrawCached(d *ble.Document, p *ui.Painter, boxes ble.Boxes, roots []*ble.Expanded, meas ble.Measurer, images *ImageCache, zoom float64, visible *ble.Rect, baked bool, extents *Extents) {
	st := &drawState{d: d, boxes: boxes.Within(), meas: meas, images: images, zoom: zoom, visible: visible, baked: baked, roots: roots, styles: map[*ble.Expanded]*nodeStyle{}}
	st.drawRoots(p, roots, extents)
}

func (st *drawState) drawRoots(p *ui.Painter, roots []*ble.Expanded, extents *Extents) {
	if extents != nil {
		extents.sync(st.d)
		extents.keep(roots)
	}
	for _, e := range roots {
		if _, ok := st.boxes.Get(e); !ok {
			continue
		}
		if extents != nil {
			st.use(extents.of(st.d, e))
		}
		st.node(p, e, 1)
	}
}

// DrawRegion paints roots into a painter with no transform so that the
// document point (region.X, region.Y) lands at its origin, region.W by
// region.H document units spanning region.W*zoom by region.H*zoom of the
// painter's units. The zoom is baked into the geometry and the offset into the
// boxes: a painter transform, even a translation, sends
// every shape through the rasteriser's per-pixel transformed path, which is
// many times slower than the axis-aligned one. cull skips the layers outside
// region, as DrawCached does. extents is DrawCached's.
func DrawRegion(d *ble.Document, p *ui.Painter, boxes ble.Boxes, roots []*ble.Expanded, meas ble.Measurer, images *ImageCache, region ble.Rect, zoom float64, cull bool, extents *Extents) {
	var visible *ble.Rect
	if cull {
		visible = &ble.Rect{W: region.W, H: region.H}
	}
	st := &drawState{d: d, boxes: boxes.Shifted(-region.X, -region.Y).Within(), meas: meas, images: images, zoom: zoom, visible: visible, baked: true, roots: roots, once: true, styles: map[*ble.Expanded]*nodeStyle{}}
	st.drawRoots(p, roots, extents)
}

// DrawBand is DrawRegion with cull for one band of a picture painted in
// several. It reports whether the band's pixels are those of the whole picture painted at
// once: blurs and blended paints read or resample what is around them, which
// a band cuts off.
func DrawBand(d *ble.Document, p *ui.Painter, boxes ble.Boxes, roots []*ble.Expanded, meas ble.Measurer, images *ImageCache, region ble.Rect, zoom float64, extents *Extents) bool {
	st := &drawState{d: d, boxes: boxes.Shifted(-region.X, -region.Y).Within(), meas: meas, images: images, zoom: zoom, visible: &ble.Rect{W: region.W, H: region.H}, baked: true, roots: roots, banded: true, once: true}
	st.drawRoots(p, roots, extents)
	return !st.whole
}

// Extents remembers what painting laid-out layers found, so that a paint
// showing a small part of a large document need not measure all of it, and a
// paint of many layers, as zooming does, need not read their properties
// again: where each layer paints, its theme and its style. What it knows of a
// top-level layer holds while its Expanded does: a relayout keeps the
// Expanded of a layer only when nothing about it changed, and the session
// lays everything out anew after a change it did not follow.
type Extents struct {
	roots map[*ble.Expanded]*rootMemo
	// doc and base are the document and default theme what is kept was read
	// with.
	doc  *ble.Document
	base ble.Theme
}

// rootMemo is what Extents knows of one top-level layer and its subtree.
type rootMemo struct {
	extents map[*ble.Expanded]extent
	styles  map[*ble.Expanded]*nodeStyle
	themes  *ble.ThemeCache
}

// NewExtents returns an Extents that knows nothing yet.
func NewExtents() *Extents { return &Extents{roots: map[*ble.Expanded]*rootMemo{}} }

func (x *Extents) of(d *ble.Document, root *ble.Expanded) *rootMemo {
	m, ok := x.roots[root]
	if !ok {
		m = &rootMemo{extents: map[*ble.Expanded]extent{}, styles: map[*ble.Expanded]*nodeStyle{}, themes: d.NewThemeCache()}
		x.roots[root] = m
	}
	return m
}

// sync forgets everything when the document or its default theme, which
// every layer's theme starts from, is not what it was.
func (x *Extents) sync(d *ble.Document) {
	base := d.DefaultTheme()
	if x.doc == d && maps.Equal(x.base, base) {
		return
	}
	x.doc, x.base = d, base
	clear(x.roots)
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

// use makes st paint with what x knows of root.
func (st *drawState) use(m *rootMemo) {
	st.extents, st.styles, st.themes = m.extents, m.styles, m.themes
}

// Bounds is where the top-level layer root paints, in document space, and
// false when it paints nothing.
func (x *Extents) Bounds(d *ble.Document, boxes ble.Boxes, root *ble.Expanded) (ble.Rect, bool) {
	x.sync(d)
	st := &drawState{d: d, boxes: boxes}
	st.use(x.of(d, root))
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
	return !b.Intersects(st.visible.Inflate(margin))
}

// tooSmall reports whether a layer covers under half a pixel both ways on a
// viewport paint. Exports paint at full detail.
func (st *drawState) tooSmall(box ble.Rect) bool {
	return st.visible != nil && box.W*st.zoom < 0.5 && box.H*st.zoom < 0.5
}

func (st *drawState) node(p *ui.Painter, e *ble.Expanded, opacity float32) {
	box, ok := st.boxes.Get(e)
	if !ok {
		return
	}
	if st.culled(e) || st.tooSmall(box) {
		return
	}
	s := st.style(e)
	if s.hidden {
		return
	}
	opacity *= s.opacity
	if s.blur > 0 {
		st.blurredLayer(p, e, s.blur, opacity)
		return
	}
	st.content(p, e, box, s, opacity)
}

func (st *drawState) content(p *ui.Painter, e *ble.Expanded, box ble.Rect, s *nodeStyle, opacity float32) {
	xf := ble.Transform{Box: box, Rot: s.rot, FlipX: s.flipX, FlipY: s.flipY}
	st.withTransform(p, xf, func() { st.body(p, e, box, s, opacity) })
}

// body paints e and its children in e's own frame, before its transform.
func (st *drawState) body(p *ui.Painter, e *ble.Expanded, box ble.Rect, s *nodeStyle, opacity float32) {
	own := s.effects && st.bare != e
	// A group's or bare frame's shape is its children, so its inner
	// shadows go over them.
	overChildren := own && s.shaped && (e.Node.Type == "group" || e.Node.Type == "frame")
	inside := func() {
		st.paint(p, e, box, s, opacity)
		if own && !overChildren {
			st.effects(p, e, box, s, opacity, true)
		}
		xf := ble.Transform{Box: box, Rot: s.rot, FlipX: s.flipX, FlipY: s.flipY}
		if !xf.Identity() {
			st.transformed++
			defer func() { st.transformed-- }()
		}
		for _, k := range e.Children {
			st.node(p, k, opacity)
		}
	}
	// A drop shadow lies outside the layer, so the layer's own clip does not
	// hold it.
	if own {
		st.effects(p, e, box, s, opacity, false)
	}
	if s.clip {
		// Inside the transform, so the clip turns and flips with the box.
		p.Clip(boxRect(st.scaleBox(box)), st.px(s.radius), inside)
	} else {
		inside()
	}
	if overChildren {
		st.effects(p, e, box, s, opacity, true)
	}
}

// withTransform draws fn inside x, the transform that Transform.Invert undoes
// for hit testing: axis flips about the box centre, then clockwise rotation
// about the box's top-left corner.
func (st *drawState) withTransform(p *ui.Painter, x ble.Transform, fn func()) {
	if x.Identity() {
		fn()
		return
	}
	if math.Mod(x.Rot, 90) != 0 {
		turned := st.turned
		st.turned = true
		defer func() { st.turned = turned }()
	}
	x.Box = st.scaleBox(x.Box)
	m := x.Matrix()
	p.Transform(ui.Matrix{A: float32(m[0]), B: float32(m[1]), C: float32(m[2]), D: float32(m[3]), X: float32(m[4]), Y: float32(m[5])}, fn)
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

func (st *drawState) paint(p *ui.Painter, e *ble.Expanded, box ble.Rect, s *nodeStyle, opacity float32) {
	n, t := e.Node, s.theme
	world := box
	box = st.scaleBox(box)
	r := boxRect(box)
	maxR := float64(st.px(s.radius))
	path := st.shapePath(e, r, t)

	// Fills in order (text/icon use fill as ink, handled by their
	// type painters instead).
	switch n.Type {
	case "text", "icon":
	default:
		st.paintFills(p, e, r, path, float32(maxR), s.fills, t, opacity)
	}

	if s.emptySlot {
		st.pictureSlot(p, box, s.slotDirection, opacity)
	}

	switch n.Type {
	case "text":
		st.text(p, e, world, s, opacity)
	case "note":
		st.note(p, e, box, t, opacity)
	case "icon":
		st.icon(p, e, box, t, opacity)
	case "script":
		st.scriptPlaceholder(p, e, box, opacity)
	case "browser":
		st.browserNode(p, e, box, t)
	}

	if s.stroked {
		st.stroke(p, e, r, path, float32(maxR), opacity)
	}
}

func (st *drawState) fill(p *ui.Painter, r ui.Rect, path *ui.Path, radius float32, pt *ble.Paint, t ble.Theme, opacity float32) {
	switch pt.Kind {
	case ble.SolidPaint:
		if pt.HasColor {
			st.paintFill(p, r, path, WithAlpha(UIColor(pt.Color), opacity), radius)
		}
	case ble.GradientPaint:
		st.gradientFill(p, r, path, radius, pt, opacity)
	case ble.ImagePaint:
		st.imageFill(p, r, radius, pt, t, opacity)
	case ble.MeshPaint:
		st.meshFill(p, r, path, radius, pt, t, opacity)
	case ble.ShaderPaint:
		// Approximation: flat tint + dashed outline so the fill's
		// presence is visible without shader support.
		st.paintFill(p, r, path, mygostyle.RGBA(120, 90, 240, 0.1569), radius)
		p.StrokeDashed(r, mygostyle.RGBA(120, 90, 240, 0.6275), radius, st.px(1))
	}
}

func (st *drawState) paintFill(p *ui.Painter, r ui.Rect, path *ui.Path, c mygostyle.Color, radius float32) {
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
			p.ClipPath(path, func() { fillEllipseGradient(p, r, path.Bounds(), 0, spec, stops) })
			return
		}
		fillEllipseGradient(p, r, r, radius, spec, stops)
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

func (st *drawState) imageFill(p *ui.Painter, r ui.Rect, radius float32, pt *ble.Paint, t ble.Theme, opacity float32) {
	m := pt.Object()
	if st.images == nil {
		p.Fill(r, MissingImage, radius)
		return
	}
	url, _ := st.d.ImageURI(m["url"], t)
	if st.roots != nil && !st.images.has(url) {
		st.readAhead()
	}
	img := st.images.Get(st.d, url)
	if img == nil {
		p.Fill(r, MissingImage, radius)
		p.StrokeDashed(r, mygostyle.RGBA(160, 160, 170, 0.7843), radius, st.px(1))
		return
	}
	mode, _ := m["mode"].(string)
	crop := ble.ReadCrop(m["transform"])
	alpha := opacity * float32(pt.Opacity)
	if crop != ble.IdentityAffine || alpha < 1 {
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

// readAhead has the pictures this paint will show decoded on every core, as
// opening a design shows many at once.
func (st *drawState) readAhead() {
	// A state of its own: st remembers one top-level layer at a time (use).
	ahead := &drawState{d: st.d, boxes: st.boxes, zoom: st.zoom, visible: st.visible, baked: st.baked, styles: map[*ble.Expanded]*nodeStyle{}}
	var paths []string
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		if ahead.culled(e) {
			return
		}
		s := ahead.style(e)
		if s.hidden {
			return
		}
		for i := range s.fills {
			if pt := &s.fills[i]; pt.Kind == ble.ImagePaint {
				if path, err := st.d.ImageURI(pt.Object()["url"], s.theme); err == nil {
					paths = append(paths, path)
				}
			}
		}
		if s.rot != 0 || s.flipX || s.flipY {
			ahead.transformed++
			defer func() { ahead.transformed-- }()
		}
		for _, k := range e.Children {
			walk(k)
		}
	}
	for _, e := range st.roots {
		if _, ok := st.boxes.Get(e); ok {
			walk(e)
		}
	}
	st.roots = nil
	st.images.readAhead(paths)
}

func (st *drawState) stroke(p *ui.Painter, e *ble.Expanded, r ui.Rect, path *ui.Path, radius float32, opacity float32) {
	s := st.style(e)
	w, align := s.strokeWidth, s.strokeAlign
	if s.perSide {
		sides := s.strokeSides
		if path == nil && sides != [4]float64{w, w, w, w} {
			st.strokeSides(p, e, r, radius, sides, align, opacity)
			return
		}
	}
	if path != nil {
		st.strokeFills(p, e, r, path, radius, st.px(w), opacity)
		return
	}
	sw, ink := st.crispLine(st.px(w))
	opacity *= ink
	if align == "outer" {
		st.strokeFills(p, e, inflateRect(r, sw), nil, radius+sw, sw, opacity)
		return
	}
	st.strokeFills(p, e, r, nil, radius, sw, opacity)
}

// strokeSides paints only the sides of r that have a width, each at its own
// width (top, right, bottom, left), as strips along the edges. The top and
// bottom strips own the corners.
func (st *drawState) strokeSides(p *ui.Painter, e *ble.Expanded, r ui.Rect, radius float32, sides [4]float64, align string, opacity float32) {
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
	st.eachStrokeFill(p, e, inflateRect(clip, 1), opacity, func(cp *ui.Painter, c mygostyle.Color) {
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

func (st *drawState) strokeFills(p *ui.Painter, e *ble.Expanded, r ui.Rect, path *ui.Path, radius, width float32, opacity float32) {
	s := st.style(e)
	lineCap, join := s.strokeCap, s.strokeJoin
	// Joins can reach past the stroke's width.
	area := inflateRect(r, 2*width+1)
	if path != nil {
		area = inflateRect(path.Bounds(), 2*width+1)
	}
	st.eachStrokeFill(p, e, area, opacity, func(cp *ui.Painter, c mygostyle.Color) {
		st.paintStroke(cp, r, path, c, radius, width, lineCap, join)
	})
}

// eachStrokeFill calls paint for each stroke fill entry with its colour,
// inside a blend layer over area when the fill has a blend mode. A gradient
// strokes with its first stop (the painter has no gradient stroke on rects);
// images, meshes and shaders do not stroke.
func (st *drawState) eachStrokeFill(p *ui.Painter, e *ble.Expanded, area ui.Rect, opacity float32, paint func(*ui.Painter, mygostyle.Color)) {
	for _, pt := range st.style(e).strokePaints {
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

func (st *drawState) paintStroke(p *ui.Painter, r ui.Rect, path *ui.Path, c mygostyle.Color, radius, width float32, lineCap ui.LineCap, join ui.LineJoin) {
	if path != nil {
		path.Cap(lineCap).Join(join)
		p.StrokePath(path, width, c)
	} else {
		p.Border(r, c, width, radius)
	}
}

// WithAlpha scales a color's alpha by k, clamped to between clear and the
// color's own alpha.
func WithAlpha(c mygostyle.Color, k float32) mygostyle.Color {
	if k >= 1 {
		return c
	}
	c.A = uint8(float32(c.A) * max(k, 0))
	return c
}

func roundf(v float32) float32 { return float32(math.Round(float64(v))) }

func (st *drawState) capJoin(n *ble.Node, t ble.Theme) (ui.LineCap, ui.LineJoin) {
	lineCap := ui.ButtCap
	if s, ok := st.d.StrokeLinecap(n, t); ok {
		switch s {
		case "round":
			lineCap = ui.RoundCap
		case "square":
			lineCap = ui.SquareCap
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
	return lineCap, join
}

// Measurer measures text with the painter the document is rendered on, for
// layout.
type Measurer struct{ Painter *ui.Painter }

// MeasureText returns the laid-out width and height of content set on n.
func (m Measurer) MeasureText(n *ble.Node, d *ble.Document, t ble.Theme, content string, wrap float64, growth string) (w, h float64) {
	if n.Type == "note" {
		// A note's size includes its padding; wrap is the width of the card.
		var wrapF float32
		if growth == "fixed-width" {
			wrapF = float32(max(wrap-2*NotePadding, 1))
		}
		mw, mh := MeasureSpan(noteSpan(content, mygostyle.Color{}), wrapF)
		return float64(mw) + 2*NotePadding, float64(mh) + 2*NotePadding
	}
	st := &drawState{d: d}
	span := st.textSpan(n, t, content)
	var wrapF float32
	if ble.TextWraps(growth) {
		wrapF = float32(wrap)
	}
	mw, mh, _ := st.measureSpan(n, t, span, wrapF)
	return float64(mw), float64(mh)
}
