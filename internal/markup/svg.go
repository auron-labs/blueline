package markup

// svg.go: the SVG export. Each layer becomes one shape per fill paint,
// bottom first. Solid colours and linear and radial gradients paint the shape
// itself; images and mesh gradients are embedded and clipped to it. Angular
// gradients, which SVG has no form for, paint their first stop's colour, and
// shader paints draw nothing, as in the HTML export.

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"blueline/internal/render"
	"blueline/internal/rgba"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/style"
)

// svgWriter accumulates an SVG document: the shapes in order, and the
// gradients and clip paths they reference.
type svgWriter struct {
	src    Source
	html   *htmlBuilder // resolves image and mesh sources as the HTML export does
	body   strings.Builder
	defs   strings.Builder
	nextID int
}

// svgLayer is one thing a node draws. A shape layer paints the node's own
// outline and can carry the node's stroke; others are images.
type svgLayer struct {
	shape bool
	draw  func(opacity float64, stroke string) string
}

// SVG renders src as a standalone SVG document: every selected layer (all
// top-level layers when the selection is empty) becomes a positioned group.
func SVG(src Source) string {
	w := &svgWriter{src: src, html: &htmlBuilder{doc: src.Doc, layout: src.Layout, assets: newHTMLAssets(true)}}
	var emit func(list []*ble.Expanded)
	emit = func(list []*ble.Expanded) {
		for _, e := range list {
			r, ok := src.Layout.Boxes[e]
			if !ok {
				continue
			}
			if en, ok := src.Doc.EvalBool(e.Node, "enabled", src.Doc.ThemeAt(e)); ok && !en {
				continue
			}
			w.node(e, r)
			emit(e.Children)
		}
	}
	emit(src.Roots)

	var out strings.Builder
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="%g %g %g %g" width="%g" height="%g">`,
		src.Box.X, src.Box.Y, src.Box.W, src.Box.H, src.Box.W, src.Box.H)
	out.WriteByte('\n')
	if w.defs.Len() > 0 {
		out.WriteString("<defs>\n" + w.defs.String() + "</defs>\n")
	}
	out.WriteString(w.body.String())
	out.WriteString("</svg>\n")
	return out.String()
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

func (w *svgWriter) node(e *ble.Expanded, r ble.Rect) {
	n, d := e.Node, w.src.Doc
	t := d.ThemeAt(e)
	fills := ble.ResolvePaints(nil, d, n.Value("fill"), t)
	strokes := ble.ResolvePaints(nil, d, n.Value("stroke"), t)
	stroke := ""
	if c, ok := topColor(strokes); ok {
		stroke = fmt.Sprintf(` stroke="%s" stroke-width="%g"`, svgColor(c), d.StrokeWidth(n, t))
	}
	opacity := 1.0
	if o, ok := d.EvalNum(n, "opacity", t); ok && o < 1 {
		opacity = o
	}

	switch n.Type {
	case "text", "note":
		w.text(e, r, fills, t, opacity)
		return
	case "icon":
		w.icon(e, r, fills, t, opacity)
		return
	}

	shape := w.shapeOf(e, r, t)
	var layers []svgLayer
	for _, p := range fills {
		if l, ok := w.layer(p, shape, r, t); ok {
			layers = append(layers, l)
		}
	}
	if len(layers) == 0 {
		layers = []svgLayer{shapeLayer(shape, ` fill="none"`, "")}
	}
	if len(layers) == 1 && layers[0].shape {
		w.body.WriteString(layers[0].draw(opacity, stroke))
		return
	}
	if stroke != "" {
		layers = append(layers, shapeLayer(shape, ` fill="none"`, ""))
	}
	// Layers composite as a group, so the node's opacity applies to the group.
	layerOpacity := opacity
	if opacity < 1 {
		fmt.Fprintf(&w.body, "<g opacity=\"%g\">", opacity)
		layerOpacity = 1
	}
	for i, l := range layers {
		layerStroke := ""
		if i == len(layers)-1 {
			layerStroke = stroke
		}
		w.body.WriteString(l.draw(layerOpacity, layerStroke))
	}
	if opacity < 1 {
		w.body.WriteString("</g>")
	}
}

// shapeOf returns a function writing the node's outline element with the
// given attributes.
func (w *svgWriter) shapeOf(e *ble.Expanded, r ble.Rect, t ble.Theme) func(attrs string) string {
	n, d := e.Node, w.src.Doc
	switch n.Type {
	case "ellipse":
		return func(attrs string) string {
			return fmt.Sprintf(`<ellipse cx="%g" cy="%g" rx="%g" ry="%g"%s/>`, r.X+r.W/2, r.Y+r.H/2, r.W/2, r.H/2, attrs)
		}
	case "path":
		geom, ok := d.EvalStr(n, "geometry", t)
		if !ok {
			return func(string) string { return "" }
		}
		g, err := render.ParseSVGPath(geom)
		if err != nil {
			return func(string) string { return "" }
		}
		vb := g.Bounds
		sx, sy := float64(1), float64(1)
		if vb.W > 0 {
			sx = r.W / float64(vb.W)
		}
		if vb.H > 0 {
			sy = r.H / float64(vb.H)
		}
		return func(attrs string) string {
			return fmt.Sprintf(`<path d="%s"%s transform="translate(%g %g) scale(%g %g)"/>`,
				geom, attrs, r.X-float64(vb.X)*sx, r.Y-float64(vb.Y)*sy, sx, sy)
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
	_, radii, _ := d.CornerRadii(n, t)
	if radii != [4]float64{radii[0], radii[0], radii[0], radii[0]} {
		var path pathData
		render.RoundedRect(&path, r, radii)
		return func(attrs string) string {
			return fmt.Sprintf(`<path d="%s"%s/>`, path.String(), attrs)
		}
	}
	rad := radii[0]
	return func(attrs string) string {
		return fmt.Sprintf(`<rect x="%g" y="%g" width="%g" height="%g" rx="%g"%s/>`, r.X, r.Y, r.W, r.H, rad, attrs)
	}
}

func shapeLayer(shape func(string) string, fill, blend string) svgLayer {
	return svgLayer{shape: true, draw: func(opacity float64, stroke string) string {
		attrs := fill + stroke
		if opacity < 1 {
			attrs += fmt.Sprintf(` opacity="%g"`, opacity)
		}
		if blend != "" {
			attrs += fmt.Sprintf(` style="mix-blend-mode:%s"`, blend)
		}
		return shape(attrs)
	}}
}

// layer turns a paint into what draws it; ok is false for a paint SVG has no
// form for.
func (w *svgWriter) layer(p ble.Paint, shape func(string) string, r ble.Rect, t ble.Theme) (svgLayer, bool) {
	blend := cssBlendModes[p.Blend]
	switch p.Kind {
	case ble.SolidPaint:
		if !p.HasColor {
			return svgLayer{}, false
		}
		fill := fmt.Sprintf(` fill="%s"`, svgColor(render.UIColor(p.Color)))
		if p.Opacity < 1 {
			fill += fmt.Sprintf(` fill-opacity="%g"`, p.Opacity)
		}
		return shapeLayer(shape, fill, blend), true
	case ble.GradientPaint:
		if len(p.Stops) == 0 {
			return svgLayer{}, false
		}
		if p.Gradient.Type == "angular" {
			fill := fmt.Sprintf(` fill="%s"`, svgColor(render.UIColor(p.Stops[0].Color)))
			return shapeLayer(shape, fill, blend), true
		}
		return shapeLayer(shape, fmt.Sprintf(` fill="url(#%s)"`, w.gradient(p, r)), blend), true
	case ble.ImagePaint:
		return w.imageLayer(p, shape, r, t, blend), true
	case ble.MeshPaint:
		src, ok := w.html.meshSource(p.Object(), t)
		if !ok {
			return svgLayer{}, false
		}
		return w.embeddedImage(shape, src, r.X, r.Y, r.W, r.H, "none", p.Opacity, blend), true
	case ble.ShaderPaint:
		// shader paints have no SVG form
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
func (w *svgWriter) imageLayer(p ble.Paint, shape func(string) string, r ble.Rect, t ble.Theme, blend string) svgLayer {
	paint := p.Object()
	src, iw, ih, err := w.html.imageSource(paint["url"], t)
	if err != nil {
		return shapeLayer(shape, fmt.Sprintf(` fill="%s"`, svgColor(style.RGBA(160, 160, 170, 0.2353))), blend)
	}
	mode, _ := paint["mode"].(string)
	crop := ble.ReadCrop(paint["transform"])
	if crop == ble.IdentityAffine || iw == 0 || ih == 0 {
		fit := map[string]string{"contain": "xMidYMid meet", "stretch": "none"}[mode]
		return w.embeddedImage(shape, src, r.X, r.Y, r.W, r.H, orDefault(fit, "xMidYMid slice"), p.Opacity, blend)
	}
	placed := ble.ImageRect(mode, float64(iw), float64(ih), r.W, r.H, crop)
	return w.embeddedImage(shape, src, r.X+placed.X, r.Y+placed.Y, placed.W, placed.H, "none", p.Opacity, blend)
}

// embeddedImage is an image placed at x, y and clipped to the node's outline.
func (w *svgWriter) embeddedImage(shape func(string) string, src string, x, y, width, height float64, fit string, paintOpacity float64, blend string) svgLayer {
	clip := w.newID("clip")
	fmt.Fprintf(&w.defs, "<clipPath id=\"%s\">%s</clipPath>\n", clip, shape(""))
	return svgLayer{draw: func(opacity float64, _ string) string {
		attrs := ""
		if o := paintOpacity * opacity; o < 1 {
			attrs += fmt.Sprintf(` opacity="%g"`, o)
		}
		if blend != "" {
			attrs += fmt.Sprintf(` style="mix-blend-mode:%s"`, blend)
		}
		return fmt.Sprintf(`<image href="%s" x="%g" y="%g" width="%g" height="%g" preserveAspectRatio="%s" clip-path="url(#%s)"%s/>`,
			xmlEscape(src), x, y, width, height, fit, clip, attrs)
	}}
}

func (w *svgWriter) text(e *ble.Expanded, r ble.Rect, fills []ble.Paint, t ble.Theme, opacity float64) {
	n, d := e.Node, w.src.Doc
	// Unfilled text draws in the editor's default ink, as the renderer does.
	ink := style.RGB(32, 36, 48)
	if n.Type == "note" {
		ink = style.RGB(60, 50, 10)
	}
	if c, ok := topColor(fills); ok {
		ink = c
	}
	fill := svgColor(ink)
	content, _ := d.EvalStr(n, "content", t)
	fs, _ := d.EvalNum(n, "fontSize", t)
	if fs <= 0 {
		fs = ble.DefaultFontSize
	}
	if n.Type == "note" {
		background := "#FEE484"
		if c, ok := render.EvalColor(d, n.Value("color"), t); ok {
			background = svgColor(c)
		}
		fmt.Fprintf(&w.body, `<rect x="%g" y="%g" width="%g" height="%g" rx="4" fill="%s"/>`, r.X, r.Y, r.W, r.H, background)
	}
	fmt.Fprintf(&w.body, `<text x="%g" y="%g" font-size="%g" fill="%s"%s>%s</text>`,
		r.X, r.Y+fs*0.85, fs, fill, opacityAttr(opacity), xmlEscape(content))
}

// icon draws an icon's shapes in its ink colour, or a dashed box for an icon
// that cannot be found.
func (w *svgWriter) icon(e *ble.Expanded, r ble.Rect, fills []ble.Paint, t ble.Theme, opacity float64) {
	n, d := e.Node, w.src.Doc
	name, _ := d.EvalStr(n, "icon", t)
	library, _ := d.EvalStr(n, "library", t)
	ink, ok := topColor(fills)
	if !ok {
		ink = style.RGB(32, 36, 48)
	}
	var drawing icons.Drawing
	found := false
	if ref, problem := icons.Resolve(library, name); problem == "" {
		drawing, found = ref.Drawing()
	}
	if !found {
		fmt.Fprintf(&w.body, `<rect x="%g" y="%g" width="%g" height="%g" fill="none" stroke="%s" stroke-width="1.5" stroke-dasharray="4 3"%s/>`,
			r.X, r.Y, r.W, r.H, svgColor(ink), opacityAttr(opacity))
		return
	}
	look := ""
	if drawing.UsesCurrentColor {
		look = fmt.Sprintf(`color="%s"`, svgColor(ink))
	}
	if !drawing.PreserveColors {
		look = strings.TrimSpace(fmt.Sprintf(`fill="%s"`, svgColor(ink)) + " " + look)
	}
	fmt.Fprintf(&w.body, `<svg x="%g" y="%g" width="%g" height="%g" viewBox="%s" %s%s>%s</svg>`,
		r.X, r.Y, r.W, r.H, drawing.ViewBox, look, opacityAttr(opacity), w.html.iconInner(drawing))
}

func opacityAttr(opacity float64) string {
	if opacity >= 1 {
		return ""
	}
	return fmt.Sprintf(` opacity="%g"`, opacity)
}

func svgColor(c style.Color) string {
	if c.A < 255 {
		return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", c.R, c.G, c.B, float64(c.A)/255)
	}
	return rgba.Color{R: c.R, G: c.G, B: c.B, A: 255}.Hex()
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

type pathData struct{ strings.Builder }

func (p *pathData) MoveTo(x, y float64) { fmt.Fprintf(p, "M%g %g", x, y) }
func (p *pathData) LineTo(x, y float64) { fmt.Fprintf(p, "L%g %g", x, y) }
func (p *pathData) QuadTo(cx, cy, x, y float64) {
	fmt.Fprintf(p, "Q%g %g %g %g", cx, cy, x, y)
}

func (p *pathData) CubeTo(c1x, c1y, c2x, c2y, x, y float64) {
	fmt.Fprintf(p, "C%g %g %g %g %g %g", c1x, c1y, c2x, c2y, x, y)
}
func (p *pathData) Close() { _, _ = p.WriteString("Z") }
