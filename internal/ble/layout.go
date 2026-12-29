package ble

// layout.go implements the .ble flexbox-style layout: horizontal and
// vertical directions, padding, gap, justifyContent, alignItems,
// fixed/fit_content/fill_container sizing (with fallbacks), absolute
// children, and frame clipping flags.

import (
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Measurer measures rendered text extents so layout can size text
// nodes without depending on a UI backend.
type Measurer interface {
	MeasureText(n *Node, d *Document, t Theme, content string, wrapWidth float64, growth string) (w, h float64)
}

// sizeMode is how a width or height is set; sizeAuto is one that is not.
type sizeMode uint8

const (
	sizeAuto sizeMode = iota
	sizeFixed
	sizeFit
	sizeFill
)

func (m sizeMode) String() string { return [...]string{"auto", "fixed", "fit", "fill"}[m] }

type sizing struct {
	mode     sizeMode
	fixed    float64
	fallback float64 // for fit/fill without a valid context
	hasFB    bool
}

// parseSizing interprets a width/height value: number, $variable
// (resolved by eval to a number), or a behavior string.
func (d *Document) parseSizing(raw any, t Theme) sizing {
	if raw == nil {
		return sizing{mode: sizeAuto}
	}
	if v, err := d.Eval(raw, t); err == nil {
		if f, ok := Number(v); ok {
			return sizing{mode: sizeFixed, fixed: f}
		}
		if s, ok := v.(string); ok {
			if kw, ok := sizingKeyword(s); ok {
				return kw
			}
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				return sizing{mode: sizeFixed, fixed: f}
			}
		}
	}
	return sizing{mode: sizeAuto}
}

// sizingKeyword reads fit_content or fill_container, with the fallback size
// some carry in parentheses, as in fill_container(320).
func sizingKeyword(s string) (sizing, bool) {
	name, arg, _ := strings.Cut(s, "(")
	var kw sizing
	switch name {
	case "fit_content":
		kw.mode = sizeFit
	case "fill_container":
		kw.mode = sizeFill
	default:
		return sizing{}, false
	}
	if arg != "" {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(arg, ")"), 64); err == nil {
			kw.fallback, kw.hasFB = f, true
		}
	}
	return kw, true
}

// SizingMode classifies a node's width or height: "fixed" with its size in
// pixels, "fill" (fill_container), "fit" (fit_content) or "auto" when unset.
func (d *Document) SizingMode(n *Node, prop string, t Theme) (mode string, fixed float64) {
	s := d.parseSizing(rawOf(n, prop), t)
	return s.mode.String(), s.fixed
}

func (s sizing) resolve(available, natural float64) float64 {
	switch s.mode {
	case sizeFixed:
		return s.fixed
	case sizeFill:
		if available >= 0 {
			return available
		}
		if s.hasFB {
			return s.fallback
		}
		return natural
	case sizeAuto, sizeFit:
	}
	return natural
}

// Padding returns the node's evaluated padding as top, right, bottom, left.
func (d *Document) Padding(n *Node, t Theme) [4]float64 {
	raw, ok := n.get("padding")
	if !ok {
		return [4]float64{}
	}
	v, err := d.Eval(raw, t)
	if err != nil {
		return [4]float64{}
	}
	if f, ok := Number(v); ok {
		return [4]float64{f, f, f, f}
	}
	if list, ok := v.([]any); ok {
		vals := make([]float64, 0, 4)
		for _, item := range list {
			value, err := d.Eval(item, t)
			if err != nil {
				return [4]float64{}
			}
			f, _ := Number(value)
			vals = append(vals, f)
		}
		switch len(vals) {
		case 2:
			return [4]float64{vals[0], vals[1], vals[0], vals[1]}
		case 4:
			return [4]float64{vals[0], vals[1], vals[2], vals[3]}
		}
	}
	return [4]float64{}
}

func (d *Document) naturalSize(e *Expanded, t Theme, meas Measurer) (w, h float64) {
	n := e.Node
	switch n.Type {
	case "text":
		content, _ := d.EvalStr(n, "content", t)
		growth, _ := d.EvalStr(n, "textGrowth", t)
		// For fixed-width growth the width comes from the property;
		// measure wraps at it.
		wrap := -1.0
		if TextWraps(growth) {
			if f, ok := d.EvalNum(n, "width", t); ok {
				wrap = f
			}
		}
		return meas.MeasureText(n, d, t, content, wrap, growth)
	case "note":
		// A note with no height is as tall as its text, wrapped at its width.
		content, _ := d.EvalStr(n, "content", t)
		growth := "auto"
		wrap := -1.0
		if f, ok := d.EvalNum(n, "width", t); ok {
			growth, wrap = "fixed-width", f
		}
		return meas.MeasureText(n, d, t, content, wrap, growth)
	case "path":
		if vb, ok := n.get("viewBox"); ok {
			if list, ok := vb.([]any); ok && len(list) == 4 {
				wv, _ := Number(list[2])
				hv, _ := Number(list[3])
				return wv, hv
			}
		}
	}
	return 0, 0
}

// layoutCtx lays out one top-level layer at a time: begin starts one.
type layoutCtx struct {
	d       *Document
	meas    Measurer
	base    Theme // the document's default theme, once needed
	origins origins
	// states is what this layout knows of each layer below the root begun, by
	// Expanded.index.
	states []layoutState
}

// newLayoutCtx starts a layout pass that measures text with meas, or estimates
// it when meas is nil.
func (d *Document) newLayoutCtx(meas Measurer) *layoutCtx {
	if meas == nil {
		meas = EstimateMeasurer{}
	}
	return &layoutCtx{d: d, meas: meas, origins: origins{responsive: d.responsiveLayout()}}
}

// layoutState keeps what a layout reads and works out for one layer, which its
// ancestors ask for several times over.
type layoutState struct {
	theme         Theme
	width, height sizing
	frame         frameLayout
	// natural depends only on the node and its theme, and nested fit-content
	// frames would otherwise measure their subtree at every ancestor.
	natural Rect
	// heights are the results of heightAtWidth: most layers are asked for one
	// or two widths.
	heights [2]heightAt
	more    []heightAt

	themed, sized, absolute, framed, measured bool

	known uint8 // how many of heights are set
}

// frameLayout is how a layer arranges its children.
type frameLayout struct {
	pad            [4]float64
	layout         string
	justify, align string
	gap            float64
}

type heightAt struct{ width, height float64 }

func (s *layoutState) heightAt(width float64) (float64, bool) {
	for _, h := range s.heights[:s.known] {
		if h.width == width {
			return h.height, true
		}
	}
	for _, h := range s.more {
		if h.width == width {
			return h.height, true
		}
	}
	return 0, false
}

func (s *layoutState) keepHeight(width, height float64) float64 {
	if int(s.known) < len(s.heights) {
		s.heights[s.known] = heightAt{width, height}
		s.known++
	} else {
		s.more = append(s.more, heightAt{width, height})
	}
	return height
}

// begin readies ctx to lay out e, the root of an expansion.
func (ctx *layoutCtx) begin(e *Expanded) {
	n := 0
	var number func(e *Expanded)
	number = func(e *Expanded) {
		e.index = n
		n++
		for _, k := range e.Children {
			number(k)
		}
	}
	number(e)
	clear(ctx.states)
	ctx.states = slices.Grow(ctx.states[:0], n)[:n]
}

func (ctx *layoutCtx) state(e *Expanded) *layoutState { return &ctx.states[e.index] }

// theme is the theme ThemeAt gives, shared between layers that set no modes.
func (ctx *layoutCtx) theme(e *Expanded) Theme {
	s := ctx.state(e)
	if !s.themed {
		var t Theme
		if e.Parent != nil {
			t = ctx.theme(e.Parent)
		} else {
			if ctx.base == nil {
				ctx.base = ctx.d.DefaultTheme()
			}
			t = ctx.base
		}
		s.theme, s.themed = ctx.d.ownTheme(t, e.Node, e.Parent == nil), true
	}
	return s.theme
}

// sized is e's state with its width, height and position mode read.
func (ctx *layoutCtx) sized(e *Expanded) *layoutState {
	s := ctx.state(e)
	if !s.sized {
		n, t := e.Node, ctx.theme(e)
		s.width = ctx.d.parseSizing(rawOf(n, "width"), t)
		s.height = ctx.d.parseSizing(rawOf(n, "height"), t)
		s.absolute = e.collapsed || isAbsolute(n, ctx.d, t)
		s.sized = true
	}
	return s
}

// frame is how e arranges its children.
func (ctx *layoutCtx) frame(e *Expanded) *frameLayout {
	s := ctx.state(e)
	if !s.framed {
		n, t, f := e.Node, ctx.theme(e), &s.frame
		f.pad = ctx.d.Padding(n, t)
		f.layout = ctx.d.childLayout(n, t)
		f.gap, _ = ctx.d.EvalNum(n, "gap", t)
		f.justify, _ = ctx.d.EvalStr(n, "justifyContent", t)
		f.align, _ = ctx.d.EvalStr(n, "alignItems", t)
		s.framed = true
	}
	return &s.frame
}

// LaidOut is a document laid out with one measurer: the expanded forest, a
// box for each node and the slash-joined address of each node through
// instances.
type LaidOut struct {
	Roots []*Expanded
	Boxes Boxes

	doc *Document
	// held are the trees that have boxes: Shown.
	held map[*Expanded]bool
	// rows are the screens shown at all their sizes, by id, and shown is Roots
	// with their copies among them, nil when there are none.
	rows  map[string]*row
	shown []*Expanded
	// layers is the top-level document node each root expands.
	layers []*Node
}

// Layout resolves boxes for the full expanded forest. A nil measurer
// estimates text extents.
func (d *Document) Layout(meas Measurer) *LaidOut {
	return d.Relayout(meas, nil, nil)
}

// Relayout is Layout that keeps prev's expansion and boxes of every top-level
// layer not in edited. prev must have been laid out from this document with
// the same measurer, and nothing but those layers' own content may have
// changed since: no variable, theme or library, and no component used outside
// edited.
func (d *Document) Relayout(meas Measurer, prev *LaidOut, edited map[*Node]bool) *LaidOut {
	ctx := d.newLayoutCtx(meas)
	l := &LaidOut{doc: d, held: make(map[*Expanded]bool, len(d.Children))}
	l.Boxes.of = l
	var kept map[*Node]*Expanded
	if prev != nil {
		kept = make(map[*Node]*Expanded, len(prev.layers))
		for i, n := range prev.layers {
			if e := prev.Roots[i]; !edited[n] && prev.rows[n.ID] == nil {
				kept[n] = e
			}
		}
	}
	var allSizes []int // the places in Roots of the screens shown at all sizes
	for _, c := range d.Children {
		if d.ShowsAllSizes(c.ID) {
			allSizes = append(allSizes, len(l.Roots))
			l.Roots, l.layers = append(l.Roots, nil), append(l.layers, c)
			continue
		}
		e, ok := kept[c]
		if !ok {
			if e = ctx.expand(c); e == nil {
				continue
			}
			ctx.layoutTop(e)
			e.settle()
		}
		l.Roots, l.layers = append(l.Roots, e), append(l.layers, c)
		l.held[e] = true
	}
	if len(allSizes) > 0 {
		ctx.layoutRows(l, prev, edited, allSizes)
	}
	return l
}

// settle gives e, a root just laid out, and its descendants their root and
// paths.
func (e *Expanded) settle() {
	size := 0
	var measure func(e *Expanded, prefix int)
	measure = func(e *Expanded, prefix int) {
		n := prefix + len(e.Node.ID)
		size += n
		for _, k := range e.Children {
			measure(k, n+1)
		}
	}
	measure(e, 0)
	// The paths of a layer are cut from one string.
	var all strings.Builder
	all.Grow(size)
	root := e
	var walk func(e *Expanded, prefix string)
	walk = func(e *Expanded, prefix string) {
		start := all.Len()
		if prefix != "" {
			all.WriteString(prefix)
			all.WriteByte('/')
		}
		all.WriteString(e.Node.ID)
		e.path, e.root = all.String()[start:], root
		for _, k := range e.Children {
			walk(k, e.path)
		}
	}
	walk(e, "")
}

// Path is the slash-joined address of e through instances. It belongs to the
// node, so it answers for one from an earlier layout too.
func (e *Expanded) Path() string {
	if e == nil {
		return ""
	}
	return e.path
}

// Name returns the node's name property, or its id when unset.
func (e *Expanded) Name() string {
	if name := e.Node.Str("name"); name != "" {
		return name
	}
	return e.Node.ID
}

// ByPath returns the expanded node whose Path is path, or nil. Unlike Find it
// does not accept a bare id or an instance's descendant key.
func (l *LaidOut) ByPath(path string) *Expanded {
	// Of two with one path, the last in document order answers.
	for i := len(l.Roots) - 1; i >= 0; i-- {
		if e := l.Roots[i].byPath(path); e != nil {
			return e
		}
	}
	return nil
}

func (e *Expanded) byPath(path string) *Expanded {
	below, ok := strings.CutPrefix(path, e.path)
	if !ok {
		return nil
	}
	if strings.HasPrefix(below, "/") {
		for i := len(e.Children) - 1; i >= 0; i-- {
			if k := e.Children[i].byPath(path); k != nil {
				return k
			}
		}
	}
	if below == "" {
		return e
	}
	return nil
}

// Screen reports whether e is a screen of the design: a top-level frame, or
// instance of one, that is not a component's origin.
func (e *Expanded) Screen() bool {
	return e.Parent == nil && e.Node.Type == "frame" && !e.Node.Reusable()
}

// Layers is the top-level document node each of Roots expands, in order.
func (l *LaidOut) Layers() []*Node { return l.layers }

// Paths iterates every slash-joined path and the expanded node ByPath finds
// for it.
func (l *LaidOut) Paths() iter.Seq2[string, *Expanded] {
	return func(yield func(string, *Expanded) bool) {
		l.each(func(e *Expanded) bool { return l.ByPath(e.path) != e || yield(e.path, e) })
	}
}

// each calls fn on every expanded node in document order until it returns
// false.
func (l *LaidOut) each(fn func(e *Expanded) bool) {
	var walk func(e *Expanded) bool
	walk = func(e *Expanded) bool {
		if !fn(e) {
			return false
		}
		for _, k := range e.Children {
			if !walk(k) {
				return false
			}
		}
		return true
	}
	for _, e := range l.Roots {
		if !walk(e) {
			return
		}
	}
}

// Find resolves id: a document node's id, or a path through an instance such
// as "card-1/nested-button/label" (the keys of its descendants map, led by the
// instance id). A path from the top-level node down also works.
func (l *LaidOut) Find(id string) *Expanded {
	head, rest, nested := strings.Cut(id, "/")
	n := l.doc.FindLocal(head)
	if n == nil {
		return l.ByPath(id)
	}
	e := l.expandedNode(n)
	if !nested || e == nil {
		return e
	}
	for seg := range strings.SplitSeq(rest, "/") {
		if e = nearestDescendant(e, seg); e == nil {
			return l.ByPath(id)
		}
	}
	return e
}

func (l *LaidOut) expandedNode(n *Node) *Expanded {
	var hit *Expanded
	var walk func(e *Expanded)
	walk = func(e *Expanded) {
		if hit != nil {
			return
		}
		// Source stands for n where a breakpoint laid out a copy of it.
		if e.Node == n || (e.Ref == nil && e.Source == n) || (n.Type == "ref" && e.Ref == n && (e.Parent == nil || e.Parent.Ref != n)) {
			hit = e
			return
		}
		for _, k := range e.Children {
			walk(k)
		}
	}
	for _, r := range l.Roots {
		walk(r)
	}
	return hit
}

func nearestDescendant(e *Expanded, id string) *Expanded {
	level := e.Children
	for len(level) > 0 {
		var next []*Expanded
		for _, k := range level {
			if k.Node.ID == id {
				return k
			}
			next = append(next, k.Children...)
		}
		level = next
	}
	return nil
}

// Bounds returns the union of the boxes of what is shown at the top level, or
// false when there is nothing.
func (l *LaidOut) Bounds() (Rect, bool) {
	boxes := make([]Rect, 0, len(l.Shown()))
	for _, e := range l.Shown() {
		if b, ok := l.Boxes.Get(e); ok {
			boxes = append(boxes, b)
		}
	}
	return UnionAll(boxes...)
}

// expand is the tree layout draws for n: instances expanded and scripts run.
func (ctx *layoutCtx) expand(n *Node) *Expanded {
	return ctx.d.expand(&ctx.origins, n, func(s *Node) ([]*Node, error) { return ctx.d.scriptKids(s, ctx.meas) })
}

// expandAuthored is the tree for n with instances expanded but scripts not
// run, so a script layer has no children.
func (d *Document) expandAuthored(n *Node) *Expanded {
	var o origins
	return d.expand(&o, n, func(*Node) ([]*Node, error) { return nil, nil })
}

// expand expands n; scriptKids generates a script layer's children, which are
// not stored in the document.
func (d *Document) expand(o *origins, n *Node, scriptKids func(*Node) ([]*Node, error)) *Expanded {
	// A section is canvas arrangement, not artwork: it is not laid out.
	if n.Type == SectionType {
		return nil
	}
	// The layers a script generates are not the document's, and breakpoints
	// do not reach them.
	local := n.doc == d
	shown := n
	if props := o.responsive.overrides[n.ID]; props != nil && local {
		shown = n.overridden(props)
	}
	var e *Expanded
	if n.Type == "ref" {
		if e = o.expandRef(d, shown); e == nil {
			return nil
		}
		if shown != n {
			e.rebind(shown, n)
		}
	} else {
		e = &Expanded{Node: shown, Source: n}
		kids := shown.children
		if n.Type == "script" {
			kids, e.ScriptError = scriptKids(shown)
		}
		for _, c := range kids {
			ce := d.expand(o, c, scriptKids)
			if ce == nil {
				continue
			}
			ce.Parent = e
			e.Children = append(e.Children, ce)
		}
	}
	if local && o.responsive.hideable[n.ID] {
		enabled, ok := d.EvalBool(e.Node, "enabled", d.NodeTheme(n))
		e.collapsed = ok && !enabled
	}
	return e
}

// ThemeAt resolves the effective theme for an expanded node by walking
// its expanded ancestry (instances keep origin-side theme contexts).
func (d *Document) ThemeAt(e *Expanded) Theme {
	var chain []*Node
	for p := e; p != nil; p = p.Parent {
		chain = append(chain, p.Node)
	}
	return d.themeAlong(chain)
}

// themeAlong is the theme at the first of chain, a node and its ancestors up
// to the top-level layer: the document's default, then each node's `theme`
// from the top down, then the top-level layer's FrameThemes.
func (d *Document) themeAlong(chain []*Node) Theme {
	t := d.DefaultTheme()
	for i, n := range slices.Backward(chain) {
		d.applyTheme(t, n, i == len(chain)-1)
	}
	return t
}

// applyTheme sets the modes n chooses for itself and its subtree; at the top
// level that includes the modes the view shows the layer in.
func (d *Document) applyTheme(t Theme, n *Node, top bool) {
	if tm, ok := n.Value("theme").(map[string]any); ok {
		for k, v := range tm {
			if s, ok := v.(string); ok {
				t[k] = s
			}
		}
	}
	if top {
		maps.Copy(t, d.FrameThemes[n.ID])
	}
}

// ThemeCache memoises ThemeAt for one pass over an expanded tree (layout or a
// paint). Build a fresh cache per pass: it does not observe edits to the
// document or its theme selection.
type ThemeCache struct {
	d      *Document
	base   Theme
	themes map[*Expanded]Theme
}

// NewThemeCache returns a ThemeCache for one layout or paint pass over the
// document.
func (d *Document) NewThemeCache() *ThemeCache {
	return &ThemeCache{d: d, base: d.DefaultTheme(), themes: map[*Expanded]Theme{}}
}

// At returns the same theme ThemeAt would. Nodes that set no modes share
// their parent's map, so callers must not modify the result.
func (c *ThemeCache) At(e *Expanded) Theme {
	if t, ok := c.themes[e]; ok {
		return t
	}
	t := c.base
	top := e.Parent == nil
	if !top {
		t = c.At(e.Parent)
	}
	t = c.d.ownTheme(t, e.Node, top)
	c.themes[e] = t
	return t
}

// ownTheme is the theme at n inside theme t: t itself unless n sets modes or,
// for a top-level layer, its frame shows it in some.
func (d *Document) ownTheme(t Theme, n *Node, top bool) Theme {
	if _, ok := n.get("theme"); !ok && (!top || len(d.FrameThemes[n.ID]) == 0) {
		return t
	}
	own := maps.Clone(t)
	d.applyTheme(own, n, top)
	return own
}

func (ctx *layoutCtx) layoutTop(e *Expanded) {
	ctx.begin(e)
	ctx.placeTop(e)
}

// placeTop lays out e, the root ctx has begun.
func (ctx *layoutCtx) placeTop(e *Expanded) {
	x := e.Node.NumOr("x", 0)
	y := e.Node.NumOr("y", 0)
	w, h := ctx.resolveSize(e, -1, -1)
	e.box = Rect{X: x, Y: y, W: w, H: h}
	ctx.layoutChildren(e)
}

func (ctx *layoutCtx) resolveSize(e *Expanded, availW, availH float64) (w, h float64) {
	n := e.Node
	s := ctx.sized(e)
	ws, hs := s.width, s.height

	var natural Rect
	if n.Type == "group" {
		// A group's own size ignores its children's natural box.
		nw, nh := ctx.d.naturalSize(e, s.theme, ctx.meas)
		natural = Rect{W: nw, H: nh}
	} else {
		natural = ctx.natural(e)
	}
	auto := sizeFit
	if n.Type != "frame" {
		// Text and notes without an explicit size take their measured size.
		// Absent width/height on a raw rectangle means 0 per schema
		// literalness, as it does for anything with no natural size.
		if n.Type != "text" && n.Type != "note" || natural.W == 0 && natural.H == 0 {
			auto = sizeFixed
		}
	}
	if ws.mode == sizeAuto {
		ws.mode = auto
	}
	if hs.mode == sizeAuto {
		hs.mode = auto
	}
	w = ws.resolve(availW, natural.W)
	natural.H = ctx.heightAtWidth(e, w, natural.H)
	h = hs.resolve(availH, natural.H)
	return w, h
}

func (ctx *layoutCtx) natural(e *Expanded) Rect {
	s := ctx.state(e)
	if !s.measured {
		s.natural, s.measured = ctx.measureNatural(e), true
	}
	return s.natural
}

func (ctx *layoutCtx) measureNatural(e *Expanded) Rect {
	n := e.Node
	if n.Type != "frame" && n.Type != "group" {
		nw, nh := ctx.d.naturalSize(e, ctx.theme(e), ctx.meas)
		return Rect{W: nw, H: nh}
	}
	if len(e.Children) == 0 {
		return Rect{W: 0, H: 0}
	}
	f := ctx.frame(e)
	horizontal := f.layout == "horizontal"

	var maxW, maxH float64
	var sumMain float64
	flow := 0
	for _, k := range e.Children {
		if ctx.sized(k).absolute {
			continue
		}
		flow++
		kw, kh := ctx.naturalChildSize(k)
		if horizontal {
			sumMain += kw
			if kh > maxH {
				maxH = kh
			}
		} else {
			sumMain += kh
			if kw > maxW {
				maxW = kw
			}
		}
	}
	if flow > 1 {
		sumMain += f.gap * float64(flow-1)
	}
	cw, ch := maxW, maxH
	if horizontal {
		cw = sumMain
	} else {
		ch = sumMain
	}
	return Rect{W: cw + f.pad[1] + f.pad[3], H: ch + f.pad[0] + f.pad[2]}
}

// naturalChildSize measures a child without layout context (used for
// fit_content parents and un-laid-out groups).
func (ctx *layoutCtx) naturalChildSize(e *Expanded) (w, h float64) {
	s := ctx.sized(e)
	nat := ctx.natural(e)
	return s.width.resolve(-1, nat.W), s.height.resolve(-1, nat.H)
}

func isAbsolute(n *Node, d *Document, t Theme) bool {
	v, ok := d.EvalStr(n, "layoutPosition", t)
	return ok && v == "absolute"
}

// childLayout is how n places its children: horizontal, vertical or none.
// Groups and scripts leave every child where it says it is.
func (d *Document) childLayout(n *Node, t Theme) string {
	if n.Type == "group" || n.Type == "script" {
		return "none"
	}
	if layout, _ := d.EvalStr(n, "layout", t); layout != "" {
		return layout
	}
	return "horizontal"
}

// TextWraps reports whether text with this textGrowth wraps at its width.
func TextWraps(growth string) bool {
	return growth == "fixed-width" || growth == "fixed-width-height"
}

func (ctx *layoutCtx) layoutChildren(e *Expanded) {
	if len(e.Children) == 0 {
		return
	}
	box := e.box
	f := ctx.frame(e)
	pad, gap := f.pad, f.gap
	cx, cy := box.X+pad[3], box.Y+pad[0]
	cw, ch := box.W-pad[1]-pad[3], box.H-pad[0]-pad[2]
	if cw < 0 {
		cw = 0
	}
	if ch < 0 {
		ch = 0
	}
	content := Rect{X: cx, Y: cy, W: cw, H: ch}
	horizontal := f.layout == "horizontal"
	noLayout := f.layout == "none"

	flow := 0
	for _, k := range e.Children {
		if k.collapsed {
			ctx.collapse(k, content.X, content.Y)
			ctx.sized(k)
			continue
		}
		if noLayout || ctx.sized(k).absolute {
			ctx.layoutAbsolute(k, box, content)
			continue
		}
		flow++
	}
	if flow == 0 {
		return
	}

	type item struct {
		e  *Expanded
		s  *layoutState
		mw float64
		cw float64
	}
	var few [16]item
	items := few[:0]
	if flow > len(few) {
		items = make([]item, 0, flow)
	}
	var fixedMain, fillWeight float64
	for _, k := range e.Children {
		s := ctx.state(k)
		if s.absolute {
			continue
		}
		main := s.height
		if horizontal {
			main = s.width
		}
		it := item{e: k, s: s}
		if main.mode == sizeFill {
			fillWeight++
			it.mw = -1 // resolved after remaining space is known
		} else {
			mw, mh := ctx.resolveFlowSize(k, horizontal, cw, ch)
			if horizontal {
				it.mw, it.cw = mw, mh
			} else {
				it.cw, it.mw = mw, mh
			}
			fixedMain += it.mw
		}
		items = append(items, it)
	}
	gaps := gap * float64(flow-1)
	avail := cw
	if !horizontal {
		avail = ch
	}
	remaining := avail - gaps - fixedMain
	if remaining < 0 {
		remaining = 0
	}
	fillShare := 0.0
	if fillWeight > 0 {
		fillShare = remaining / fillWeight
	}
	var usedMain float64
	for i := range items {
		if items[i].mw < 0 {
			items[i].mw = fillShare
		}
		usedMain += items[i].mw
	}
	usedMain += gaps

	extra := avail - usedMain
	start := content.X
	gapBonus := 0.0
	if !horizontal {
		start = content.Y
	}
	switch f.justify {
	case "center":
		start += extra / 2
	case "end":
		start += extra
	case "space_between":
		if len(items) > 1 {
			gapBonus = extra / float64(len(items)-1)
		}
	case "space_around":
		if len(items) > 0 {
			gapBonus = extra / float64(len(items))
			start += gapBonus / 2
		}
	}

	cursor := start
	for i := range items {
		it := &items[i]
		cross := it.cw
		crossAvail, cs, crossPos := ch, it.s.height, content.Y
		if !horizontal {
			crossAvail, cs, crossPos = cw, it.s.width, content.X
		}
		if cs.mode == sizeFill {
			cross = crossAvail
		} else if cross <= 0 || cs.mode == sizeAuto {
			mw, mh := ctx.resolveFlowSize(it.e, horizontal, cw, ch)
			if horizontal {
				cross = mh
			} else {
				cross = mw
			}
		}
		if horizontal && cs.mode != sizeFixed && cs.mode != sizeFill {
			cross = ctx.heightAtWidth(it.e, it.mw, cross)
		}
		switch f.align {
		case "center":
			crossPos += (crossAvail - cross) / 2
		case "end":
			crossPos += crossAvail - cross
		}
		if horizontal {
			it.e.box = Rect{X: cursor, Y: crossPos, W: it.mw, H: cross}
		} else {
			it.e.box = Rect{X: crossPos, Y: cursor, W: cross, H: it.mw}
		}
		ctx.layoutChildren(it.e)
		cursor += it.mw + gap + gapBonus
	}
}

// collapse gives a hidden layer and everything in it an empty box, so that
// none of them takes space or is measured against another.
func (ctx *layoutCtx) collapse(e *Expanded, x, y float64) {
	e.box = Rect{X: x, Y: y}
	for _, k := range e.Children {
		ctx.collapse(k, x, y)
	}
}

// layoutAbsolute places an absolutely-positioned child relative to the
// parent's top-left corner (fill_container still measures against the
// padded content box).
func (ctx *layoutCtx) layoutAbsolute(e *Expanded, box, content Rect) {
	n := e.Node
	x := n.NumOr("x", 0)
	y := n.NumOr("y", 0)
	w, h := ctx.resolveSize(e, content.W, content.H)
	e.box = Rect{X: box.X + x, Y: box.Y + y, W: w, H: h}
	ctx.layoutChildren(e)
}

// resolveFlowSize resolves a flow child's (width,height) where fill on
// the main axis is handled by the caller (its mode is sizeFill).
func (ctx *layoutCtx) resolveFlowSize(e *Expanded, horizontal bool, cw, ch float64) (w, h float64) {
	s := ctx.sized(e)
	nat := ctx.natural(e)
	// Along the main axis a fill has no space to take here.
	if horizontal {
		cw = -1
	} else {
		ch = -1
	}
	w = s.width.resolve(cw, nat.W)
	h = s.height.resolve(ch, ctx.heightAtWidth(e, w, nat.H))
	return w, h
}

// heightAtWidth is e's fit height once its width is known. Wrapping text
// takes more lines when narrower, and so does a frame holding it, whose
// natural height was measured with every child at its own natural width.
// fallback is that width-free height.
func (ctx *layoutCtx) heightAtWidth(e *Expanded, width, fallback float64) float64 {
	n := e.Node
	if n.Type == "text" {
		return ctx.textHeightAtWidth(e, width, fallback)
	}
	if n.Type != "frame" || width <= 0 || len(e.Children) == 0 {
		return fallback
	}
	f := ctx.frame(e)
	if f.layout == "none" {
		return fallback
	}
	s := ctx.state(e)
	if h, ok := s.heightAt(width); ok {
		return h
	}
	vertical := f.layout == "vertical"
	cw := max(width-f.pad[1]-f.pad[3], 0)
	var fixedW float64
	flow, fills := 0, 0
	for _, k := range e.Children {
		ks := ctx.sized(k)
		if ks.absolute {
			continue
		}
		flow++
		if ks.width.mode != sizeFill {
			fixedW += ks.width.resolve(-1, ctx.natural(k).W)
		} else if !vertical {
			fills++
		}
	}
	gaps := f.gap * float64(max(flow-1, 0))
	share := 0.0
	if fills > 0 {
		share = max(cw-gaps-fixedW, 0) / float64(fills)
	}
	var content float64
	for _, k := range e.Children {
		ks := ctx.state(k)
		if ks.absolute {
			continue
		}
		nat := ctx.natural(k)
		var w float64
		switch {
		case ks.width.mode != sizeFill:
			w = ks.width.resolve(-1, nat.W)
		case vertical:
			w = cw
		default:
			w = share
		}
		kh := ks.height.resolve(-1, ctx.heightAtWidth(k, w, nat.H))
		if vertical {
			content += kh
		} else {
			content = max(content, kh)
		}
	}
	if vertical {
		content += gaps
	}
	return s.keepHeight(width, content+f.pad[0]+f.pad[2])
}

// Fixed-width text needs its final layout width to measure wrapped height.
func (ctx *layoutCtx) textHeightAtWidth(e *Expanded, width, fallback float64) float64 {
	if width <= 0 {
		return fallback
	}
	t := ctx.theme(e)
	growth, _ := ctx.d.EvalStr(e.Node, "textGrowth", t)
	if !TextWraps(growth) {
		return fallback
	}
	s := ctx.state(e)
	if h, ok := s.heightAt(width); ok {
		return h
	}
	content, _ := ctx.d.EvalStr(e.Node, "content", t)
	_, height := ctx.meas.MeasureText(e.Node, ctx.d, t, content, width, growth)
	return s.keepHeight(width, height)
}

func rawOf(n *Node, key string) any {
	v, _ := n.get(key)
	return v
}

// EstimateMeasurer is a Measurer that estimates text extents from font size
// and content length, for contexts without a text engine.
type EstimateMeasurer struct{}

// MeasureText takes each character as 0.55 em wide and each line as 1.2 em
// tall, wrapping at wrap when growth wraps.
func (EstimateMeasurer) MeasureText(n *Node, d *Document, t Theme, content string, wrap float64, growth string) (w, h float64) {
	fs := d.FontSize(n, t)
	pad := 0.0
	if n.Type == "note" {
		// Notes set 13px text inside 8px of padding.
		fs, pad = 13, 16
		wrap -= pad
	}
	wraps := TextWraps(growth) && wrap > 0
	lines := 0
	for line := range strings.SplitSeq(content, "\n") {
		lw := float64(utf8.RuneCountInString(line)) * fs * 0.55
		lines++
		if wraps {
			lines += int(lw / wrap)
			lw = min(lw, wrap)
		}
		w = max(w, lw)
	}
	return w + pad, float64(lines)*fs*1.2 + pad
}
