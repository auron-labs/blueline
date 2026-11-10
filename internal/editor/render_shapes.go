package editor

// render_shapes.go: per-node-type paint implementations — text, notes,
// shape paths (ellipse arcs/rings, polygons, SVG geometry), icons,
// script and browser node placeholders.

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// fontFaceOf is the weight and slant a text node asks for.
func fontFaceOf(d *pen.Document, n *pen.Node, t pen.Theme) (weight int, italic bool) {
	weight = 400
	if w, ok := d.EvalStr(n, "fontWeight", t); ok {
		switch strings.ToLower(w) {
		case "bold":
			weight = 700
		default:
			if f, err := strconv.Atoi(w); err == nil {
				weight = f
			}
		}
	}
	if s, ok := d.EvalStr(n, "fontStyle", t); ok {
		italic = s == "italic" || s == "oblique"
	}
	return weight, italic
}

// textSpan converts a text node into a ui.Span honoring the schema's
// TextStyle fields.
func (st *drawState) textSpan(n *pen.Node, t pen.Theme, content string) ui.Span {
	fs, _ := st.d.EvalNum(n, "fontSize", t)
	if fs <= 0 {
		fs = 16
	}
	family, _ := st.d.EvalStr(n, "fontFamily", t)
	weight, italic := fontFaceOf(st.d, n, t)
	ls, _ := st.d.EvalNum(n, "letterSpacing", t)
	underline, _ := st.d.EvalBool(n, "underline", t)
	strike, _ := st.d.EvalBool(n, "strikethrough", t)
	c := ui.RGB(32, 36, 48) // default text ink
	if list := enabledFills(n); len(list) == 1 {
		if solid, ok := evalColor(st.d, list[0], t); ok {
			c = solid
		}
	}
	return ui.Span{
		Text: content, Font: family, Size: float32(fs), Weight: weight,
		Italic: italic, Color: c, Underline: underline,
		Strikethrough: strike, LetterSpacing: float32(ls),
	}
}

func defaultFill(n *pen.Node) any {
	v, _ := n.Props["fill"]
	return v
}

// enabledFills lists n's fills that paint, bottom first.
func enabledFills(n *pen.Node) []any {
	var out []any
	for _, f := range pen.FillList(n.Props["fill"]) {
		if pen.PaintEnabled(f) {
			out = append(out, f)
		}
	}
	return out
}

// inkIsPaint reports whether n's text needs its fills painted through the
// glyphs rather than a single colour.
func (st *drawState) inkIsPaint(n *pen.Node) bool {
	list := enabledFills(n)
	return len(list) > 1 || len(list) == 1 && pen.PaintType(list[0]) != pen.PaintColorType
}

// text paints a text node. A single solid fill is the glyphs' colour; any
// other fills are painted through the glyphs.
func (st *drawState) text(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32) {
	n := e.Node
	content, _ := st.d.EvalStr(n, "content", t)
	if st.greekText(p, e, box, t, opacity, content) {
		return
	}
	span := st.textSpan(n, t, content)
	span.Color = withAlpha(span.Color, opacity)
	pl := st.placeText(p, n, box, t, span)
	if st.inkIsPaint(n) {
		st.paintedText(p, e, box, t, opacity, span, pl)
		return
	}
	st.drawSpan(p, span, pl)
}

// textPlacement is where a text node's laid-out lines go, in document units.
// lines is set when the node has a lineHeight, with each line's top already
// inside its line box; otherwise the painter lays the lines out itself.
type textPlacement struct {
	x, y, w, h float64
	wrap       float32
	lines      []textLine
}

// measureSpan is the size span takes wrapped at wrap, in document units.
// lineHeight, a multiple of the font size, gives every line a box of that
// height with the glyphs centred in it; unset keeps the font's own line
// height and returns no lines.
func (st *drawState) measureSpan(p *ui.Painter, n *pen.Node, t pen.Theme, span ui.Span, wrap float32) (w, h float32, lines []textLine) {
	onSpanMetrics(p, span, func() { w, h = p.MeasureText(wrap, span) })
	lh, _ := st.d.EvalNum(n, "lineHeight", t)
	if lh <= 0 {
		return w, h, nil
	}
	box := float32(lh) * span.Size
	lines = wrappedLines(span, wrap)
	for i := range lines {
		lines[i].y = float32(i)*box + (box-lines[i].h)/2
	}
	return w, float32(len(lines)) * box, lines
}

// placeText lays the text out at document size, so that zooming moves and
// sizes it without wrapping it differently.
func (st *drawState) placeText(p *ui.Painter, n *pen.Node, box pen.Rect, t pen.Theme, span ui.Span) textPlacement {
	growth, _ := st.d.EvalStr(n, "textGrowth", t)
	align, _ := st.d.EvalStr(n, "textAlign", t)
	valign, _ := st.d.EvalStr(n, "textAlignVertical", t)
	var wrap float32
	if growth == "fixed-width" || growth == "fixed-width-height" {
		wrap = float32(box.W)
	}
	w, h, lines := st.measureSpan(p, n, t, span, wrap)
	dx := float32(0)
	switch align {
	case "center":
		dx = (float32(box.W) - w) / 2
	case "right":
		dx = float32(box.W) - w
	}
	dy := float32(0)
	switch valign {
	case "middle":
		dy = (float32(box.H) - h) / 2
	case "bottom":
		dy = float32(box.H) - h
	}
	return textPlacement{x: float64(dx) + box.X, y: float64(dy) + box.Y, w: float64(w), h: float64(h), wrap: wrap, lines: lines}
}

// onSpanMetrics runs fn with the painter's theme font set to span's. The
// painter gives every line at least the height and baseline of the theme font,
// so without this a span smaller than it, as all text is when zoomed out,
// sits below where its layout put it.
func onSpanMetrics(p *ui.Painter, span ui.Span, fn func()) {
	t := p.Theme()
	font, size := t.Font, t.FontSize
	if span.Font != "" {
		t.Font = span.Font
	}
	t.FontSize = span.Size
	fn()
	t.Font, t.FontSize = font, size
}

// richText paints span on lines of its own font's height.
func richText(p *ui.Painter, x, y, width float32, span ui.Span) {
	onSpanMetrics(p, span, func() { p.RichText(x, y, width, span) })
}

// drawSpan paints the placed text with the span's colour.
func (st *drawState) drawSpan(p *ui.Painter, span ui.Span, pl textPlacement) {
	lines := pl.lines
	if lines == nil {
		if !st.baked {
			richText(p, float32(pl.x), float32(pl.y), pl.wrap, span)
			return
		}
		// Text that fits one line needs no breaking.
		if natural, _ := p.MeasureText(0, span); pl.wrap == 0 || natural <= pl.wrap && !strings.Contains(span.Text, "\n") {
			scaled := span
			scaled.Size, scaled.LetterSpacing = st.px(float64(span.Size)), st.px(float64(span.LetterSpacing))
			richText(p, st.px(pl.x), st.px(pl.y), 0, scaled)
			return
		}
		lines = wrappedLines(span, pl.wrap)
	}
	scaled := span
	scaled.Size, scaled.LetterSpacing = st.px(float64(span.Size)), st.px(float64(span.LetterSpacing))
	for _, line := range lines {
		scaled.Text = line.text
		richText(p, st.px(pl.x), st.px(pl.y+float64(line.y)), 0, scaled)
	}
}

// textLine is one line of wrapped text, its top below the text's top and
// its height.
type textLine struct {
	text string
	y, h float32
}

// wrappedLines breaks span at width as the painter lays it out at its own
// size, so a zoomed paint keeps the lines of the document.
func wrappedLines(span ui.Span, width float32) []textLine {
	layout := ui.ShapeRichText([]ui.Span{span}, ui.Font{Family: span.Font, Size: span.Size, Weight: span.Weight, Italic: span.Italic}, width)
	units := utf16.Encode([]rune(span.Text))
	lines := layout.Lines()
	out := make([]textLine, 0, len(lines))
	for _, l := range lines {
		start, end := min(l.Start, len(units)), min(l.End, len(units))
		out = append(out, textLine{text: strings.TrimRight(string(utf16.Decode(units[start:end])), " \t"), y: l.Rect.Y, h: l.Rect.H})
	}
	return out
}

// greekFontPixels is the font size in device pixels below which glyphs are
// unreadable and a viewport paint draws text as bars. Shaping and uploading
// thousands of such runs is the bulk of a zoomed-out frame.
const greekFontPixels = 3.5

// greekText paints e's lines as bars when its text is too small to read, and
// reports whether it did.
func (st *drawState) greekText(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32, content string) bool {
	if st.visible == nil {
		return false
	}
	fs, _ := st.d.EvalNum(e.Node, "fontSize", t)
	if fs <= 0 {
		fs = 16
	}
	if fs*st.zoom >= greekFontPixels {
		return false
	}
	c, ok := evalColor(st.d, defaultFill(e.Node), t)
	if !ok {
		c = ui.RGB(32, 36, 48)
	}
	c = withAlpha(c, opacity*0.45)
	pitch := fs * 1.3
	if lh, _ := st.d.EvalNum(e.Node, "lineHeight", t); lh > 0 {
		pitch = fs * lh
	}
	lines := max(1, int(math.Round(box.H/pitch)))
	width := min(box.W, float64(utf8.RuneCountInString(content))*fs*0.5/float64(lines))
	align, _ := st.d.EvalStr(e.Node, "textAlign", t)
	k := float64(st.px(1))
	x := box.X
	switch align {
	case "center":
		x += (box.W - width) / 2
	case "right":
		x += box.W - width
	}
	step := box.H / float64(lines)
	bar, ink := st.crispLine(float32(fs * 0.55 * k))
	c = withAlpha(c, ink)
	for i := range lines {
		y := st.edge(float32((box.Y + float64(i)*step + (step-fs*0.55)/2) * k))
		p.Fill(ui.Rect{X: float32(x * k), Y: y, W: float32(width * k), H: bar}, c, 0)
	}
	return true
}

// note paints a sticky note: colored card + content text.
func (st *drawState) note(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32) {
	n := e.Node
	c, ok := evalColor(st.d, firstNonNil(n.Props["color"], "#FEE484"), t)
	if !ok {
		c = ui.RGB(254, 228, 132)
	}
	r := boxRect(box)
	p.Fill(r, withAlpha(c, opacity), st.px(4))
	content, _ := st.d.EvalStr(n, "content", t)
	ink := ui.RGB(60, 50, 10)
	richText(p, r.X+st.px(8), r.Y+st.px(8), r.W-st.px(16), ui.Span{Text: content, Size: st.px(13), Color: withAlpha(ink, opacity)})
}

// pathBuilder is the part of path construction that the painter's ui.Path and
// the boolean-operation paths share, so one function describes each shape for
// both.
type pathBuilder interface {
	MoveTo(x, y float64)
	LineTo(x, y float64)
	QuadTo(cx, cy, x, y float64)
	CubeTo(c1x, c1y, c2x, c2y, x, y float64)
	Close()
}

// uiBuilder adapts a ui.Path to pathBuilder.
type uiBuilder struct{ p *ui.Path }

func (b uiBuilder) MoveTo(x, y float64) { b.p.MoveTo(float32(x), float32(y)) }
func (b uiBuilder) LineTo(x, y float64) { b.p.LineTo(float32(x), float32(y)) }
func (b uiBuilder) QuadTo(cx, cy, x, y float64) {
	b.p.QuadTo(float32(cx), float32(cy), float32(x), float32(y))
}
func (b uiBuilder) CubeTo(c1x, c1y, c2x, c2y, x, y float64) {
	b.p.CubeTo(float32(c1x), float32(c1y), float32(c2x), float32(c2y), float32(x), float32(y))
}
func (b uiBuilder) Close() { b.p.Close() }

// kappa is the cubic control distance, relative to the radius, that
// approximates a quarter circle.
const kappa = 0.5522847498307936

// fullEllipseTo draws the plain ellipse inscribed in the box.
func fullEllipseTo(b pathBuilder, x, y, w, h float64) {
	cx, cy := x+w/2, y+h/2
	rx, ry := w/2, h/2
	b.MoveTo(cx+rx, cy)
	b.CubeTo(cx+rx, cy-ry*kappa, cx+rx*kappa, cy-ry, cx, cy-ry)
	b.CubeTo(cx-rx*kappa, cy-ry, cx-rx, cy-ry*kappa, cx-rx, cy)
	b.CubeTo(cx-rx, cy+ry*kappa, cx-rx*kappa, cy+ry, cx, cy+ry)
	b.CubeTo(cx+rx*kappa, cy+ry, cx+rx, cy+ry*kappa, cx+rx, cy)
	b.Close()
}

// ellipseShapeTo draws an ellipse node's silhouette: the full ellipse, or a
// ring-sector or pie when it has an inner radius or a partial sweep.
func ellipseShapeTo(b pathBuilder, x, y, w, h, inner, start, sweep float64) {
	if sweep == 0 {
		sweep = 360
	}
	if inner <= 0 && math.Abs(sweep) >= 360 {
		fullEllipseTo(b, x, y, w, h)
		return
	}
	ellipseSectorTo(b, x, y, w, h, inner, start, sweep)
}

// ellipseFull returns the plain full-ellipse path for a rect.
func ellipseFull(r ui.Rect) *ui.Path {
	path := &ui.Path{}
	fullEllipseTo(uiBuilder{path}, float64(r.X), float64(r.Y), float64(r.W), float64(r.H))
	return path
}

// ellipsePath builds a ring-sector or pie path.
func ellipsePath(x, y, w, h, inner, start, sweep float32) *ui.Path {
	path := &ui.Path{}
	ellipseSectorTo(uiBuilder{path}, float64(x), float64(y), float64(w), float64(h), float64(inner), float64(start), float64(sweep))
	return path
}

// ellipseSectorTo draws a ring-sector or pie (angles CCW from right,
// matching the schema: positive sweep = CCW; screen y is down so CCW
// maps to decreasing angle in our y-down space — handled by negating
// the angle when sampling).
func ellipseSectorTo(path pathBuilder, x, y, w, h, inner, start, sweep float64) {
	cx, cy := x+w/2, y+h/2
	rx, ry := w/2, h/2
	steps := int(math.Ceil(math.Abs(sweep) / 45))
	if steps < 1 {
		steps = 1
	}
	seg := sweep / float64(steps)
	pt := func(a, rxx, ryy float64) (float64, float64) {
		rad := -a * math.Pi / 180 // CCW in y-up = negative in y-down
		return cx + rxx*math.Cos(rad), cy + ryy*math.Sin(rad)
	}
	cubic := func(a0, a1, rxx, ryy float64) (c1x, c1y, c2x, c2y, px, py float64) {
		r0 := -a0 * math.Pi / 180
		r1 := -a1 * math.Pi / 180
		da := r1 - r0
		k := 4.0 / 3.0 * math.Tan(da/4)
		p0x := cx + rxx*math.Cos(r0)
		p0y := cy + ryy*math.Sin(r0)
		px, py = cx+rxx*math.Cos(r1), cy+ryy*math.Sin(r1)
		c1x = p0x - rxx*k*math.Sin(r0)
		c1y = p0y + ryy*k*math.Cos(r0)
		c2x = px + rxx*k*math.Sin(r1)
		c2y = py - ryy*k*math.Cos(r1)
		return
	}
	for i := 0; i <= steps; i++ {
		a := start + float64(i)*seg
		px, py := pt(a, rx, ry)
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			a0 := start + float64(i-1)*seg
			c1x, c1y, c2x, c2y, px, py := cubic(a0, a, rx, ry)
			path.CubeTo(c1x, c1y, c2x, c2y, px, py)
		}
	}
	if inner > 0 {
		irx, iry := rx*inner, ry*inner
		for i := steps; i >= 0; i-- {
			a := start + float64(i)*seg
			px, py := pt(a, irx, iry)
			if i == steps {
				path.LineTo(px, py)
			} else {
				a0 := start + float64(i+1)*seg
				c1x, c1y, c2x, c2y, px, py := cubic(a0, a, irx, iry)
				path.CubeTo(c1x, c1y, c2x, c2y, px, py)
			}
		}
	} else if math.Abs(sweep) < 360 {
		path.LineTo(cx, cy)
	}
	path.Close()
}

// polygonPath builds a regular polygon of n sides inside r.
func polygonPath(r ui.Rect, sides int) *ui.Path {
	path := &ui.Path{}
	polygonTo(uiBuilder{path}, float64(r.X), float64(r.Y), float64(r.W), float64(r.H), sides)
	return path
}

// polygonTo draws a regular polygon of the given sides (at least 3) with a
// vertex at the top, inscribed in the box.
func polygonTo(path pathBuilder, x, y, w, h float64, sides int) {
	if sides < 3 {
		sides = 3
	}
	cx, cy := x+w/2, y+h/2
	rx, ry := w/2, h/2
	for i := 0; i < sides; i++ {
		a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(sides)
		px, py := cx+rx*math.Cos(a), cy+ry*math.Sin(a)
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			path.LineTo(px, py)
		}
	}
	path.Close()
}

// roundedRectTo draws a rectangle whose corners (top-left, top-right,
// bottom-right, bottom-left) have the given radii, reduced where
// neighbouring radii would overlap.
func roundedRectTo(b pathBuilder, x, y, w, h float64, radii [4]float64) {
	f := 1.0
	for _, side := range [][3]float64{
		{w, radii[0], radii[1]}, {h, radii[1], radii[2]}, {w, radii[2], radii[3]}, {h, radii[3], radii[0]},
	} {
		if sum := side[1] + side[2]; sum > side[0] && sum > 0 {
			f = math.Min(f, side[0]/sum)
		}
	}
	tl, tr, br, bl := radii[0]*f, radii[1]*f, radii[2]*f, radii[3]*f
	b.MoveTo(x+tl, y)
	b.LineTo(x+w-tr, y)
	b.CubeTo(x+w-tr*(1-kappa), y, x+w, y+tr*(1-kappa), x+w, y+tr)
	b.LineTo(x+w, y+h-br)
	b.CubeTo(x+w, y+h-br*(1-kappa), x+w-br*(1-kappa), y+h, x+w-br, y+h)
	b.LineTo(x+bl, y+h)
	b.CubeTo(x+bl*(1-kappa), y+h, x, y+h-bl*(1-kappa), x, y+h-bl)
	b.LineTo(x, y+tl)
	b.CubeTo(x, y+tl*(1-kappa), x+tl*(1-kappa), y, x+tl, y)
	b.Close()
}

// nodeGeometry parses the node's SVG path data with the viewBox that maps
// it onto the node's box (the geometry's bounds when none is set).
func nodeGeometry(d *pen.Document, n *pen.Node, t pen.Theme) (*geoPath, rect4, error) {
	geom, _ := d.EvalStr(n, "geometry", t)
	if geom == "" {
		return nil, rect4{}, errors.New("no geometry")
	}
	sp, err := parseSVGPath(geom)
	if err != nil {
		return nil, rect4{}, err
	}
	vb := sp.bounds
	if v, ok := n.Props["viewBox"]; ok {
		if list, ok := v.([]any); ok && len(list) == 4 {
			vx, _ := pen.Number(list[0])
			vy, _ := pen.Number(list[1])
			vw, _ := pen.Number(list[2])
			vh, _ := pen.Number(list[3])
			vb = rect4{float32(vx), float32(vy), float32(vw), float32(vh)}
		}
	}
	return sp, vb, nil
}

// scaleOf is the factor that maps a viewBox of size vw by vh onto w by h.
func scaleOf(vw, vh, w, h float32) (sx, sy float32) {
	sx, sy = 1, 1
	if vw > 0 {
		sx = w / vw
	}
	if vh > 0 {
		sy = h / vh
	}
	return sx, sy
}

// svgGeometry parses the node's SVG path data and maps it onto r via
// the node's viewBox (or the geometry's tight bounds).
func (st *drawState) svgGeometry(n *pen.Node, r ui.Rect, t pen.Theme) *ui.Path {
	sp, vb, err := nodeGeometry(st.d, n, t)
	if err != nil {
		return nil
	}
	sx, sy := scaleOf(vb.w, vb.h, r.W, r.H)
	sp.cap, sp.join = st.capJoin(n, t)
	return sp.Path(r.X-vb.x*sx, r.Y-vb.y*sy, sx, sy)
}

// icon draws the bundled icon, else a dashed box with a question mark
// that check_design and the inspector explain.
func (st *drawState) icon(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32) {
	n := e.Node
	name, _ := st.d.EvalStr(n, "icon", t)
	library, _ := st.d.EvalStr(n, "library", t)
	weight, _ := st.d.EvalNum(n, "weight", t)
	r := boxRect(box)
	c, ok := evalColor(st.d, defaultFill(n), t)
	if !ok {
		c = ui.RGB(32, 36, 48)
	}
	c = withAlpha(c, opacity)
	if svg, problem := lookupIcon(library, name, weight); problem == "" {
		p.Icon(svg, r, c)
		return
	}
	p.StrokeDashed(r, c, maxf(st.px(2), r.W/12), st.px(1.5))
	span := ui.Span{Text: "?", Size: r.H / 2, Color: c}
	w, _ := p.MeasureText(0, span)
	richText(p, r.X+(r.W-w)/2, r.Y+r.H/4, r.W, span)
}

// scriptPlaceholder marks a script node's region when it produced no
// children; run errors are lettered on the node (SCRIPT-02).
func (st *drawState) scriptPlaceholder(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32) {
	r := boxRect(box)
	p.StrokeDashed(r, ui.RGBA(90, 140, 240, 0.5490), st.px(4), st.px(1))
	msg := "ƒ script"
	if e.ScriptError != nil {
		msg = "ƒ " + e.ScriptError.Error()
		if len(msg) > 60 {
			msg = msg[:60] + "…"
		}
	}
	p.Text(r.X+st.px(4), r.Y+st.px(4), msg, st.px(11), ui.RGBA(90, 140, 240, 1).Alpha(opacity))
}

// browserNode draws a framed placeholder with the node's URL.
func (st *drawState) browserNode(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32) {
	r := boxRect(box)
	p.Fill(r, ui.RGBA(240, 242, 248, 1.0000), st.px(8))
	url, _ := st.d.EvalStr(e.Node, "url", t)
	bar := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: st.px(28)}
	p.Fill(bar, ui.RGBA(226, 230, 240, 1.0000), st.px(8))
	if url != "" {
		richText(p, r.X+st.px(10), r.Y+st.px(7), r.W-st.px(20), ui.Span{Text: url, Size: st.px(12), Color: ui.RGB(70, 74, 90)})
	}
	richText(p, r.X+st.px(16), r.Y+st.px(48), r.W-st.px(32), ui.Span{Text: "Browser node", Size: st.px(15), Weight: 600, Color: ui.RGB(70, 74, 90)})
	richText(p, r.X+st.px(16), r.Y+st.px(72), r.W-st.px(32), ui.Span{Text: "Live page embedding requires a web runtime host.", Size: st.px(12), Color: ui.RGB(120, 124, 140)})
}
