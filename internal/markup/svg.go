package markup

// svg.go: the SVG export. Each layer becomes one shape per fill paint,
// bottom first, then its stroke. Solid colours and linear and radial gradients
// paint the shape itself; images and mesh gradients are embedded and clipped
// to it. Shadows and layer blur are filters (svg_effects.go).
//
// It follows the painter (internal/render): a layer's opacity multiplies into
// everything inside it, clipping holds a layer and its children to its box,
// a mask holds the layers after it to its outline, and rotation and flips turn both. Text is written as glyph outlines when its
// font file is at hand. What it cannot hold as the canvas shows it, such as
// noise, background blur and angular gradients, is listed with the markup
// (svg_unsupported.go).

import (
	"blueline/internal/ble"
	"blueline/internal/blecss"
	"blueline/internal/fonts"
	"blueline/internal/icons"
	"blueline/internal/render"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/style"
)

// svgWriter accumulates an SVG document: the shapes in order, and the
// gradients, clip paths and filters they reference.
type svgWriter struct {
	src    Source
	assets *exportAssets
	themes *ble.ThemeCache
	body   svgText
	defs   svgText
	nextID int
	// drawing is the layer whose own paints are being written, and lost what
	// the markup does not hold as the canvas shows it.
	drawing *ble.Expanded
	lost    *svgLosses
}

// svgLayer is one thing a node draws. A shape layer paints the node's own
// outline and can carry the node's stroke; others are images.
type svgLayer struct {
	shape bool
	draw  func(out *svgText, stroke string)
}

// svgShape writes a node's outline element with the given attributes.
type svgShape func(attrs string) string

// SVG renders src as a standalone SVG document: every selected layer (all
// top-level layers when the selection is empty) with its children. It also
// returns what the document does not hold as the canvas shows it, a line for
// each kind, empty when there is nothing to say.
func SVG(src Source) (markup []byte, unsupported []string) {
	docs, unsupported := SVGs([]Source{src})
	return docs[0], unsupported
}

// SVGs is SVG for several documents, listing what any of them does not hold
// together.
func SVGs(srcs []Source) (docs [][]byte, unsupported []string) {
	lost := &svgLosses{}
	for _, src := range srcs {
		docs = append(docs, svgDocument(src, lost))
	}
	return docs, lost.list()
}

func svgDocument(src Source, lost *svgLosses) []byte {
	w := &svgWriter{src: src, assets: newExportAssets(src.Doc, true), themes: src.Doc.NewThemeCache(), lost: lost}
	w.layers(src.Roots, 1)

	origin, open, end := ble.Point{X: src.Box.X, Y: src.Box.Y}, "", ""
	if src.AtOrigin && origin != (ble.Point{}) {
		open, end = fmt.Sprintf("<g transform=\"translate(%s %s)\">", fmtNum(-origin.X), fmtNum(-origin.Y)), "</g>\n"
		origin = ble.Point{}
	}
	head := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="%g %g %g %g" width="%g" height="%g">`+"\n",
		origin.X, origin.Y, src.Box.W, src.Box.H, src.Box.W, src.Box.H)
	const defs, defsEnd, tail = "<defs>\n", "</defs>\n", "</svg>\n"
	out := make([]byte, 0, len(head)+len(defs)+w.defs.Len()+len(defsEnd)+len(open)+w.body.Len()+len(end)+len(tail))
	out = append(out, head...)
	if w.defs.Len() > 0 {
		out = append(w.defs.appendTo(append(out, defs...)), defsEnd...)
	}
	out = append(w.body.appendTo(append(out, open...)), end...)
	return append(out, tail...)
}

// layers writes each node and its children, opacity being their ancestors'.
func (w *svgWriter) layers(list []*ble.Expanded, opacity float64) {
	d := w.src.Doc
	for _, e := range list {
		r, ok := w.src.Layout.Boxes.Get(e)
		if !ok {
			continue
		}
		t := w.themes.At(e)
		if en, ok := d.EvalBool(e.Node, "enabled", t); ok && !en {
			continue
		}
		own := opacity
		if o, ok := d.EvalNum(e.Node, "opacity", t); ok {
			own *= max(0, min(1, o))
		}
		groups := 0
		shadows := render.Shadows(d, e.Node, t)
		// A shadow on a layer that cannot be seen shows nothing.
		if own == 0 {
			shadows = nil
		}
		if own > 0 {
			w.effectLosses(e, t)
		}
		shaped := len(shadows) > 0 && d.ShadowFollowsShape(e.Node, t)
		// Layer blur takes in the transform, as the painter's does.
		if sigma := render.LayerBlurSigma(d, e.Node, t); sigma > 0 {
			_, outer := render.EffectBounds(d, w.src.Layout.Boxes, e)
			w.openFiltered(w.blurFilter(outer, sigma), outer, len(e.Children))
			groups++
		}
		if xf := d.NodeTransform(e, r, t); !xf.Identity() {
			m := xf.Matrix()
			fmt.Fprintf(&w.body, `<g transform="matrix(%s %s %s %s %s %s)">`,
				fmtNum(m[0]), fmtNum(m[1]), fmtNum(m[2]), fmtNum(m[3]), fmtNum(m[4]), fmtNum(m[5]))
			groups++
		}
		if shaped {
			local, _ := render.EffectBounds(d, w.src.Layout.Boxes, e)
			id, region := w.shapeShadowFilter(shadows, local, own)
			w.openFiltered(id, region, len(e.Children))
			groups++
		} else {
			// Before the clip, which does not hold the layer's own drop shadow.
			w.boxShadows(e.Node, r, t, shadows, false, own)
		}
		// Inside the transform, so the clip turns and flips with the box, as
		// the painter's does.
		if clip, ok := d.EvalBool(e.Node, "clip", t); ok && clip {
			radius, _, _ := d.CornerRadii(e.Node, t)
			id := w.newID("clip")
			fmt.Fprintf(&w.defs, "<clipPath id=\"%s\"><rect x=\"%g\" y=\"%g\" width=\"%g\" height=\"%g\" rx=\"%g\"/></clipPath>\n", id, r.X, r.Y, r.W, r.H, cornerWithin(r, radius))
			fmt.Fprintf(&w.body, `<g clip-path="url(#%s)">`, id)
			groups++
		}
		if own > 0 {
			w.drawing = e
		} else {
			w.drawing = nil
		}
		w.node(e, r, own)
		if !shaped {
			w.boxShadows(e.Node, r, t, shadows, true, own)
		}
		w.children(e, own)
		w.body.WriteString(strings.Repeat("</g>", groups))
	}
}

// children writes what e holds, layers with a mask in a group clipped to its
// outline.
func (w *svgWriter) children(e *ble.Expanded, opacity float64) {
	d := w.src.Doc
	var open *ble.Expanded
	clipped := false
	end := func() {
		if clipped {
			w.body.WriteString("</g>")
		}
		clipped = false
	}
	for child, mask := range d.MaskedChildren(e) {
		if mask != open {
			end()
			open = mask
			if mask != nil {
				clipped = w.openMask(mask)
			}
		}
		w.layers([]*ble.Expanded{child}, opacity)
	}
	end()
}

// openMask opens a group clipped to the outline of mask, and reports whether
// the mask has one.
func (w *svgWriter) openMask(mask *ble.Expanded) bool {
	d := w.src.Doc
	box, ok := w.src.Layout.Boxes.Get(mask)
	if !ok {
		return false
	}
	var failed error
	path := render.SVGPathData(func(b render.PathBuilder) {
		failed = render.MaskOutline(b, d, mask, box, ble.IdentityAffine)
	})
	if failed != nil {
		return false
	}
	rule := ""
	if render.EvenOdd(d, mask.Node, w.themes.At(mask)) {
		rule = ` clip-rule="evenodd"`
	}
	id := w.newID("mask")
	fmt.Fprintf(&w.defs, "<clipPath id=\"%s\"><path d=\"%s\"%s/></clipPath>\n", id, path, rule)
	fmt.Fprintf(&w.body, `<g clip-path="url(#%s)">`, id)
	return true
}

func (w *svgWriter) newID(prefix string) string {
	w.nextID++
	return fmt.Sprintf("%s%d", prefix, w.nextID)
}

// topColor is the colour of the top-most paint that has one, as text and
// icons use.
func topColor(paints []ble.Paint) (style.Color, bool) {
	for _, paint := range slices.Backward(paints) {
		if paint.HasColor {
			return render.UIColor(paint.Color), true
		}
	}
	return style.Color{}, false
}

func (w *svgWriter) node(e *ble.Expanded, r ble.Rect, opacity float64) {
	n, d := e.Node, w.src.Doc
	t := w.themes.At(e)
	fills := ble.ResolvePaints(nil, d, n.Value("fill"), t)

	switch n.Type {
	case "text", "note":
		w.text(e, r, fills, t, opacity)
		w.boxStroke(n, r, t, opacity)
	case "icon":
		w.icon(e, r, fills, t, opacity)
		w.boxStroke(n, r, t, opacity)
	case "ellipse", "polygon", "path":
		shape := w.outline(n, r, t)
		layers := w.fillLayers(fills, shape, r, t, opacity)
		stroke := w.strokeAttrs(n, t, opacity)
		if stroke != "" {
			capJoin := w.capJoinAttrs(n, t)
			stroke += capJoin
			if len(layers) == 0 || !layers[len(layers)-1].shape {
				layers = append(layers, shapeLayer(shape, ` fill="none"`, ""))
			}
		}
		w.draw(layers, stroke)
	default:
		w.draw(w.fillLayers(fills, w.box(n, r, t, 0), r, t, opacity), "")
		w.boxStroke(n, r, t, opacity)
	}
}

func (w *svgWriter) fillLayers(fills []ble.Paint, shape svgShape, r ble.Rect, t ble.Theme, opacity float64) []svgLayer {
	var layers []svgLayer
	for _, p := range fills {
		if l, ok := w.layer(p, shape, r, t, opacity); ok {
			layers = append(layers, l)
		}
	}
	return layers
}

// lose notes a loss on the layer being written, unless it cannot be seen.
func (w *svgWriter) lose(kind svgLoss) {
	if w.drawing != nil {
		w.lost.add(kind, w.drawing)
	}
}

// draw writes layers, the last carrying the stroke.
func (w *svgWriter) draw(layers []svgLayer, stroke string) {
	for i, l := range layers {
		if i < len(layers)-1 {
			l.draw(&w.body, "")
			continue
		}
		l.draw(&w.body, stroke)
	}
}

// strokeAttrs are the paint and width of the node's stroke, or "" without one.
func (w *svgWriter) strokeAttrs(n *ble.Node, t ble.Theme, opacity float64) string {
	paints := ble.ResolvePaints(nil, w.src.Doc, n.Value("stroke"), t)
	c, ok := topColor(paints)
	if !ok {
		return ""
	}
	// The painter strokes with every coloured paint; an opaque top one hides
	// the rest.
	coloured := slices.DeleteFunc(paints, func(p ble.Paint) bool { return !p.HasColor })
	if top := coloured[len(coloured)-1]; top.Blend != ble.BlendModes[0] || len(coloured) > 1 && top.Color.A < 255 {
		w.lose(lostStrokePaint)
	}
	attrs := fmt.Sprintf(` stroke="%s" stroke-width="%g"`, icons.CSSColor(c), w.src.Doc.StrokeWidth(n, t))
	if opacity < 1 {
		attrs += fmt.Sprintf(` stroke-opacity="%g"`, opacity)
	}
	return attrs
}

func (w *svgWriter) capJoinAttrs(n *ble.Node, t ble.Theme) string {
	attrs := ""
	if v, ok := w.src.Doc.StrokeLinecap(n, t); ok && (v == "round" || v == "square") {
		attrs += fmt.Sprintf(` stroke-linecap="%s"`, v)
	}
	if v, ok := w.src.Doc.StrokeLinejoin(n, t); ok && (v == "round" || v == "bevel") {
		attrs += fmt.Sprintf(` stroke-linejoin="%s"`, v)
	}
	return attrs
}

// boxStroke strokes a layer's box where the painter does: inside it, or
// outside it for an outer stroke.
func (w *svgWriter) boxStroke(n *ble.Node, r ble.Rect, t ble.Theme, opacity float64) {
	stroke := w.strokeAttrs(n, t, opacity)
	if stroke == "" {
		return
	}
	width := w.src.Doc.StrokeWidth(n, t)
	if sides, ok := n.Value("strokeWidth").(map[string]any); ok {
		for _, side := range []string{"top", "right", "bottom", "left"} {
			if v, _ := ble.Number(sides[side]); v != width {
				w.lose(lostSideWidths)
			}
		}
	}
	inset := width / 2
	if align, _ := w.src.Doc.EvalStr(n, "strokeAlignment", t); align == "outer" {
		inset = -inset
	}
	w.body.WriteString(w.box(n, r, t, inset)(` fill="none"` + stroke))
}

// cornerWithin is a corner radius held to half the shorter side of r, as the
// canvas draws it: SVG rounds a rect with a larger one into an ellipse.
func cornerWithin(r ble.Rect, radius float64) float64 {
	return max(0, min(radius, r.W/2, r.H/2))
}

// box is the rectangle of a node's box, drawn inset from its edges, with its
// corner radii.
func (w *svgWriter) box(n *ble.Node, r ble.Rect, t ble.Theme, inset float64) svgShape {
	_, radii, _ := w.src.Doc.CornerRadii(n, t)
	r = ble.Rect{X: r.X + inset, Y: r.Y + inset, W: max(0, r.W-2*inset), H: max(0, r.H-2*inset)}
	for i, radius := range radii {
		if radius > 0 {
			radii[i] = max(0, radius-inset)
		}
	}
	if radii != [4]float64{radii[0], radii[0], radii[0], radii[0]} {
		path := render.SVGPathData(func(b render.PathBuilder) { render.RoundedRect(b, r, radii) })
		return func(attrs string) string { return fmt.Sprintf(`<path d="%s"%s/>`, path, attrs) }
	}
	return func(attrs string) string {
		return fmt.Sprintf(`<rect x="%g" y="%g" width="%g" height="%g" rx="%g"%s/>`, r.X, r.Y, r.W, r.H, cornerWithin(r, radii[0]), attrs)
	}
}

// outline is the silhouette of an ellipse, polygon or path node.
func (w *svgWriter) outline(n *ble.Node, r ble.Rect, t ble.Theme) svgShape {
	d := w.src.Doc
	switch n.Type {
	case "ellipse":
		inner, _ := d.EvalNum(n, "innerRadius", t)
		sweep, _ := d.EvalNum(n, "sweepAngle", t)
		if inner <= 0 && (sweep == 0 || math.Abs(sweep) >= 360) {
			return func(attrs string) string {
				return fmt.Sprintf(`<ellipse cx="%g" cy="%g" rx="%g" ry="%g"%s/>`, r.X+r.W/2, r.Y+r.H/2, r.W/2, r.H/2, attrs)
			}
		}
	case "polygon":
		count, _ := d.EvalNum(n, "polygonCount", t)
		pts := []string{}
		for _, v := range ble.PolygonVertices(count, r) {
			pts = append(pts, fmt.Sprintf("%g,%g", v.X, v.Y))
		}
		points := strings.Join(pts, " ")
		return func(attrs string) string { return fmt.Sprintf(`<polygon points="%s"%s/>`, points, attrs) }
	}
	// The geometry is written already fitted to the box, so that the stroke
	// keeps its width.
	var failed error
	path := render.SVGPathData(func(b render.PathBuilder) { failed = render.Outline(b, d, n, t, r) })
	if failed != nil {
		return func(string) string { return "" }
	}
	rule := ""
	if render.EvenOdd(d, n, t) {
		rule = ` fill-rule="evenodd" clip-rule="evenodd"`
	}
	return func(attrs string) string { return fmt.Sprintf(`<path d="%s"%s%s/>`, path, rule, attrs) }
}

func shapeLayer(shape svgShape, fill, blend string) svgLayer {
	return svgLayer{shape: true, draw: func(out *svgText, stroke string) {
		attrs := fill + stroke
		if blend != "" {
			attrs += fmt.Sprintf(` style="mix-blend-mode:%s"`, blend)
		}
		out.WriteString(shape(attrs))
	}}
}

func fillAttrs(fill string, opacity float64) string {
	attrs := fmt.Sprintf(` fill="%s"`, fill)
	if opacity < 1 {
		attrs += fmt.Sprintf(` fill-opacity="%g"`, opacity)
	}
	return attrs
}

// layer turns a paint into what draws it; ok is false for a paint SVG has no
// form for.
func (w *svgWriter) layer(p ble.Paint, shape svgShape, r ble.Rect, t ble.Theme, opacity float64) (svgLayer, bool) {
	blend := cssBlendModes[p.Blend]
	if blend == "" && p.Blend != ble.BlendModes[0] {
		w.lose(lostBlendMode)
	}
	switch p.Kind {
	case ble.SolidPaint:
		if !p.HasColor {
			return svgLayer{}, false
		}
		return shapeLayer(shape, fillAttrs(icons.CSSColor(render.UIColor(p.Color)), p.Opacity*opacity), blend), true
	case ble.GradientPaint:
		if len(p.Stops) == 0 {
			return svgLayer{}, false
		}
		if p.Gradient.Type == "angular" {
			w.lose(lostAngularGradient)
			return shapeLayer(shape, fillAttrs(icons.CSSColor(render.UIColor(p.Stops[0].Color)), opacity), blend), true
		}
		return shapeLayer(shape, fillAttrs("url(#"+w.gradient(p, r)+")", opacity), blend), true
	case ble.ImagePaint:
		return w.imageLayer(p, shape, r, t, opacity, blend), true
	case ble.MeshPaint:
		src, ok := w.assets.meshSource(p.Object(), t)
		if !ok {
			return svgLayer{}, false
		}
		return w.embeddedImage(shape, src, r.X, r.Y, r.W, r.H, "none", p.Opacity*opacity, blend), true
	case ble.ShaderPaint:
		w.lose(lostShaderFill)
	}
	return svgLayer{}, false
}

// gradient defines a linear or radial gradient over the node's box and
// returns its id.
func (w *svgWriter) gradient(p ble.Paint, r ble.Rect) string {
	id := w.newID("gradient")
	g := p.Gradient
	if g.Type == "radial" {
		centre := ble.Point{X: r.X + g.CenterX*r.W, Y: r.Y + g.CenterY*r.H}
		ex := g.EllipsePoint(0, r.W, r.H)
		ey := g.EllipsePoint(math.Pi/2, r.W, r.H)
		// The unit circle, mapped onto the gradient's ellipse.
		fmt.Fprintf(&w.defs, `<radialGradient id="%s" gradientUnits="userSpaceOnUse" cx="0" cy="0" r="1" gradientTransform="matrix(%s %s %s %s %s %s)">`,
			id, fmtNum(ex.X-g.CenterX*r.W), fmtNum(ex.Y-g.CenterY*r.H), fmtNum(ey.X-g.CenterX*r.W), fmtNum(ey.Y-g.CenterY*r.H), fmtNum(centre.X), fmtNum(centre.Y))
	} else {
		start, end := g.LinearLine(r.W, r.H)
		fmt.Fprintf(&w.defs, `<linearGradient id="%s" gradientUnits="userSpaceOnUse" x1="%s" y1="%s" x2="%s" y2="%s">`,
			id, fmtNum(r.X+start.X), fmtNum(r.Y+start.Y), fmtNum(r.X+end.X), fmtNum(r.Y+end.Y))
	}
	for _, stop := range p.Stops {
		alpha := float64(stop.Color.A) / 255 * p.Opacity
		fmt.Fprintf(&w.defs, `<stop offset="%g" stop-color="%s" stop-opacity="%g"/>`,
			max(0, min(1, stop.At)), stop.Color.Opaque().Hex(), max(0, min(1, alpha)))
	}
	if g.Type == "radial" {
		w.defs.WriteString("</radialGradient>\n")
	} else {
		w.defs.WriteString("</linearGradient>\n")
	}
	return id
}

// imageLayer is an image paint, placed as the HTML export places it. An image
// that cannot be read leaves the placeholder the editor paints.
func (w *svgWriter) imageLayer(p ble.Paint, shape svgShape, r ble.Rect, t ble.Theme, opacity float64, blend string) svgLayer {
	paint := p.Object()
	src, iw, ih, err := w.assets.imageSource(paint["url"], t)
	if err != nil {
		return shapeLayer(shape, fillAttrs(icons.CSSColor(render.MissingImage), opacity), blend)
	}
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		w.lose(lostRemoteImage)
	}
	mode, _ := paint["mode"].(string)
	crop := ble.ReadCrop(paint["transform"])
	if crop == ble.IdentityAffine || iw == 0 || ih == 0 {
		return w.embeddedImage(shape, src, r.X, r.Y, r.W, r.H, blecss.PreserveAspectRatio(mode), p.Opacity*opacity, blend)
	}
	placed := ble.ImageRect(mode, float64(iw), float64(ih), r.W, r.H, crop)
	return w.embeddedImage(shape, src, r.X+placed.X, r.Y+placed.Y, placed.W, placed.H, "none", p.Opacity*opacity, blend)
}

// embeddedImage is an image placed at x, y and clipped to the node's outline.
func (w *svgWriter) embeddedImage(shape svgShape, src string, x, y, width, height float64, fit string, opacity float64, blend string) svgLayer {
	clip := w.newID("clip")
	fmt.Fprintf(&w.defs, "<clipPath id=\"%s\">%s</clipPath>\n", clip, shape(""))
	return svgLayer{draw: func(out *svgText, _ string) {
		attrs := ""
		if opacity < 1 {
			attrs += fmt.Sprintf(` opacity="%g"`, opacity)
		}
		if blend != "" {
			attrs += fmt.Sprintf(` style="mix-blend-mode:%s"`, blend)
		}
		out.WriteString(`<image href="`)
		out.WriteString(icons.EscapeXML(src))
		fmt.Fprintf(out, `" x="%g" y="%g" width="%g" height="%g" preserveAspectRatio="%s" clip-path="url(#%s)"%s/>`,
			x, y, width, height, fit, clip, attrs)
	}}
}

func (w *svgWriter) text(e *ble.Expanded, r ble.Rect, fills []ble.Paint, t ble.Theme, opacity float64) {
	n, d := e.Node, w.src.Doc
	// Unfilled text draws in the editor's default ink, as the renderer does,
	// and a note's ink does not come from its fill.
	ink := render.Ink
	if n.Type == "note" {
		ink, fills = render.NoteInk, nil
		background, ok := render.EvalColor(d, n.Value("color"), t)
		if !ok {
			background = render.NotePaper
		}
		w.body.WriteString(w.noteShape(r)(fillAttrs(icons.CSSColor(background), opacity)))
	}
	run := render.LayoutText(d, e, r)
	shape, ok := outlinedText(run)
	if !ok {
		w.lose(lostFont)
		shape = liveText(run)
	}
	layers := w.fillLayers(fills, shape, r, t, opacity)
	if len(fills) == 0 {
		layers = []svgLayer{shapeLayer(shape, fillAttrs(icons.CSSColor(ink), opacity), "")}
	}
	w.draw(layers, "")
}

func (w *svgWriter) noteShape(r ble.Rect) svgShape {
	return func(attrs string) string {
		return fmt.Sprintf(`<rect x="%g" y="%g" width="%g" height="%g" rx="%g"%s/>`, r.X, r.Y, r.W, r.H, cornerWithin(r, render.NoteRadius), attrs)
	}
}

// outlinedText is run as the outlines of its glyphs; ok is false when a line
// has no font file to take them from.
func outlinedText(run render.TextRun) (svgShape, bool) {
	ok := true
	var rules []ble.Rect
	glyphs := render.SVGPathData(func(b render.PathBuilder) {
		for _, line := range run.Lines {
			if line.Text == "" {
				continue
			}
			placed, outlined := fonts.Outline(b, fonts.Text{
				Content: line.Text, Family: run.Family, Weight: run.Weight, Italic: run.Italic,
				Size: run.Size, LetterSpacing: run.LetterSpacing,
			}, line.X, line.Baseline)
			if !outlined {
				ok = false
				return
			}
			if run.Underline {
				rules = append(rules, ble.Rect{X: line.X, Y: line.Baseline + placed.UnderlineY, W: placed.Width, H: placed.UnderlineH})
			}
			if run.Strikethrough {
				rules = append(rules, ble.Rect{X: line.X, Y: line.Baseline + placed.StrikethroughY, W: placed.Width, H: placed.StrikeH})
			}
		}
	})
	if !ok {
		return nil, false
	}
	// Rules are a path of their own: in the glyphs', their winding could cut
	// holes where they cross.
	lines := render.SVGPathData(func(b render.PathBuilder) {
		for _, rule := range rules {
			render.RoundedRect(b, rule, [4]float64{})
		}
	})
	return func(attrs string) string {
		var out strings.Builder
		for _, data := range []string{glyphs, lines} {
			if data != "" {
				fmt.Fprintf(&out, `<path d="%s"%s/>`, data, attrs)
			}
		}
		return out.String()
	}, true
}

// liveText is run as SVG text, drawn with whatever fonts the viewer has.
func liveText(run render.TextRun) svgShape {
	family := run.Family
	if family == "" {
		family = "system-ui, sans-serif"
	}
	look := fmt.Sprintf(` font-family="%s" font-size="%g"`, icons.EscapeXML(family), run.Size)
	if run.Weight != 0 && run.Weight != 400 {
		look += fmt.Sprintf(` font-weight="%d"`, run.Weight)
	}
	if run.Italic {
		look += ` font-style="italic"`
	}
	if run.LetterSpacing != 0 {
		look += fmt.Sprintf(` letter-spacing="%g"`, run.LetterSpacing)
	}
	var decorations []string
	if run.Underline {
		decorations = append(decorations, "underline")
	}
	if run.Strikethrough {
		decorations = append(decorations, "line-through")
	}
	if len(decorations) > 0 {
		look += fmt.Sprintf(` text-decoration="%s"`, strings.Join(decorations, " "))
	}
	var lines strings.Builder
	for _, line := range run.Lines {
		fmt.Fprintf(&lines, `<tspan x="%s" y="%s">%s</tspan>`, fmtNum(line.X), fmtNum(line.Baseline), icons.EscapeXML(line.Text))
	}
	return func(attrs string) string {
		return fmt.Sprintf(`<text xml:space="preserve"%s%s>%s</text>`, look, attrs, lines.String())
	}
}

// icon draws an icon's shapes in its ink colour, or a dashed box for an icon
// that cannot be found.
func (w *svgWriter) icon(e *ble.Expanded, r ble.Rect, fills []ble.Paint, t ble.Theme, opacity float64) {
	n, d := e.Node, w.src.Doc
	library, name := render.IconName(d, n, t)
	ink, ok := topColor(fills)
	if !ok {
		ink = render.Ink
	}
	var drawing icons.Drawing
	found := false
	if ref, problem := icons.Resolve(library, name); problem == "" {
		drawing, found = ref.Drawing()
	}
	// The painter draws an icon in its one plain fill colour, or the default
	// ink.
	painted, plain := render.EvalColor(d, n.Value("fill"), t)
	if !plain {
		painted = render.Ink
	}
	if painted != ink {
		w.lose(lostIconFill)
	}
	if !found {
		fmt.Fprintf(&w.body, `<rect x="%g" y="%g" width="%g" height="%g" fill="none" stroke="%s" stroke-width="1.5" stroke-dasharray="4 3"%s/>`,
			r.X, r.Y, r.W, r.H, icons.CSSColor(ink), opacityAttr(opacity))
		return
	}
	look := ""
	if drawing.UsesCurrentColor {
		look = fmt.Sprintf(`color="%s"`, icons.CSSColor(ink))
	}
	if !drawing.PreserveColors {
		look = strings.TrimSpace(fmt.Sprintf(`fill="%s"`, icons.CSSColor(ink)) + " " + look)
	}
	fmt.Fprintf(&w.body, `<svg x="%g" y="%g" width="%g" height="%g" viewBox="%s" %s%s>%s</svg>`,
		r.X, r.Y, r.W, r.H, drawing.ViewBox, look, opacityAttr(opacity), w.assets.iconInner(drawing))
}

func opacityAttr(opacity float64) string {
	if opacity >= 1 {
		return ""
	}
	return fmt.Sprintf(` opacity="%g"`, opacity)
}
