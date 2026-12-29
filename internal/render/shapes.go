package render

// shapes.go: per-node-type paint implementations — text, notes,
// shape paths (ellipse arcs/rings, polygons, SVG geometry), icons,
// script and browser node placeholders.

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"blueline/internal/icons"
	"blueline/internal/textfmt"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	mygostyle "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func (st *drawState) textSpan(n *ble.Node, t ble.Theme, content string) ui.Span {
	fs := st.d.FontSize(n, t)
	family, _ := st.d.EvalStr(n, "fontFamily", t)
	weight, italic := st.d.FontFace(n, t)
	ls, _ := st.d.EvalNum(n, "letterSpacing", t)
	underline, _ := st.d.EvalBool(n, "underline", t)
	strike, _ := st.d.EvalBool(n, "strikethrough", t)
	c := Ink
	if list := enabledFills(n); len(list) == 1 {
		if solid, ok := EvalColor(st.d, list[0], t); ok {
			c = solid
		}
	}
	return ui.Span{
		Text: content, Style: mygostyle.Of(mygostyle.Font(fonts.Stack(family)), mygostyle.FontSize(float32(fs)), mygostyle.FontWeight(mygostyle.Weight(weight)),
			mygostyle.Italic(italic), mygostyle.TextColor(c), mygostyle.Underline(underline),
			mygostyle.Strikethrough(strike), mygostyle.LetterSpacing(float32(ls))),
	}
}

func defaultFill(n *ble.Node) any {
	v, _ := n.Get("fill")
	return v
}

func enabledFills(n *ble.Node) []any {
	var out []any
	for _, f := range ble.FillList(n.Value("fill")) {
		if ble.PaintEnabled(f) {
			out = append(out, f)
		}
	}
	return out
}

// inkIsPaint reports whether n's text needs its fills painted through the
// glyphs rather than a single colour.
func (st *drawState) inkIsPaint(n *ble.Node) bool {
	list := enabledFills(n)
	return len(list) > 1 || len(list) == 1 && ble.PaintType(list[0]) != ble.PaintColorType
}

// text paints a text node. A single solid fill is the glyphs' colour; any
// other fills are painted through the glyphs.
func (st *drawState) text(p *ui.Painter, e *ble.Expanded, box ble.Rect, s *nodeStyle, opacity float32) {
	n, t := e.Node, s.theme
	if st.greekText(p, s, box, opacity) {
		return
	}
	st.textStyle(e, s)
	span := s.span
	span.Style = mygostyle.Of(span.Style, mygostyle.TextColor(WithAlpha(mygostyle.Resolve(span.Style).TextColor(), opacity)))
	pl := st.placeText(n, box, t, span)
	if s.inkPaint {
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
func (st *drawState) measureSpan(n *ble.Node, t ble.Theme, span ui.Span, wrap float32) (w, h float32, lines []textLine) {
	w, h = MeasureSpan(span, wrap)
	lh, _ := st.d.EvalNum(n, "lineHeight", t)
	if lh <= 0 {
		return w, h, nil
	}
	box := float32(lh) * mygostyle.Resolve(span.Style).FontSize()
	lines = append([]textLine(nil), cachedWrappedLines(span, wrap)...)
	for i := range lines {
		lines[i].y = float32(i)*box + (box-lines[i].h)/2
	}
	return w, float32(len(lines)) * box, lines
}

// placeText lays the text out at document size, so that zooming moves and
// sizes it without wrapping it differently.
func (st *drawState) placeText(n *ble.Node, box ble.Rect, t ble.Theme, span ui.Span) textPlacement {
	growth, _ := st.d.EvalStr(n, "textGrowth", t)
	align, _ := st.d.EvalStr(n, "textAlign", t)
	valign, _ := st.d.EvalStr(n, "textAlignVertical", t)
	var wrap float32
	if ble.TextWraps(growth) {
		wrap = float32(box.W)
	}
	w, h, lines := st.measureSpan(n, t, span, wrap)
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

// TextRun is the text of a text or note layer as it is painted: its type
// style and its wrapped, aligned lines.
type TextRun struct {
	// Family is the family list drawn with; empty is the system's font.
	Family        string
	Size          float64
	LetterSpacing float64
	Weight        int
	Italic        bool
	Underline     bool
	Strikethrough bool
	Lines         []TextRunLine
}

// TextRunLine is one line: its left edge and baseline in document units.
type TextRunLine struct {
	Text        string
	X, Baseline float64
}

// LayoutText is the text of e in box as the painter places it.
func LayoutText(d *ble.Document, e *ble.Expanded, box ble.Rect) TextRun {
	st := &drawState{d: d}
	n, t := e.Node, d.ThemeAt(e)
	content, _ := d.EvalStr(n, "content", t)
	var span ui.Span
	var pl textPlacement
	if n.Type == "note" {
		span = noteSpan(content, NoteInk)
		pl = textPlacement{x: box.X + NotePadding, y: box.Y + NotePadding, wrap: float32(box.W - 2*NotePadding)}
	} else {
		span = st.textSpan(n, t, content)
		pl = st.placeText(n, box, t, span)
	}
	lines := pl.lines
	if lines == nil {
		lines = cachedWrappedLines(span, pl.wrap)
	}
	look := mygostyle.Resolve(span.Style)
	run := TextRun{
		Family: look.Font(), Size: float64(look.FontSize()), LetterSpacing: float64(look.LetterSpacing()),
		Weight: int(look.FontWeight()), Italic: look.Italic(),
	}
	if n.Type == "text" {
		run.Underline, _ = d.EvalBool(n, "underline", t)
		run.Strikethrough, _ = d.EvalBool(n, "strikethrough", t)
	}
	for _, line := range lines {
		span.Text = line.text
		x, baseline := pl.x, pl.y+float64(line.y)
		if shaped := ui.ShapeRichText([]ui.Span{span}, span.Style, 0).Lines; len(shaped) > 0 {
			x += float64(shaped[0].X)
			baseline += float64(shaped[0].Baseline)
		}
		run.Lines = append(run.Lines, TextRunLine{Text: line.text, X: x, Baseline: baseline})
	}
	return run
}

// onSpanMetrics runs fn with the painter's theme font set to span's. The
// painter gives every line at least the height and baseline of the theme font,
// so without this a span smaller than it, as all text is when zoomed out,
// sits below where its layout put it.
func onSpanMetrics(p *ui.Painter, span ui.Span, fn func()) {
	t := p.Theme()
	font, size := t.Font, t.FontSize
	defer func() { t.Font, t.FontSize = font, size }()
	look := mygostyle.Resolve(span.Style)
	if look.Font() != "" {
		t.Font = look.Font()
	}
	t.FontSize = look.FontSize()
	fn()
}

// RichText draws span at (x, y) wrapped to width, with the painter's span
// metrics applied.
func RichText(p *ui.Painter, x, y, width float32, span ui.Span) {
	onSpanMetrics(p, span, func() { p.RichText(x, y, width, span) })
}

// scaledSpan is span with its font size and letter spacing at the paint's zoom.
func (st *drawState) scaledSpan(span ui.Span) ui.Span {
	look := mygostyle.Resolve(span.Style)
	span.Style = mygostyle.Of(span.Style, mygostyle.FontSize(st.px(float64(look.FontSize()))), mygostyle.LetterSpacing(st.px(float64(look.LetterSpacing()))))
	return span
}

func (st *drawState) drawSpan(p *ui.Painter, span ui.Span, pl textPlacement) {
	lines := pl.lines
	if lines == nil {
		if !st.baked {
			RichText(p, float32(pl.x), float32(pl.y), pl.wrap, span)
			return
		}
		if natural, _ := MeasureSpan(span, 0); pl.wrap == 0 || natural <= pl.wrap && !strings.Contains(span.Text, "\n") {
			RichText(p, st.px(pl.x), st.px(pl.y), 0, st.scaledSpan(span))
			return
		}
		lines = cachedWrappedLines(span, pl.wrap)
	}
	scaled := st.scaledSpan(span)
	for _, line := range lines {
		scaled.Text = line.text
		RichText(p, st.px(pl.x), st.px(pl.y+float64(line.y)), 0, scaled)
	}
}

// textLine is one line of wrapped text, its top below the text's top and
// its height.
type textLine struct {
	text  string
	start int // runes of the text before the line
	y, h  float32
}

// wrappedLines breaks span at width as the painter lays it out at its own
// size, so a zoomed paint keeps the lines of the document.
func wrappedLines(span ui.Span, width float32) []textLine {
	layout := ui.ShapeRichText([]ui.Span{span}, span.Style, width)
	out := make([]textLine, 0, len(layout.Lines))
	// A line's Start and End index the layout's runes.
	for _, l := range layout.Lines {
		line := string(layout.Runes[l.Start:l.End])
		out = append(out, textLine{text: strings.TrimRight(line, " \t"), start: l.Start, y: l.Y, h: l.Height})
	}
	return out
}

// greekFontPixels is the font size in device pixels below which glyphs are
// unreadable and a viewport paint draws text as bars. Shaping and uploading
// thousands of such runs is the bulk of a zoomed-out frame.
const greekFontPixels = 3.5

// greeked reports whether e is text a viewport paint shows as bars.
func (st *drawState) greeked(e *ble.Expanded, style *nodeStyle) bool {
	return e.Node.Type == "text" && st.visible != nil && style.fontSize*st.zoom < greekFontPixels
}

// greekText paints the lines of the text whose style is s as bars when its
// text is too small to read, and reports whether it did.
func (st *drawState) greekText(p *ui.Painter, s *nodeStyle, box ble.Rect, opacity float32) bool {
	if st.visible == nil {
		return false
	}
	fs := s.fontSize
	if fs*st.zoom >= greekFontPixels {
		return false
	}
	c := WithAlpha(s.greekInk, opacity*0.45)
	pitch := fs * 1.3
	if lh := s.lineHeight; lh > 0 {
		pitch = fs * lh
	}
	lines := max(1, int(math.Round(box.H/pitch)))
	width := min(box.W, float64(utf8.RuneCountInString(s.content))*fs*0.5/float64(lines))
	k := float64(st.px(1))
	x := box.X
	switch s.textAlign {
	case "center":
		x += (box.W - width) / 2
	case "right":
		x += box.W - width
	}
	step := box.H / float64(lines)
	bar, ink := st.crispLine(float32(fs * 0.55 * k))
	c = WithAlpha(c, ink)
	for i := range lines {
		y := st.edge(float32((box.Y + float64(i)*step + (step-fs*0.55)/2) * k))
		p.Fill(ui.Rect{X: float32(x * k), Y: y, W: float32(width * k), H: bar}, c, 0)
	}
	return true
}

func noteSpan(content string, ink mygostyle.Color) ui.Span {
	return ui.Span{Text: content, Style: mygostyle.Of(mygostyle.FontSize(NoteFontSize), mygostyle.TextColor(ink))}
}

func (st *drawState) note(p *ui.Painter, e *ble.Expanded, box ble.Rect, t ble.Theme, opacity float32) {
	n := e.Node
	c, ok := EvalColor(st.d, n.Value("color"), t)
	if !ok {
		c = NotePaper
	}
	r := boxRect(box)
	p.Fill(r, WithAlpha(c, opacity), st.px(NoteRadius))
	content, _ := st.d.EvalStr(n, "content", t)
	span := noteSpan(content, WithAlpha(NoteInk, opacity))
	span.Style = mygostyle.Of(span.Style, mygostyle.FontSize(st.px(NoteFontSize)))
	pad := st.px(NotePadding)
	RichText(p, r.X+pad, r.Y+pad, r.W-2*pad, span)
}

// PathBuilder is the part of path construction that the painter's ui.Path and
// the boolean-operation paths share, so one function describes each shape for
// both.
type PathBuilder interface {
	MoveTo(x, y float64)
	LineTo(x, y float64)
	QuadTo(cx, cy, x, y float64)
	CubeTo(c1x, c1y, c2x, c2y, x, y float64)
	Close()
}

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

func fullEllipseTo(b PathBuilder, x, y, w, h float64) {
	cx, cy := x+w/2, y+h/2
	rx, ry := w/2, h/2
	b.MoveTo(cx+rx, cy)
	b.CubeTo(cx+rx, cy-ry*kappa, cx+rx*kappa, cy-ry, cx, cy-ry)
	b.CubeTo(cx-rx*kappa, cy-ry, cx-rx, cy-ry*kappa, cx-rx, cy)
	b.CubeTo(cx-rx, cy+ry*kappa, cx-rx*kappa, cy+ry, cx, cy+ry)
	b.CubeTo(cx+rx*kappa, cy+ry, cx+rx, cy+ry*kappa, cx+rx, cy)
	b.Close()
}

func ellipseShapeTo(b PathBuilder, x, y, w, h, inner, start, sweep float64) {
	if sweep == 0 {
		sweep = 360
	}
	if inner <= 0 && math.Abs(sweep) >= 360 {
		fullEllipseTo(b, x, y, w, h)
		return
	}
	ellipseSectorTo(b, x, y, w, h, inner, start, sweep)
}

func ellipseFull(r ui.Rect) *ui.Path {
	path := &ui.Path{}
	fullEllipseTo(uiBuilder{path}, float64(r.X), float64(r.Y), float64(r.W), float64(r.H))
	return path
}

func ellipsePath(x, y, w, h, inner, start, sweep float32) *ui.Path {
	path := &ui.Path{}
	ellipseSectorTo(uiBuilder{path}, float64(x), float64(y), float64(w), float64(h), float64(inner), float64(start), float64(sweep))
	return path
}

// ellipseSectorTo draws a ring-sector or pie (angles CCW from right,
// matching the schema: positive sweep = CCW; screen y is down so CCW
// maps to decreasing angle in our y-down space — handled by negating
// the angle when sampling).
func ellipseSectorTo(path PathBuilder, x, y, w, h, inner, start, sweep float64) {
	cx, cy := x+w/2, y+h/2
	rx, ry := w/2, h/2
	steps := max(int(math.Ceil(math.Abs(sweep)/45)), 1)
	seg := sweep / float64(steps)
	pt := func(a, rxx, ryy float64) (float64, float64) {
		rad := -a * math.Pi / 180 // CCW in y-up = negative in y-down
		return cx + rxx*math.Cos(rad), cy + ryy*math.Sin(rad)
	}
	cubic := func(a0, a1, rxx, ryy float64) (c1x, c1y, c2x, c2y, px, py float64) {
		return arcCubic(cx, cy, rxx, ryy, 0, -a0*math.Pi/180, -a1*math.Pi/180)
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

func polygonPath(r ui.Rect, count float64) *ui.Path {
	path := &ui.Path{}
	polygonTo(uiBuilder{path}, count, ble.Rect{X: float64(r.X), Y: float64(r.Y), W: float64(r.W), H: float64(r.H)})
	return path
}

func polygonTo(path PathBuilder, count float64, box ble.Rect) {
	for i, v := range ble.PolygonVertices(count, box) {
		if i == 0 {
			path.MoveTo(v.X, v.Y)
		} else {
			path.LineTo(v.X, v.Y)
		}
	}
	path.Close()
}

// RoundedRect draws a rectangle whose corners (top-left, top-right,
// bottom-right, bottom-left) have the given radii, reduced where
// neighbouring radii would overlap.
func RoundedRect(b PathBuilder, box ble.Rect, radii [4]float64) {
	x, y, w, h := box.X, box.Y, box.W, box.H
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

// nodeGeometry parses the node's SVG path data with its view box.
func nodeGeometry(d *ble.Document, n *ble.Node, t ble.Theme) (*Geometry, ui.Rect, error) {
	geom, _ := d.EvalStr(n, "geometry", t)
	if geom == "" {
		return nil, ui.Rect{}, errors.New("no geometry")
	}
	sp, err := ParseSVGPath(geom)
	if err != nil {
		return nil, ui.Rect{}, err
	}
	return sp, ViewBox(n, sp), nil
}

// ViewBox is the region of a path node's geometry g that fills the node's
// box: its viewBox, or the geometry's bounds when it has none.
func ViewBox(n *ble.Node, g *Geometry) ui.Rect {
	list, ok := n.Value("viewBox").([]any)
	if !ok || len(list) != 4 {
		return g.Bounds
	}
	var v [4]float64
	for i, item := range list {
		v[i], _ = ble.Number(item)
	}
	return ui.Rect{X: float32(v[0]), Y: float32(v[1]), W: float32(v[2]), H: float32(v[3])}
}

// FitViewBox is the offset and scale that lay the view box vb over box. A
// side of vb with no size, as a straight line has, is not scaled.
func FitViewBox(vb ui.Rect, box ble.Rect) (dx, dy, sx, sy float64) {
	sx, sy = 1, 1
	if vb.W > 0 {
		sx = box.W / float64(vb.W)
	}
	if vb.H > 0 {
		sy = box.H / float64(vb.H)
	}
	return box.X - float64(vb.X)*sx, box.Y - float64(vb.Y)*sy, sx, sy
}

// Outline writes the silhouette of a rectangle, ellipse, polygon or path node
// to b, inside box and in the node's own layout frame. Other node types add
// nothing.
func Outline(b PathBuilder, d *ble.Document, n *ble.Node, t ble.Theme, box ble.Rect) error {
	switch n.Type {
	case "rectangle":
		_, radii, _ := d.CornerRadii(n, t)
		RoundedRect(b, box, radii)
	case "ellipse":
		inner, _ := d.EvalNum(n, "innerRadius", t)
		start, _ := d.EvalNum(n, "startAngle", t)
		sweep, _ := d.EvalNum(n, "sweepAngle", t)
		ellipseShapeTo(b, box.X, box.Y, box.W, box.H, inner, start, sweep)
	case "polygon":
		count, _ := d.EvalNum(n, "polygonCount", t)
		polygonTo(b, count, box)
	case "path":
		g, vb, err := nodeGeometry(d, n, t)
		if err != nil {
			return fmt.Errorf("%s has no usable geometry: %w", n.Name(), err)
		}
		dx, dy, sx, sy := FitViewBox(vb, box)
		g.emit(b, dx, dy, sx, sy)
	}
	return nil
}

func (st *drawState) svgGeometry(n *ble.Node, r ui.Rect, t ble.Theme) *ui.Path {
	sp, vb, err := nodeGeometry(st.d, n, t)
	if err != nil {
		return nil
	}
	dx, dy, sx, sy := FitViewBox(vb, ble.Rect{X: float64(r.X), Y: float64(r.Y), W: float64(r.W), H: float64(r.H)})
	sp.cap, sp.join = st.capJoin(n, t)
	path := sp.Path(float32(dx), float32(dy), float32(sx), float32(sy))
	if EvenOdd(st.d, n, t) {
		path.FillRule(ui.EvenOdd)
	}
	return path
}

// EvenOdd reports whether a path node is filled by the even-odd rule rather
// than the non-zero one.
func EvenOdd(d *ble.Document, n *ble.Node, t ble.Theme) bool {
	rule, _ := d.EvalStr(n, "fillRule", t)
	return n.Type == "path" && rule == "evenodd"
}

// IconName is the icon set and name an icon layer shows in theme t, for
// icons.Resolve and icons.Lookup.
func IconName(d *ble.Document, n *ble.Node, t ble.Theme) (library, icon string) {
	library, _ = d.EvalStr(n, "library", t)
	icon, _ = d.EvalStr(n, "icon", t)
	return library, icon
}

// icon draws the loaded icon, else a dashed box with a question mark
// that check_design and the inspector explain.
func (st *drawState) icon(p *ui.Painter, e *ble.Expanded, box ble.Rect, t ble.Theme, opacity float32) {
	n := e.Node
	library, name := IconName(st.d, n, t)
	r := boxRect(box)
	c, ok := EvalColor(st.d, defaultFill(n), t)
	if !ok {
		c = Ink
	}
	if ref, problem := icons.Resolve(library, name); problem == "" {
		if svg := ref.SVG(); svg != nil {
			if ref.PreservesColors() {
				p.Image(ref.PaletteSVG(c, float64(opacity)), r, ui.Contain)
			} else {
				p.Icon(svg, r, WithAlpha(c, opacity))
			}
			return
		}
	}
	c = WithAlpha(c, opacity)
	p.StrokeDashed(r, c, max(st.px(2), r.W/12), st.px(1.5))
	span := ui.Span{Text: "?", Style: mygostyle.Of(mygostyle.FontSize(r.H/2), mygostyle.TextColor(c))}
	w, _ := shapeSpan(span, 0)
	RichText(p, r.X+(r.W-w)/2, r.Y+r.H/4, r.W, span)
}

// scriptPlaceholder marks a script node's region when it produced no
// children; run errors are lettered on the node.
func (st *drawState) scriptPlaceholder(p *ui.Painter, e *ble.Expanded, box ble.Rect, opacity float32) {
	r := boxRect(box)
	p.StrokeDashed(r, mygostyle.RGBA(90, 140, 240, 0.5490), st.px(4), st.px(1))
	msg := "ƒ script"
	if e.ScriptError != nil {
		msg = textfmt.Truncate("ƒ "+e.ScriptError.Error(), 60)
	}
	p.Text(p.ShapeText(msg, mygostyle.FontSize(st.px(11)), 0), r.X+st.px(4), r.Y+st.px(4), mygostyle.RGBA(90, 140, 240, 1).Alpha(opacity))
}

// pictureSlot marks an empty picture slot with a dashed edge and its art
// direction, so screenshots and exports show what belongs there.
func (st *drawState) pictureSlot(p *ui.Painter, box ble.Rect, direction string, opacity float32) {
	r := boxRect(box)
	p.StrokeDashed(r, mygostyle.RGBA(100, 108, 124, 0.8).Alpha(opacity), st.px(6), st.px(1))
	pad := st.px(8)
	width := r.W - 2*pad
	if width <= st.px(24) || r.H <= 2*pad {
		return
	}
	span := ui.Span{Text: "Picture: " + direction, Style: mygostyle.Of(mygostyle.FontSize(st.px(11)), mygostyle.Font("Inter"), mygostyle.TextColor(mygostyle.RGBA(52, 58, 72, 1).Alpha(opacity)))}
	w, h := shapeSpan(span, width-2*st.px(6))
	h = min(h, r.H-2*pad-2*st.px(4))
	p.Fill(ui.Rect{X: r.X + pad, Y: r.Y + pad, W: w + 2*st.px(6), H: h + 2*st.px(4)}, mygostyle.RGBA(255, 255, 255, 0.85).Alpha(opacity), st.px(4))
	p.Clip(ui.Rect{X: r.X + pad, Y: r.Y + pad, W: width, H: h + 2*st.px(4)}, 0, func() {
		RichText(p, r.X+pad+st.px(6), r.Y+pad+st.px(4), width-2*st.px(6), span)
	})
}

func (st *drawState) browserNode(p *ui.Painter, e *ble.Expanded, box ble.Rect, t ble.Theme) {
	r := boxRect(box)
	p.Fill(r, BrowserCard, st.px(BrowserRadius))
	url, _ := st.d.EvalStr(e.Node, "url", t)
	bar := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: st.px(28)}
	p.Fill(bar, mygostyle.RGBA(226, 230, 240, 1.0000), st.px(BrowserRadius))
	if url != "" {
		RichText(p, r.X+st.px(10), r.Y+st.px(7), r.W-st.px(20), ui.Span{Text: url, Style: mygostyle.Of(mygostyle.FontSize(st.px(12)), mygostyle.TextColor(mygostyle.RGB(70, 74, 90)))})
	}
	RichText(p, r.X+st.px(16), r.Y+st.px(48), r.W-st.px(32), ui.Span{Text: "Browser node", Style: mygostyle.Of(mygostyle.FontSize(st.px(15)), mygostyle.FontWeight(600), mygostyle.TextColor(mygostyle.RGB(70, 74, 90)))})
	RichText(p, r.X+st.px(16), r.Y+st.px(72), r.W-st.px(32), ui.Span{Text: "Live page embedding requires a web runtime host.", Style: mygostyle.Of(mygostyle.FontSize(st.px(12)), mygostyle.TextColor(mygostyle.RGB(120, 124, 140)))})
}
