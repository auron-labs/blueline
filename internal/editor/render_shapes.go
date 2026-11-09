package editor

// render_shapes.go: per-node-type paint implementations — text, notes,
// shape paths (ellipse arcs/rings, polygons, SVG geometry), icons,
// script and browser node placeholders.

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// textSpan converts a text node into a ui.Span honoring the schema's
// TextStyle fields.
func (st *drawState) textSpan(n *pen.Node, t pen.Theme, content string) ui.Span {
	fs, _ := st.d.EvalNum(n, "fontSize", t)
	if fs <= 0 {
		fs = 16
	}
	family, _ := st.d.EvalStr(n, "fontFamily", t)
	weight := 400
	if w, ok := st.d.EvalStr(n, "fontWeight", t); ok {
		switch strings.ToLower(w) {
		case "bold":
			weight = 700
		default:
			if f, err := strconv.Atoi(w); err == nil {
				weight = f
			}
		}
	}
	italic := false
	if s, ok := st.d.EvalStr(n, "fontStyle", t); ok {
		italic = s == "italic" || s == "oblique"
	}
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
type textPlacement struct {
	x, y, w, h float64
	wrap       float32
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
	w, h := p.MeasureText(wrap, span)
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
	return textPlacement{x: float64(dx) + box.X, y: float64(dy) + box.Y, w: float64(w), h: float64(h), wrap: wrap}
}

// drawSpan paints the placed text with the span's colour.
func (st *drawState) drawSpan(p *ui.Painter, span ui.Span, pl textPlacement) {
	if !st.baked {
		p.RichText(float32(pl.x), float32(pl.y), pl.wrap, span)
		return
	}
	scaled := span
	scaled.Size, scaled.LetterSpacing = st.px(float64(span.Size)), st.px(float64(span.LetterSpacing))
	// Text that fits one line needs no breaking.
	if natural, _ := p.MeasureText(0, span); pl.wrap == 0 || natural <= pl.wrap && !strings.Contains(span.Text, "\n") {
		p.RichText(st.px(pl.x), st.px(pl.y), 0, scaled)
		return
	}
	for _, line := range wrappedLines(span, pl.wrap) {
		scaled.Text = line.text
		p.RichText(st.px(pl.x), st.px(pl.y+float64(line.y)), 0, scaled)
	}
}

// textLine is one line of wrapped text and its top, below the text's top.
type textLine struct {
	text string
	y    float32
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
		out = append(out, textLine{text: strings.TrimRight(string(utf16.Decode(units[start:end])), " \t"), y: l.Rect.Y})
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
	lines := max(1, int(math.Round(box.H/(fs*1.3))))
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
	for i := range lines {
		p.Fill(ui.Rect{X: float32(x * k), Y: float32((box.Y + float64(i)*step + (step-fs*0.55)/2) * k), W: float32(width * k), H: float32(fs * 0.55 * k)}, c, 0)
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
	p.RichText(r.X+st.px(8), r.Y+st.px(8), r.W-st.px(16), ui.Span{Text: content, Size: st.px(13), Color: withAlpha(ink, opacity)})
}

// ellipseFull returns the plain full-ellipse path for a rect.
func ellipseFull(r ui.Rect) *ui.Path {
	path := &ui.Path{}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	rx, ry := r.W/2, r.H/2
	const k = 0.5522847498307936
	path.MoveTo(cx+rx, cy)
	path.CubeTo(cx+rx, cy-ry*k, cx+rx*k, cy-ry, cx, cy-ry)
	path.CubeTo(cx-rx*k, cy-ry, cx-rx, cy-ry*k, cx-rx, cy)
	path.CubeTo(cx-rx, cy+ry*k, cx-rx*k, cy+ry, cx, cy+ry)
	path.CubeTo(cx+rx*k, cy+ry, cx+rx, cy+ry*k, cx+rx, cy)
	path.Close()
	return path
}

// ellipsePath builds a ring-sector or pie path (angles CCW from right,
// matching the schema: positive sweep = CCW; screen y is down so CCW
// maps to decreasing angle in our y-down space — handled by negating
// the angle when sampling).
func ellipsePath(x, y, w, h, inner, start, sweep float32) *ui.Path {
	path := &ui.Path{}
	cx, cy := x+w/2, y+h/2
	rx, ry := w/2, h/2
	steps := int(math.Ceil(math.Abs(float64(sweep)) / 45))
	if steps < 1 {
		steps = 1
	}
	seg := sweep / float32(steps)
	pt := func(a, rxx, ryy float32) (float32, float32) {
		rad := float64(-a) * math.Pi / 180 // CCW in y-up = negative in y-down
		return cx + rxx*float32(math.Cos(rad)), cy + ryy*float32(math.Sin(rad))
	}
	cubic := func(a0, a1, rxx, ryy float32) (c1x, c1y, c2x, c2y, px, py float32) {
		r0 := float64(-a0) * math.Pi / 180
		r1 := float64(-a1) * math.Pi / 180
		da := r1 - r0
		k := 4.0 / 3.0 * math.Tan(da/4)
		p0x := cx + rxx*float32(math.Cos(r0))
		p0y := cy + ryy*float32(math.Sin(r0))
		px, py = cx+rxx*float32(math.Cos(r1)), cy+ryy*float32(math.Sin(r1))
		c1x = p0x - rxx*float32(k*math.Sin(r0))
		c1y = p0y + ryy*float32(k*math.Cos(r0))
		c2x = px + rxx*float32(k*math.Sin(r1))
		c2y = py - ryy*float32(k*math.Cos(r1))
		return
	}
	for i := 0; i <= steps; i++ {
		a := start + float32(i)*seg
		px, py := pt(a, rx, ry)
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			a0 := start + float32(i-1)*seg
			c1x, c1y, c2x, c2y, px, py := cubic(a0, a, rx, ry)
			path.CubeTo(c1x, c1y, c2x, c2y, px, py)
		}
	}
	if inner > 0 {
		irx, iry := rx*inner, ry*inner
		for i := steps; i >= 0; i-- {
			a := start + float32(i)*seg
			px, py := pt(a, irx, iry)
			if i == steps {
				path.LineTo(px, py)
			} else {
				a0 := start + float32(i+1)*seg
				c1x, c1y, c2x, c2y, px, py := cubic(a0, a, irx, iry)
				path.CubeTo(c1x, c1y, c2x, c2y, px, py)
			}
		}
	} else if math.Abs(float64(sweep)) < 360 {
		path.LineTo(cx, cy)
	}
	path.Close()
	return path
}

// polygonPath builds a regular polygon of n sides inside r.
func polygonPath(r ui.Rect, sides int) *ui.Path {
	if sides < 3 {
		sides = 3
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	rx, ry := r.W/2, r.H/2
	path := &ui.Path{}
	for i := 0; i < sides; i++ {
		a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(sides)
		px, py := cx+rx*float32(math.Cos(a)), cy+ry*float32(math.Sin(a))
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			path.LineTo(px, py)
		}
	}
	path.Close()
	return path
}

// svgGeometry parses the node's SVG path data and maps it onto r via
// the node's viewBox (or the geometry's tight bounds).
func (st *drawState) svgGeometry(n *pen.Node, r ui.Rect, t pen.Theme) *ui.Path {
	geom, _ := st.d.EvalStr(n, "geometry", t)
	if geom == "" {
		return nil
	}
	sp, err := parseSVGPath(geom)
	if err != nil {
		return nil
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
	sx, sy := float32(1), float32(1)
	if vb.w > 0 {
		sx = r.W / vb.w
	}
	if vb.h > 0 {
		sy = r.H / vb.h
	}
	cap_, join := st.capJoin(n, t)
	sp.cap, sp.join = cap_, join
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
	p.RichText(r.X+(r.W-w)/2, r.Y+r.H/4, r.W, span)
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
		p.RichText(r.X+st.px(10), r.Y+st.px(7), r.W-st.px(20), ui.Span{Text: url, Size: st.px(12), Color: ui.RGB(70, 74, 90)})
	}
	p.RichText(r.X+st.px(16), r.Y+st.px(48), r.W-st.px(32), ui.Span{Text: "Browser node", Size: st.px(15), Weight: 600, Color: ui.RGB(70, 74, 90)})
	p.RichText(r.X+st.px(16), r.Y+st.px(72), r.W-st.px(32), ui.Span{Text: "Live page embedding requires a web runtime host.", Size: st.px(12), Color: ui.RGB(120, 124, 140)})
}
