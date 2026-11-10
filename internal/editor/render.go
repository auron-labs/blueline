package editor

// render.go paints an expanded, laid-out document tree. It interprets
// every appearance property of the schema that the mygo painter can
// express: solid/gradient fills, images, strokes (alignment/cap/join),
// corner radii, shadows, opacity, rotation, flips, clipping, text and
// notes. Shader fills/effects and blend modes that the
// painter cannot express fall back to documented approximations.

import (
	"math"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// colorParse converts "#RGB" | "#RRGGBB" | "#RRGGBBAA" to ui.Color. Every
// colour of every node passes through it on each paint.
func colorParse(s string) (ui.Color, bool) {
	s = strings.TrimPrefix(s, "#")
	var v [4]uint8
	v[3] = 255
	switch len(s) {
	case 3:
		for i := range 3 {
			d, ok := hexDigit(s[i])
			if !ok {
				return ui.Color{}, false
			}
			v[i] = d * 17
		}
	case 6, 8:
		for i := 0; i < len(s); i += 2 {
			hi, ok1 := hexDigit(s[i])
			lo, ok2 := hexDigit(s[i+1])
			if !ok1 || !ok2 {
				return ui.Color{}, false
			}
			v[i/2] = hi<<4 | lo
		}
	default:
		return ui.Color{}, false
	}
	return ui.RGBA(v[0], v[1], v[2], float32(v[3])/255), true
}

func hexDigit(c byte) (uint8, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// evalColor resolves a fill-ish value to a color when it is a plain
// color string or a {type:"color"} fill.
func evalColor(d *pen.Document, v any, t pen.Theme) (ui.Color, bool) {
	v, err := d.Eval(v, t)
	if err != nil {
		return ui.Color{}, false
	}
	if s, ok := v.(string); ok {
		return colorParse(s)
	}
	if m, ok := v.(map[string]any); ok {
		if m["type"] == "color" {
			return evalColor(d, m["color"], t)
		}
	}
	return ui.Color{}, false
}

// fillList normalizes the fill property to a slice (single or array).
func fillList(v any) []any {
	if v == nil {
		return nil
	}
	if list, ok := v.([]any); ok {
		return list
	}
	return []any{v}
}

// drawState carries layout + render options through the walk.
type drawState struct {
	d      *pen.Document
	boxes  map[*pen.Expanded]pen.Rect
	meas   pen.Measurer
	images *ImageCache
	// zoom is how many of the painter's units one document unit spans.
	zoom float64
	// baked says the painter has no scale: every length and position is
	// multiplied by zoom as it is drawn. A scaling transform would turn each
	// clip into a mask the GPU must rasterise on the CPU.
	baked bool
	// themes memoises ThemeAt for this paint.
	themes *pen.ThemeCache
	// visible, when set, is the document-space region being painted; nodes
	// whose visual bounds miss it are skipped. extents memoises those bounds.
	visible *pen.Rect
	extents map[*pen.Expanded]extent
	// transformed counts the rotated or flipped ancestors being painted
	// inside; their local frame is no longer the document's, so no culling.
	transformed int
	// selOut records boxes of selected nodes for chrome drawing.
	debug bool
}

// themeAt is the theme at e, memoised for this paint. The result is shared and
// must not be modified.
func (st *drawState) themeAt(e *pen.Expanded) pen.Theme {
	if st.themes == nil {
		st.themes = st.d.NewThemeCache()
	}
	return st.themes.At(e)
}

// renderDocument paints the whole document into p at origin (canvas transform
// is applied by the caller, which passes its scale as zoom).
func renderDocument(d *pen.Document, p *ui.Painter, boxes map[*pen.Expanded]pen.Rect, roots []*pen.Expanded, meas pen.Measurer, images *ImageCache, zoom float64) {
	renderVisible(d, p, boxes, roots, meas, images, zoom, nil)
}

// renderVisible is renderDocument for a painter that shows only the visible
// document region (nil paints everything); elements outside it are skipped.
func renderVisible(d *pen.Document, p *ui.Painter, boxes map[*pen.Expanded]pen.Rect, roots []*pen.Expanded, meas pen.Measurer, images *ImageCache, zoom float64, visible *pen.Rect) {
	renderScaled(d, p, boxes, roots, meas, images, zoom, visible, false)
}

// renderScaled is renderVisible for a painter whose only transform is a
// translation: the zoom is baked into the geometry instead of the painter.
func renderScaled(d *pen.Document, p *ui.Painter, boxes map[*pen.Expanded]pen.Rect, roots []*pen.Expanded, meas pen.Measurer, images *ImageCache, zoom float64, visible *pen.Rect, baked bool) {
	st := &drawState{d: d, boxes: boxes, meas: meas, images: images, zoom: zoom, visible: visible, baked: baked}
	for _, e := range roots {
		st.node(p, e, 1)
	}
}

// px converts a length in document units to the painter's units.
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
	width = maxf(roundf(w), 1)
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

// scaleBox converts a document-space box to the painter's units.
func (st *drawState) scaleBox(b pen.Rect) pen.Rect {
	if !st.baked {
		return b
	}
	return pen.Rect{X: b.X * st.zoom, Y: b.Y * st.zoom, W: b.W * st.zoom, H: b.H * st.zoom}
}

// culled reports whether e paints entirely outside the visible region.
func (st *drawState) culled(e *pen.Expanded) bool {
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
func (st *drawState) tooSmall(box pen.Rect) bool {
	return st.visible != nil && box.W*st.zoom < 0.5 && box.H*st.zoom < 0.5
}

// node paints one expanded element and its children.
func (st *drawState) node(p *ui.Painter, e *pen.Expanded, opacity float32) {
	box, ok := st.boxes[e]
	if !ok {
		return
	}
	if st.culled(e) || st.tooSmall(box) {
		return
	}
	n := e.Node
	t := st.themeAt(e)

	// enabled=false hides the node entirely (schema `enabled`).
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

// content paints the node and its children inside the node's transform and clip.
func (st *drawState) content(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32) {
	xf := nodeXform(st.d, e, box, st.themeAt(e))
	draw := func() {
		st.paint(p, e, box, t, opacity)
		if !xf.identity() {
			st.transformed++
			defer func() { st.transformed-- }()
		}
		for _, k := range e.Children {
			st.node(p, k, opacity)
		}
	}
	if cl, ok := st.d.EvalBool(e.Node, "clip", t); ok && cl {
		radius, _ := st.d.EvalNum(e.Node, "cornerRadius", t)
		p.Clip(boxRect(st.scaleBox(box)), st.px(radius), func() {
			st.withTransform(p, xf, draw)
		})
		return
	}
	st.withTransform(p, xf, draw)
}

// withTransform draws fn inside x, the transform that rotation.go inverts
// for hit testing: axis flips about the box centre, then clockwise rotation
// about the box's top-left corner.
func (st *drawState) withTransform(p *ui.Painter, x xform, fn func()) {
	if x.identity() {
		fn()
		return
	}
	box := st.scaleBox(x.box)
	p.Transform(ui.Rotation(float32(x.rot)), float32(box.X), float32(box.Y), func() {
		if x.flipX || x.flipY {
			sx, sy := float32(1), float32(1)
			if x.flipX {
				sx = -1
			}
			if x.flipY {
				sy = -1
			}
			p.Transform(ui.Scaling(sx, sy), float32(box.X+box.W/2), float32(box.Y+box.H/2), fn)
		} else {
			fn()
		}
	})
}

func boxRect(b pen.Rect) ui.Rect {
	return ui.Rect{X: float32(b.X), Y: float32(b.Y), W: float32(b.W), H: float32(b.H)}
}

// radii resolves cornerRadius (uniform or [4]).
func (st *drawState) radii(n *pen.Node, t pen.Theme) (float64, [4]float64, bool) {
	return cornerRadii(st.d, n, t)
}

// cornerRadii resolves cornerRadius (uniform or [4]) as the largest radius
// and the per-corner values.
func cornerRadii(d *pen.Document, n *pen.Node, t pen.Theme) (float64, [4]float64, bool) {
	raw, ok := n.Props["cornerRadius"]
	if !ok {
		return 0, [4]float64{}, false
	}
	v, err := d.Eval(raw, t)
	if err != nil {
		return 0, [4]float64{}, false
	}
	if f, ok := pen.Number(v); ok {
		return f, [4]float64{f, f, f, f}, true
	}
	if list, ok := v.([]any); ok && len(list) == 4 {
		var r [4]float64
		for i, x := range list {
			value, err := d.Eval(x, t)
			if err != nil {
				return 0, [4]float64{}, false
			}
			f, _ := pen.Number(value)
			r[i] = f
		}
		m := r[0]
		for _, x := range r[1:] {
			if x > m {
				m = x
			}
		}
		return m, r, true
	}
	return 0, [4]float64{}, false
}

// shapePath returns the node's silhouette as a path for shape types
// (ellipse, polygon, path), nil for rounded-rect types.
func (st *drawState) shapePath(e *pen.Expanded, r ui.Rect, t pen.Theme) *ui.Path {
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
		if count < 3 {
			count = 3
		}
		return polygonPath(r, int(count+0.5))
	case "path":
		return st.svgGeometry(n, r, t)
	}
	return nil
}

// paint draws the node's own appearance (fills, stroke, effects, text).
func (st *drawState) paint(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32) {
	n := e.Node
	world := box
	box = st.scaleBox(box)
	r := boxRect(box)
	maxR, _, _ := st.radii(n, t)
	maxR = float64(st.px(maxR))
	path := st.shapePath(e, r, t)

	// Effects that draw behind the fill: outer shadows and background blur.
	st.effects(p, e, r, t, opacity, false)

	// Fills in order (text/icon use fill as ink, handled by their
	// type painters instead).
	switch n.Type {
	case "text", "icon":
	default:
		if v, ok := n.Props["fill"]; ok {
			st.paintFills(p, e, r, path, float32(maxR), fillList(v), t, opacity)
		}
	}

	// Type-specific content.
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

	// Stroke above fills.
	st.stroke(p, e, r, path, float32(maxR), t, opacity)

	// Inner shadows and remaining effects on top.
	st.effects(p, e, r, t, opacity, true)
}

// fillOne paints one fill entry, into path when non-nil else the
// rounded rect.
func (st *drawState) fill(p *ui.Painter, e *pen.Expanded, r ui.Rect, path *ui.Path, radius float32, f any, t pen.Theme, opacity float32) {
	if m, ok := f.(map[string]any); ok {
		if en, ok := m["enabled"]; ok {
			if b, ok := en.(bool); ok && !b {
				return
			}
		}
		switch m["type"] {
		case "color", nil:
			if c, ok := evalColor(st.d, m["color"], t); ok {
				st.paintFill(p, r, path, withAlpha(c, opacity), radius)
			}
			return
		case "gradient":
			st.gradientFill(p, r, path, radius, m, t, opacity)
			return
		case "image":
			st.imageFill(p, e, r, radius, m, t, opacity)
			return
		case pen.PaintMeshGradientType:
			st.meshFill(p, r, path, radius, m, t, opacity)
			return
		case "shader":
			// Approximation: flat tint + dashed outline so the fill's
			// presence is visible without shader support.
			st.paintFill(p, r, path, ui.RGBA(120, 90, 240, 0.1569), radius)
			p.StrokeDashed(r, ui.RGBA(120, 90, 240, 0.6275), radius, st.px(1))
			return
		}
		return
	}
	if c, ok := evalColor(st.d, f, t); ok {
		st.paintFill(p, r, path, withAlpha(c, opacity), radius)
		return
	}
}

// paintFill fills either a path or a rounded rect.
func (st *drawState) paintFill(p *ui.Painter, r ui.Rect, path *ui.Path, c ui.Color, radius float32) {
	if path != nil {
		p.FillPath(path, c)
	} else {
		p.Fill(r, c, radius)
	}
}

// gradientFill maps pen gradients to the painter's gradient ops.
func (st *drawState) gradientFill(p *ui.Painter, r ui.Rect, path *ui.Path, radius float32, m map[string]any, t pen.Theme, opacity float32) {
	var stops []ui.GradientStop
	if cols, ok := m["colors"].([]any); ok {
		for _, item := range cols {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			c, ok := evalColor(st.d, cm["color"], t)
			if !ok {
				continue
			}
			pos, _ := pen.Number(cm["position"])
			stops = append(stops, ui.GradientStop{Color: withAlpha(c, opacity), At: float32(pos)})
		}
	}
	if len(stops) == 0 {
		return
	}
	if o, ok := m["opacity"]; ok {
		if f, ok := pen.Number(o); ok {
			for i := range stops {
				stops[i].Color = withAlpha(stops[i].Color, float32(f))
			}
		}
	}
	sort.SliceStable(stops, func(i, j int) bool { return stops[i].At < stops[j].At })

	spec := pen.ReadGradient(m)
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
	default: // linear
		angle, from, to := pen.CSSLinear(spec, float64(r.W), float64(r.H))
		g := ui.LinearGradient{Angle: float32(angle), Stops: stretchStops(stops, from, to)}
		if path != nil {
			p.FillPathGradient(path, g)
		} else {
			p.FillGradient(r, g, radius)
		}
	}
}

// imageFill draws an image fill honoring mode cover|contain|stretch, its crop
// transform and its opacity.
func (st *drawState) imageFill(p *ui.Painter, e *pen.Expanded, r ui.Rect, radius float32, m map[string]any, t pen.Theme, opacity float32) {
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
	crop := pen.ReadCrop(m["transform"])
	alpha := opacity
	if o, ok := pen.Number(m["opacity"]); ok {
		alpha *= float32(o)
	}
	if crop != pen.IdentityCrop || alpha < 1 {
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

// stroke paints the node stroke honoring width/alignment.
func (st *drawState) stroke(p *ui.Painter, e *pen.Expanded, r ui.Rect, path *ui.Path, radius float32, t pen.Theme, opacity float32) {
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
		sides := [4]float64{} // top, right, bottom, left
		w = 0
		for i, k := range []string{"top", "right", "bottom", "left"} {
			sides[i], _ = pen.Number(m[k])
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
func (st *drawState) strokeSides(p *ui.Painter, e *pen.Expanded, r ui.Rect, radius float32, sides [4]float64, align string, t pen.Theme, opacity float32) {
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
		reach = maxf(reach, out[i])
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
					cp.Fill(s.rect, withAlpha(c, s.ink), 0)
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

// strokeFills paints each stroke fill entry as a stroke.
func (st *drawState) strokeFills(p *ui.Painter, e *pen.Expanded, r ui.Rect, path *ui.Path, radius, width float32, t pen.Theme, opacity float32) {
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
// inside a blend layer over area when the fill has a blend mode.
func (st *drawState) eachStrokeFill(p *ui.Painter, e *pen.Expanded, area ui.Rect, t pen.Theme, opacity float32, paint func(*ui.Painter, ui.Color)) {
	raw, _ := e.Node.Props["stroke"]
	for i, f := range fillList(raw) {
		c, ok := st.strokeColor(f, t)
		if !ok {
			continue
		}
		c = withAlpha(c, opacity)
		mode := pen.PaintBlendMode(f)
		if mode == pen.BlendModes[0] {
			paint(p, c)
			continue
		}
		st.blendedPaint(p, e, blendStage+2*i+1, area, mode, func(cp *ui.Painter) { paint(cp, c) })
	}
}

// strokeColor is the colour a stroke fill paints with. Gradient strokes
// approximate with the first stop's colour (the painter has no gradient
// stroke on rects); images, meshes and shaders do not stroke.
func (st *drawState) strokeColor(f any, t pen.Theme) (ui.Color, bool) {
	m, ok := f.(map[string]any)
	if !ok {
		return evalColor(st.d, f, t)
	}
	if !pen.PaintEnabled(m) {
		return ui.Color{}, false
	}
	switch m["type"] {
	case "color", nil:
		return evalColor(st.d, m["color"], t)
	case "gradient":
		if cols, ok := m["colors"].([]any); ok && len(cols) > 0 {
			if cm, ok := cols[0].(map[string]any); ok {
				return evalColor(st.d, cm["color"], t)
			}
		}
	}
	return ui.Color{}, false
}

// paintStroke strokes a path or a rounded rect.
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
		p.Stroke(shrunk, c, radius, maxf(st.px(1), blur/2))
	})
}

func mnum(v any, d float64) float64 {
	if f, ok := pen.Number(v); ok {
		return f
	}
	return d
}

func firstNonNil(v any, d any) any {
	if v != nil {
		return v
	}
	return d
}

func withAlpha(c ui.Color, k float32) ui.Color {
	if k >= 1 {
		return c
	}
	c.A = uint8(float32(c.A) * k)
	return c
}

func insetRect(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: r.W - 2*d, H: r.H - 2*d}
}

func roundf(v float32) float32 { return float32(math.Round(float64(v))) }

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// capJoin resolves strokeLinecap/strokeLinejoin to painter values.
func (st *drawState) capJoin(n *pen.Node, t pen.Theme) (ui.LineCap, ui.LineJoin) {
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
