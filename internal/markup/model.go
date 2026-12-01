package markup

// model.go: the style model behind HTML export. Each layer becomes an
// htmlElem holding CSS declarations, built once from the laid-out design;
// files.go writes the same tree as inline style, as class rules or as
// Tailwind utilities. Values bound to variables are written as var(--token)
// so the export stays bound to the design system.

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"blueline/internal/render"
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// cssDecl is one CSS declaration. Token names the custom property when Value
// is exactly var(--Token), which lets Tailwind output use a theme class.
type cssDecl struct{ Prop, Value, Token string }

type htmlElem struct {
	Tag      string
	Decls    []cssDecl
	Attrs    [][2]string
	Text     string // escaped text content
	Inner    string // raw markup, for the shapes inside an svg
	Children []*htmlElem
}

func (e *htmlElem) set(prop, value string) {
	e.Decls = append(e.Decls, cssDecl{Prop: prop, Value: value})
}

func (e *htmlElem) setToken(prop string, v cssVal) {
	e.Decls = append(e.Decls, cssDecl{Prop: prop, Value: v.Text, Token: v.Token})
}

func (e *htmlElem) attr(name, value string) { e.Attrs = append(e.Attrs, [2]string{name, value}) }

type cssVal struct {
	Text  string
	Token string
	Num   float64 // the resolved number, for lengths
}

func px(f float64) cssVal { return cssVal{Text: fmtPx(f), Num: f} }

func (v cssVal) minus(f float64) string {
	switch {
	case f == 0:
		return v.Text
	case v.Token == "":
		return fmtPx(math.Max(0, v.Num-f))
	}
	return fmt.Sprintf("max(0px,calc(%s - %s))", v.Text, fmtPx(f))
}

// htmlColor is a colour that may be a reference to a token. Literal colours
// keep their value so that opacity can be folded in.
type htmlColor struct {
	Text    string
	Token   string
	Literal ui.Color
}

func (c htmlColor) val() cssVal { return cssVal{Text: c.Text, Token: c.Token} }

func (c htmlColor) withOpacity(k float64) htmlColor {
	if k >= 1 {
		return c
	}
	k = math.Max(0, k)
	if c.Token != "" {
		return htmlColor{Text: fmt.Sprintf("color-mix(in srgb,%s %s%%,transparent)", c.Text, fmtNum(k*100))}
	}
	lit := render.WithAlpha(c.Literal, float32(k))
	return htmlColor{Text: svgColor(lit), Literal: lit}
}

func fmtNum(f float64) string {
	f = math.Round(f*1000) / 1000
	if f == 0 {
		return "0"
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func fmtPx(f float64) string { return fmtNum(f) + "px" }

var cssGenericFamilies = map[string]bool{
	"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true,
	"system-ui": true, "ui-serif": true, "ui-sans-serif": true, "ui-monospace": true, "ui-rounded": true,
}

// cssFamily writes a font family list, quoting names CSS cannot take bare
// and ending with a generic family.
func cssFamily(list string) string {
	var out []string
	last := ""
	for _, name := range strings.Split(list, ",") {
		name = strings.Trim(strings.TrimSpace(name), `"'`)
		if name == "" {
			continue
		}
		last = strings.ToLower(name)
		if !cssGenericFamilies[last] && !bareFamily(name) {
			name = "'" + name + "'"
		}
		out = append(out, name)
	}
	if !cssGenericFamilies[last] {
		out = append(out, "sans-serif")
	}
	return strings.Join(out, ",")
}

func bareFamily(name string) bool {
	for _, word := range strings.Fields(name) {
		for i, r := range word {
			letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r == '-'
			if !letter && (i == 0 || r < '0' || r > '9') {
				return false
			}
		}
	}
	return name != ""
}

type parentCtx struct {
	box        ble.Rect
	border     [4]float64 // top, right, bottom, left stroke widths in pixels
	absolute   bool       // children are placed by coordinates, not by flex layout
	horizontal bool       // flex direction
}

type htmlBuilder struct {
	doc     *ble.Document
	layout  *ble.LaidOut
	tokens  *htmlTokens
	assets  *htmlAssets
	iconSeq int
}

func newBuilder(src Source, embed bool) *htmlBuilder {
	return &htmlBuilder{doc: src.Doc, layout: src.Layout, tokens: newHTMLTokens(src.Doc), assets: newHTMLAssets(embed)}
}

func (b *htmlBuilder) build(box ble.Rect, roots []*ble.Expanded) *htmlElem {
	page := &htmlElem{Tag: "div"}
	page.set("position", "relative")
	page.set("width", fmtPx(box.W))
	page.set("height", fmtPx(box.H))
	// Tailwind's preflight sets a 1.5 line height; the design uses the font's own.
	page.set("line-height", "normal")
	// Text without a family draws in the system sans-serif, not the browser's serif.
	page.set("font-family", "sans-serif")
	ctx := parentCtx{box: box, absolute: true}
	for _, e := range roots {
		if el := b.node(e, ctx); el != nil {
			diff := b.themeDiff(e)
			for _, axis := range slices.Sorted(maps.Keys(diff)) {
				el.attr("data-"+cssIdent(axis), diff[axis])
			}
			page.Children = append(page.Children, el)
		}
	}
	return page
}

// themeDiff is the theme modes a selected layer inherits from outside the
// selection that differ from the document's defaults.
func (b *htmlBuilder) themeDiff(e *ble.Expanded) map[string]string {
	out := map[string]string{}
	own := themeAttrs(e.Node)
	isOwn := func(axis string) bool {
		for _, a := range own {
			if a[0] == "data-"+cssIdent(axis) {
				return true
			}
		}
		return false
	}
	for axis, mode := range b.doc.ThemeAt(e) {
		if mode != b.tokens.base[axis] && !isOwn(axis) {
			out[axis] = mode
		}
	}
	return out
}

func (b *htmlBuilder) node(e *ble.Expanded, p parentCtx) *htmlElem {
	r, ok := b.layout.Boxes[e]
	if !ok {
		return nil
	}
	d, n := b.doc, e.Node
	t := d.ThemeAt(e)
	if enabled, ok := d.EvalBool(n, "enabled", t); ok && !enabled {
		return nil
	}
	el := &htmlElem{Tag: "div"}
	for _, a := range themeAttrs(n) {
		el.attr(a[0], a[1])
	}

	layout := b.layoutOf(e, t)
	b.place(el, e, r, t, p, layout)
	b.container(el, e, t, layout)

	var border [4]float64
	switch n.Type {
	case "text":
		b.text(el, e, r, t)
	case "icon":
		b.icon(el, e, r, t)
	case "path", "polygon":
		b.vector(el, e, r, t)
	default:
		border = b.box(el, e, r, t)
	}
	b.common(el, e, r, t)

	childCtx := parentCtx{box: r, border: border, absolute: layout == "none", horizontal: layout == "horizontal"}
	for _, k := range e.Children {
		if child := b.node(k, childCtx); child != nil {
			el.Children = append(el.Children, child)
		}
	}
	return el
}

// layoutOf is how a layer arranges its children: "horizontal", "vertical" or
// "none" (positioned by coordinates).
func (b *htmlBuilder) layoutOf(e *ble.Expanded, t ble.Theme) string {
	if e.Node.Type == "group" || e.Node.Type == "script" {
		return "none"
	}
	switch layout, _ := b.doc.EvalStr(e.Node, "layout", t); layout {
	case "vertical":
		return "vertical"
	case "none":
		return "none"
	}
	return "horizontal"
}

func (b *htmlBuilder) length(raw any, t ble.Theme, def float64) cssVal {
	f := def
	if v, err := b.doc.Eval(raw, t); err == nil {
		if n, ok := ble.Number(v); ok {
			f = n
		} else if str, ok := v.(string); ok {
			if n, err := strconv.ParseFloat(str, 64); err == nil {
				f = n
			}
		}
	}
	if name := b.tokens.bound(raw, t, tokenLength); name != "" {
		return cssVal{Text: "var(--" + name + ")", Token: name, Num: f}
	}
	return px(f)
}

func (b *htmlBuilder) number(raw any, t ble.Theme, def float64) cssVal {
	f := def
	if v, err := b.doc.Eval(raw, t); err == nil {
		if n, ok := ble.Number(v); ok {
			f = n
		}
	}
	if name := b.tokens.bound(raw, t, tokenNumber); name != "" {
		return cssVal{Text: "var(--" + name + ")", Token: name, Num: f}
	}
	return cssVal{Text: fmtNum(f), Num: f}
}

func (b *htmlBuilder) color(raw any, t ble.Theme) (htmlColor, bool) {
	if name := b.tokens.bound(raw, t, tokenColor); name != "" {
		return htmlColor{Text: "var(--" + name + ")", Token: name}, true
	}
	c, ok := render.EvalColor(b.doc, raw, t)
	if !ok {
		return htmlColor{}, false
	}
	return htmlColor{Text: svgColor(c), Literal: c}, true
}

func (b *htmlBuilder) paints(raw any, t ble.Theme) []ble.Paint {
	return ble.ResolvePaints(nil, b.doc, raw, t)
}

// paintColor resolves a colour paint; a gradient yields its first stop, as
// the renderer does for strokes and text.
func (b *htmlBuilder) paintColor(paint ble.Paint, t ble.Theme) (htmlColor, bool) {
	object := paint.Object()
	var raw any
	switch paint.Kind {
	case ble.SolidPaint:
		raw = object["color"]
	case ble.GradientPaint:
		stops, _ := object["colors"].([]any)
		if len(stops) == 0 {
			return htmlColor{}, false
		}
		first, _ := stops[0].(map[string]any)
		raw = first["color"]
	default:
		return htmlColor{}, false
	}
	c, ok := b.color(raw, t)
	if !ok {
		return c, false
	}
	return c.withOpacity(paint.Opacity), true
}

func paintOpacity(paint map[string]any) float64 {
	if o, ok := ble.Number(paint["opacity"]); ok {
		return o
	}
	return 1
}

// ink is the colour of a text or icon layer, the top-most paint that has one.
func (b *htmlBuilder) ink(n *ble.Node, t ble.Theme) htmlColor {
	list := b.paints(n.Value("fill"), t)
	for i := len(list) - 1; i >= 0; i-- {
		if c, ok := b.paintColor(list[i], t); ok {
			return c
		}
	}
	def := ui.RGB(32, 36, 48)
	return htmlColor{Text: svgColor(def), Literal: def}
}

func (b *htmlBuilder) place(el *htmlElem, e *ble.Expanded, r ble.Rect, t ble.Theme, p parentCtx, layout string) {
	d, n := b.doc, e.Node
	if p.absolute || layoutPositionAbsolute(d, n, t) {
		el.set("position", "absolute")
		el.set("left", fmtPx(r.X-p.box.X-p.border[3]))
		el.set("top", fmtPx(r.Y-p.box.Y-p.border[0]))
		b.fixedSize(el, e, r, t)
		return
	}
	el.set("position", "relative")
	flowChildren := layout != "none" && b.hasFlowChildren(e, t)
	sized := n.Type != "text" && !flowChildren
	axes := [2]struct {
		prop string
		main bool
		px   float64
	}{{"width", p.horizontal, r.W}, {"height", !p.horizontal, r.H}}
	shrink := false
	for _, a := range axes {
		mode, fixed := d.SizingMode(n, a.prop, t)
		switch {
		case mode == "fixed":
			el.setToken(a.prop, b.length(n.Value(a.prop), t, fixed))
		case mode == "fill" && a.main:
			el.set("flex", "1 1 0%")
		case mode == "fill":
			el.set("align-self", "stretch")
		case sized:
			el.set(a.prop, fmtPx(a.px))
		}
		shrink = shrink || (a.main && mode != "fill")
	}
	if shrink {
		el.set("flex-shrink", "0")
	}
}

// fixedSize sets the size of an element placed by coordinates: the laid-out
// box, except that text that sizes itself keeps doing so in the browser.
func (b *htmlBuilder) fixedSize(el *htmlElem, e *ble.Expanded, r ble.Rect, t ble.Theme) {
	n := e.Node
	for _, a := range []struct {
		prop string
		px   float64
	}{{"width", r.W}, {"height", r.H}} {
		mode, fixed := b.doc.SizingMode(n, a.prop, t)
		switch {
		case mode == "fixed":
			el.setToken(a.prop, b.length(n.Value(a.prop), t, fixed))
		case n.Type != "text":
			el.set(a.prop, fmtPx(a.px))
		case mode == "fill":
			el.set(a.prop, fmtPx(a.px))
		}
	}
}

func (b *htmlBuilder) hasFlowChildren(e *ble.Expanded, t ble.Theme) bool {
	for _, k := range e.Children {
		if _, ok := b.layout.Boxes[k]; ok && !layoutPositionAbsolute(b.doc, k.Node, b.doc.ThemeAt(k)) {
			return true
		}
	}
	return false
}

var (
	cssJustify = map[string]string{"center": "center", "end": "flex-end", "space_between": "space-between", "space_around": "space-around"}
	cssAlign   = map[string]string{"center": "center", "end": "flex-end"}
)

func (b *htmlBuilder) container(el *htmlElem, e *ble.Expanded, t ble.Theme, layout string) {
	n := e.Node
	if layout == "none" || len(e.Children) == 0 {
		return
	}
	el.set("display", "flex")
	el.set("flex-direction", map[string]string{"horizontal": "row", "vertical": "column"}[layout])
	if gap := b.length(n.Value("gap"), t, 0); gap.Num > 0 {
		el.setToken("gap", gap)
	}
	justify, _ := b.doc.EvalStr(n, "justifyContent", t)
	el.set("justify-content", orDefault(cssJustify[justify], "flex-start"))
	align, _ := b.doc.EvalStr(n, "alignItems", t)
	el.set("align-items", orDefault(cssAlign[align], "flex-start"))
}

func layoutPositionAbsolute(d *ble.Document, n *ble.Node, t ble.Theme) bool {
	v, ok := d.EvalStr(n, "layoutPosition", t)
	return ok && v == "absolute"
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// padding sets the container's padding, reduced by the stroke that CSS draws
// inside the padding edge.
func (b *htmlBuilder) padding(el *htmlElem, n *ble.Node, t ble.Theme, border [4]float64) {
	raw := n.Value("padding")
	if raw == nil {
		return
	}
	var sides [4]cssVal
	switch list, _ := raw.([]any); len(list) {
	case 2:
		a, c := b.length(list[0], t, 0), b.length(list[1], t, 0)
		sides = [4]cssVal{a, c, a, c}
	case 4:
		for i, item := range list {
			sides[i] = b.length(item, t, 0)
		}
	default:
		v := b.length(raw, t, 0)
		sides = [4]cssVal{v, v, v, v}
	}
	var text [4]string
	zero := true
	for i, side := range sides {
		text[i] = side.minus(border[i])
		zero = zero && text[i] == "0px"
	}
	if zero {
		return
	}
	if text[0] == text[1] && text[1] == text[2] && text[2] == text[3] {
		el.Decls = append(el.Decls, cssDecl{Prop: "padding", Value: text[0], Token: tokenOfOnly(sides[0], border)})
		return
	}
	for i, prop := range [4]string{"padding-top", "padding-right", "padding-bottom", "padding-left"} {
		if text[i] != "0px" {
			el.set(prop, text[i])
		}
	}
}

// tokenOfOnly is the token behind a padding value that no stroke adjusts.
func tokenOfOnly(v cssVal, border [4]float64) string {
	if border == [4]float64{} {
		return v.Token
	}
	return ""
}

// box paints a rectangle-like layer: fills, stroke, radius, padding. It
// returns the border widths its children are placed inside.
func (b *htmlBuilder) box(el *htmlElem, e *ble.Expanded, r ble.Rect, t ble.Theme) [4]float64 {
	n := e.Node
	border := b.stroke(el, n, t)
	b.padding(el, n, t, border)
	b.radius(el, n, t)
	switch n.Type {
	case "note":
		b.note(el, e, t)
	case "browser":
		el.set("background-color", "#F0F2F8")
	default:
		b.fills(el, e, r, t)
	}
	return border
}

func (b *htmlBuilder) radius(el *htmlElem, n *ble.Node, t ble.Theme) {
	raw := n.Value("cornerRadius")
	if list, ok := raw.([]any); ok && len(list) == 4 {
		parts := make([]string, 4)
		for i, item := range list {
			parts[i] = b.length(item, t, 0).Text
		}
		if v := strings.Join(parts, " "); v != "0px 0px 0px 0px" {
			el.set("border-radius", v)
		}
		return
	}
	if n.Type == "ellipse" {
		el.set("border-radius", "50%")
		return
	}
	if v := b.length(raw, t, 0); v.Num > 0 {
		el.setToken("border-radius", v)
	}
}

// stroke sets the border (or, for outer strokes, an outline) and returns the
// border widths it takes inside the box.
func (b *htmlBuilder) stroke(el *htmlElem, n *ble.Node, t ble.Theme) [4]float64 {
	if !n.Has("stroke") || n.Type == "group" || n.Type == "script" {
		return [4]float64{}
	}
	list := b.paints(n.Value("stroke"), t)
	var color htmlColor
	found := false
	for i := len(list) - 1; i >= 0 && !found; i-- {
		color, found = b.paintColor(list[i], t)
	}
	if !found {
		return [4]float64{}
	}
	var sides [4]cssVal
	if m, ok := n.Value("strokeWidth").(map[string]any); ok {
		for i, k := range [4]string{"top", "right", "bottom", "left"} {
			sides[i] = b.length(m[k], t, 0)
		}
	} else {
		w := b.length(n.Value("strokeWidth"), t, 1)
		if w.Num <= 0 {
			w = px(1)
		}
		sides = [4]cssVal{w, w, w, w}
	}
	widths := [4]float64{sides[0].Num, sides[1].Num, sides[2].Num, sides[3].Num}
	uniform := sides[0].Text == sides[1].Text && sides[1].Text == sides[2].Text && sides[2].Text == sides[3].Text

	if align, _ := b.doc.EvalStr(n, "strokeAlignment", t); align == "outer" {
		el.set("outline-style", "solid")
		el.setToken("outline-width", sides[0])
		el.setToken("outline-color", color.val())
		return [4]float64{}
	}
	el.set("border-style", "solid")
	if uniform {
		el.setToken("border-width", sides[0])
	} else {
		el.set("border-width", fmt.Sprintf("%s %s %s %s", sides[0].Text, sides[1].Text, sides[2].Text, sides[3].Text))
	}
	el.setToken("border-color", color.val())
	return widths
}

func (b *htmlBuilder) note(el *htmlElem, e *ble.Expanded, t ble.Theme) {
	c, ok := b.color(cmp.Or(e.Node.Value("color"), "#FEE484"), t)
	if !ok {
		c, _ = b.color("#FEE484", t)
	}
	el.setToken("background-color", c.val())
	el.set("border-radius", "4px")
	el.set("padding", "8px")
	el.set("font-size", "13px")
	el.set("color", "#3C320A")
	el.set("white-space", "pre-wrap")
	content, _ := b.doc.EvalStr(e.Node, "content", t)
	el.Text = xmlEscape(content)
}

// common sets what every layer can carry: clipping, opacity, effects and the
// rotation and flips of its own transform.
func (b *htmlBuilder) common(el *htmlElem, e *ble.Expanded, r ble.Rect, t ble.Theme) {
	d, n := b.doc, e.Node
	if clip, ok := d.EvalBool(n, "clip", t); ok && clip {
		el.set("overflow", "hidden")
	}
	if n.Has("opacity") {
		if o := b.number(n.Value("opacity"), t, 1); o.Num < 1 {
			el.setToken("opacity", o)
		}
	}
	b.effects(el, n, t)
	if x := d.NodeTransform(e, r, d.ThemeAt(e)); !x.Identity() {
		b.transform(el, x)
	}
}

// transform writes the rotation about the top-left corner after a flip about
// the centre, as the renderer applies them.
func (b *htmlBuilder) transform(el *htmlElem, x ble.Transform) {
	var parts []string
	if x.Rot != 0 {
		parts = append(parts, fmt.Sprintf("rotate(%sdeg)", fmtNum(x.Rot)))
	}
	if x.FlipX || x.FlipY {
		sx, sy := 1, 1
		if x.FlipX {
			sx = -1
		}
		if x.FlipY {
			sy = -1
		}
		cx, cy := fmtPx(x.Box.W/2), fmtPx(x.Box.H/2)
		parts = append(parts, fmt.Sprintf("translate(%s,%s) scale(%d,%d) translate(-%s,-%s)", cx, cy, sx, sy, cx, cy))
	}
	el.set("transform-origin", "0 0")
	el.set("transform", strings.Join(parts, " "))
}

func (b *htmlBuilder) effects(el *htmlElem, n *ble.Node, t ble.Theme) {
	var boxShadows, dropShadows, textShadows, filters, backdrop []string
	for _, eff := range ble.EffectList(n.Value("effect")) {
		m, ok := eff.(map[string]any)
		if !ok {
			continue
		}
		if v, err := b.doc.Eval(m["enabled"], t); err == nil {
			if on, isBool := v.(bool); isBool && !on {
				continue
			}
		}
		switch kind := ble.EffectKind(m); kind {
		case ble.EffectDropShadow, ble.EffectInnerShadow:
			offset, _ := m["offset"].(map[string]any)
			x, y := b.length(offset["x"], t, 0).Text, b.length(offset["y"], t, 0).Text
			blur := b.length(m["blur"], t, 0).Text
			spread := b.length(m["spread"], t, 0).Text
			c, ok := b.color(cmp.Or(m["color"], "#00000040"), t)
			if !ok {
				c, _ = b.color("#00000040", t)
			}
			if kind == ble.EffectInnerShadow {
				boxShadows = append(boxShadows, fmt.Sprintf("inset %s %s %s %s %s", x, y, blur, spread, c.Text))
				continue
			}
			boxShadows = append(boxShadows, fmt.Sprintf("%s %s %s %s %s", x, y, blur, spread, c.Text))
			dropShadows = append(dropShadows, fmt.Sprintf("drop-shadow(%s %s %s %s)", x, y, blur, c.Text))
			textShadows = append(textShadows, fmt.Sprintf("%s %s %s %s", x, y, blur, c.Text))
		case ble.EffectLayerBlur:
			filters = append(filters, fmt.Sprintf("blur(%s)", fmtPx(ble.BlurSigma(math.Max(0, b.length(m["radius"], t, 0).Num)))))
		case ble.EffectBackgroundBlur:
			backdrop = append(backdrop, fmt.Sprintf("blur(%s)", fmtPx(ble.BlurSigma(math.Max(0, b.length(m["radius"], t, 0).Num)))))
		}
	}
	switch n.Type {
	case "text":
		if len(textShadows) > 0 {
			el.set("text-shadow", strings.Join(textShadows, ","))
		}
	case "path", "polygon", "icon":
		filters = append(dropShadows, filters...)
	default:
		if len(boxShadows) > 0 {
			el.set("box-shadow", strings.Join(boxShadows, ","))
		}
	}
	if len(filters) > 0 {
		el.set("filter", strings.Join(filters, " "))
	}
	if len(backdrop) > 0 {
		el.set("backdrop-filter", strings.Join(backdrop, " "))
	}
}

func (b *htmlBuilder) text(el *htmlElem, e *ble.Expanded, r ble.Rect, t ble.Theme) {
	d, n := b.doc, e.Node
	content, _ := d.EvalStr(n, "content", t)
	el.Text = xmlEscape(content)

	if name := b.tokens.bound(n.Value("fontFamily"), t, tokenFamily); name != "" {
		el.Decls = append(el.Decls, cssDecl{Prop: "font-family", Value: "var(--" + name + ")", Token: name})
	} else if family, ok := d.EvalStr(n, "fontFamily", t); ok && family != "" {
		el.set("font-family", cssFamily(family))
	}
	size := b.length(n.Value("fontSize"), t, 16)
	if size.Num <= 0 {
		size = px(16)
	}
	el.setToken("font-size", size)
	if n.Has("fontWeight") {
		el.setToken("font-weight", b.fontWeight(n, t))
	}
	if style, _ := d.EvalStr(n, "fontStyle", t); style == "italic" || style == "oblique" {
		el.set("font-style", "italic")
	}
	if n.Has("lineHeight") {
		el.setToken("line-height", b.number(n.Value("lineHeight"), t, 1))
	}
	if ls := b.length(n.Value("letterSpacing"), t, 0); ls.Num != 0 {
		el.setToken("letter-spacing", ls)
	}
	if bg := b.textBackground(e, r, t); bg != "" {
		el.set("background-image", bg)
		el.set("background-clip", "text")
		el.set("color", "transparent")
	} else {
		el.setToken("color", b.ink(n, t).val())
	}
	if align, _ := d.EvalStr(n, "textAlign", t); align == "center" || align == "right" || align == "justify" {
		el.set("text-align", align)
	}
	var decoration []string
	if on, _ := d.EvalBool(n, "underline", t); on {
		decoration = append(decoration, "underline")
	}
	if on, _ := d.EvalBool(n, "strikethrough", t); on {
		decoration = append(decoration, "line-through")
	}
	if len(decoration) > 0 {
		el.set("text-decoration", strings.Join(decoration, " "))
	}

	growth, _ := d.EvalStr(n, "textGrowth", t)
	wraps := growth == "fixed-width" || growth == "fixed-width-height"
	switch {
	case wraps:
		el.set("white-space", "pre-wrap")
	case strings.Contains(content, "\n"):
		el.set("white-space", "pre")
	default:
		el.set("white-space", "nowrap")
	}
	if valign, _ := d.EvalStr(n, "textAlignVertical", t); valign == "middle" || valign == "bottom" {
		if mode, _ := d.SizingMode(n, "height", t); mode == "fixed" {
			el.set("display", "flex")
			el.set("flex-direction", "column")
			el.set("justify-content", map[string]string{"middle": "center", "bottom": "flex-end"}[valign])
		}
	}
}

func (b *htmlBuilder) fontWeight(n *ble.Node, t ble.Theme) cssVal {
	raw := n.Value("fontWeight")
	if name := b.tokens.bound(raw, t, tokenNumber); name != "" {
		return cssVal{Text: "var(--" + name + ")", Token: name}
	}
	w := 400.0
	if s, ok := b.doc.EvalStr(n, "fontWeight", t); ok {
		switch strings.ToLower(s) {
		case "bold":
			w = 700
		case "normal":
		default:
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				w = f
			}
		}
	}
	return cssVal{Text: fmtNum(w), Num: w}
}

func (b *htmlBuilder) icon(el *htmlElem, e *ble.Expanded, r ble.Rect, t ble.Theme) {
	d, n := b.doc, e.Node
	name, _ := d.EvalStr(n, "icon", t)
	library, _ := d.EvalStr(n, "library", t)
	weight, _ := d.EvalNum(n, "weight", t)
	el.setToken("color", b.ink(n, t).val())
	ref, problem := icons.Resolve(library, name, weight)
	var drawing icons.Drawing
	found := false
	if problem == "" {
		drawing, found = ref.Drawing()
	}
	if !found {
		el.set("border", "1.5px dashed currentColor")
		return
	}
	el.Tag = "svg"
	el.attr("xmlns", "http://www.w3.org/2000/svg")
	el.attr("aria-hidden", "true")
	el.attr("viewBox", drawing.ViewBox)
	if drawing.PreserveColors {
		// Palette artwork keeps its own fills and strokes. Its currentColor, if
		// any, follows the element's color declaration set above.
	} else if drawing.Outline {
		el.attr("fill", "none")
		el.attr("stroke", "currentColor")
		el.attr("stroke-width", "2")
		el.attr("stroke-linecap", "round")
		el.attr("stroke-linejoin", "round")
	} else {
		el.attr("fill", "currentColor")
	}
	el.Inner = b.iconInner(drawing)
}

// iconInner returns artwork for one emitted instance, with fragment ids made
// unique across the export.
func (b *htmlBuilder) iconInner(drawing icons.Drawing) string {
	if !drawing.Iconify {
		return drawing.Inner
	}
	b.iconSeq++
	return rewriteXMLIDs(drawing.Inner, "i"+strconv.Itoa(b.iconSeq))
}

func (b *htmlBuilder) vector(el *htmlElem, e *ble.Expanded, r ble.Rect, t ble.Theme) {
	d, n := b.doc, e.Node
	el.Tag = "svg"
	el.attr("xmlns", "http://www.w3.org/2000/svg")
	el.attr("preserveAspectRatio", "none")
	var shape string
	switch n.Type {
	case "polygon":
		count, _ := d.EvalNum(n, "polygonCount", t)
		var pts []string
		for _, v := range ble.PolygonVertices(count, ble.Rect{W: r.W, H: r.H}) {
			pts = append(pts, fmt.Sprintf("%s,%s", fmtNum(v.X), fmtNum(v.Y)))
		}
		el.attr("viewBox", fmt.Sprintf("0 0 %s %s", fmtNum(r.W), fmtNum(r.H)))
		shape = fmt.Sprintf(`<polygon points="%s" vector-effect="non-scaling-stroke"/>`, strings.Join(pts, " "))
	default:
		geom, _ := d.EvalStr(n, "geometry", t)
		parsed, err := render.ParseSVGPath(geom)
		if err != nil || geom == "" {
			return
		}
		vb := parsed.Bounds
		if list, ok := n.Value("viewBox").([]any); ok && len(list) == 4 {
			var v [4]float64
			for i, item := range list {
				v[i], _ = ble.Number(item)
			}
			vb = ui.Rect{X: float32(v[0]), Y: float32(v[1]), W: float32(v[2]), H: float32(v[3])}
		}
		el.attr("viewBox", fmt.Sprintf("%s %s %s %s", fmtNum(float64(vb.X)), fmtNum(float64(vb.Y)), fmtNum(float64(vb.W)), fmtNum(float64(vb.H))))
		shape = fmt.Sprintf(`<path d="%s" vector-effect="non-scaling-stroke"/>`, xmlEscape(geom))
	}
	el.Inner = shape

	fill := "none"
	list := b.paints(n.Value("fill"), t)
	for i := len(list) - 1; i >= 0; i-- {
		if c, ok := b.paintColor(list[i], t); ok {
			el.Decls = append(el.Decls, cssDecl{Prop: "fill", Value: c.Text})
			fill = ""
			break
		}
	}
	if fill != "" {
		el.set("fill", fill)
	}
	b.vectorStroke(el, n, t)
}

func (b *htmlBuilder) vectorStroke(el *htmlElem, n *ble.Node, t ble.Theme) {
	list := b.paints(n.Value("stroke"), t)
	for i := len(list) - 1; i >= 0; i-- {
		c, ok := b.paintColor(list[i], t)
		if !ok {
			continue
		}
		w := b.length(n.Value("strokeWidth"), t, 1)
		if w.Num <= 0 {
			w = px(1)
		}
		el.set("stroke", c.Text)
		el.set("stroke-width", fmtNum(w.Num))
		if cap, _ := b.doc.StrokeLinecap(n, t); cap == "round" || cap == "square" {
			el.set("stroke-linecap", cap)
		}
		if join, _ := b.doc.StrokeLinejoin(n, t); join == "round" || join == "bevel" {
			el.set("stroke-linejoin", join)
		}
		return
	}
}
