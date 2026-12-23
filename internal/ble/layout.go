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

type sizing struct {
	mode     string // "fixed" | "fit" | "fill"
	fixed    float64
	fallback float64 // for fit/fill without a valid context
	hasFB    bool
}

// parseSizing interprets a width/height value: number, $variable
// (resolved by eval to a number), or a behavior string.
func (d *Document) parseSizing(raw any, t Theme) sizing {
	if raw == nil {
		return sizing{mode: "auto"}
	}
	if v, err := d.Eval(raw, t); err == nil {
		if f, ok := Number(v); ok {
			return sizing{mode: "fixed", fixed: f}
		}
		if s, ok := v.(string); ok {
			if kw, ok := sizingKeyword(s); ok {
				return kw
			}
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				return sizing{mode: "fixed", fixed: f}
			}
		}
	}
	return sizing{mode: "auto"}
}

// sizingKeyword reads fit_content or fill_container, with the fallback size
// some carry in parentheses, as in fill_container(320).
func sizingKeyword(s string) (sizing, bool) {
	name, arg, _ := strings.Cut(s, "(")
	var kw sizing
	switch name {
	case "fit_content":
		kw.mode = "fit"
	case "fill_container":
		kw.mode = "fill"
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
	return s.mode, s.fixed
}

func (s sizing) resolve(available, natural float64) float64 {
	switch s.mode {
	case "fixed":
		return s.fixed
	case "fill":
		if available >= 0 {
			return available
		}
		if s.hasFB {
			return s.fallback
		}
		return natural
	case "fit":
		return natural
	default:
		return natural
	}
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

// layoutCtx is one layout pass: the boxes it has placed and what it has
// measured on the way. Build it with newLayoutCtx.
type layoutCtx struct {
	d      *Document
	meas   Measurer
	boxes  map[*Expanded]Rect
	themes *ThemeCache
	// naturals memoises natural: it depends only on the node and its theme,
	// and nested fit-content frames would otherwise re-measure their subtree
	// at every ancestor.
	naturals map[*Expanded]Rect
	// heights memoises heightAtWidth for frames.
	heights map[sizedNode]float64
}

// newLayoutCtx starts a layout pass that measures text with meas, or estimates
// it when meas is nil.
func (d *Document) newLayoutCtx(meas Measurer) *layoutCtx {
	if meas == nil {
		meas = EstimateMeasurer{}
	}
	return &layoutCtx{d: d, meas: meas, boxes: map[*Expanded]Rect{}, themes: d.NewThemeCache(), naturals: map[*Expanded]Rect{}, heights: map[sizedNode]float64{}}
}

type sizedNode struct {
	e     *Expanded
	width float64
}

// LaidOut is a document laid out with one measurer: the expanded forest, a
// box for each node and the slash-joined address of each node through
// instances.
type LaidOut struct {
	Roots []*Expanded
	Boxes map[*Expanded]Rect

	doc    *Document
	byPath map[string]*Expanded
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
	l := &LaidOut{doc: d, byPath: map[string]*Expanded{}}
	var kept map[*Node]*Expanded
	if prev != nil {
		// Start from prev's maps, less the layers laid out anew.
		ctx.boxes, l.byPath = maps.Clone(prev.Boxes), maps.Clone(prev.byPath)
		present := make(map[*Node]bool, len(d.Children))
		for _, c := range d.Children {
			present[c] = true
		}
		var drop func(e *Expanded)
		drop = func(e *Expanded) {
			delete(ctx.boxes, e)
			delete(l.byPath, e.path)
			for _, k := range e.Children {
				drop(k)
			}
		}
		kept = make(map[*Node]*Expanded, len(prev.layers))
		for i, n := range prev.layers {
			if edited[n] || !present[n] {
				drop(prev.Roots[i])
			} else {
				kept[n] = prev.Roots[i]
			}
		}
	}
	l.Boxes = ctx.boxes
	var index func(e *Expanded, prefix string)
	index = func(e *Expanded, prefix string) {
		path := prefix + e.Node.ID
		l.byPath[path] = e
		e.path = path
		for _, k := range e.Children {
			index(k, path+"/")
		}
	}
	for _, c := range d.Children {
		if e, ok := kept[c]; ok {
			l.Roots, l.layers = append(l.Roots, e), append(l.layers, c)
			continue
		}
		e := ctx.expand(c)
		if e == nil {
			continue
		}
		l.Roots, l.layers = append(l.Roots, e), append(l.layers, c)
		ctx.layoutTop(e)
		index(e, "")
	}
	return l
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
func (l *LaidOut) ByPath(path string) *Expanded { return l.byPath[path] }

// Screen reports whether e is a screen of the design: a top-level frame, or
// instance of one, that is not a component's origin.
func (e *Expanded) Screen() bool {
	return e.Parent == nil && e.Node.Type == "frame" && !e.Node.Reusable()
}

// Layers is the top-level document node each of Roots expands, in order.
func (l *LaidOut) Layers() []*Node { return l.layers }

// Paths iterates every slash-joined path and its expanded node.
func (l *LaidOut) Paths() iter.Seq2[string, *Expanded] { return maps.All(l.byPath) }

// Find resolves id: a document node's id, or a path through an instance such
// as "card-1/nested-button/label" (the keys of its descendants map, led by the
// instance id). A path from the top-level node down also works.
func (l *LaidOut) Find(id string) *Expanded {
	head, rest, nested := strings.Cut(id, "/")
	n := l.doc.FindLocal(head)
	if n == nil {
		return l.byPath[id]
	}
	e := l.expandedNode(n)
	if !nested || e == nil {
		return e
	}
	for seg := range strings.SplitSeq(rest, "/") {
		if e = nearestDescendant(e, seg); e == nil {
			return l.byPath[id]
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
		if e.Node == n || (n.Type == "ref" && e.Ref == n && (e.Parent == nil || e.Parent.Ref != n)) {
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

// Bounds returns the union of the top-level layers' boxes, or false when
// there are none.
func (l *LaidOut) Bounds() (Rect, bool) {
	boxes := make([]Rect, 0, len(l.Roots))
	for _, e := range l.Roots {
		if b, ok := l.Boxes[e]; ok {
			boxes = append(boxes, b)
		}
	}
	return UnionAll(boxes...)
}

// expand is the tree layout draws for n: instances expanded and scripts run.
func (ctx *layoutCtx) expand(n *Node) *Expanded {
	return ctx.d.expand(n, func(s *Node) ([]*Node, error) { return ctx.d.scriptKids(s, ctx.meas) })
}

// expandAuthored is the tree for n with instances expanded but scripts not
// run, so a script layer has no children.
func (d *Document) expandAuthored(n *Node) *Expanded {
	return d.expand(n, func(*Node) ([]*Node, error) { return nil, nil })
}

// expand expands n; scriptKids generates a script layer's children, which are
// not stored in the document.
func (d *Document) expand(n *Node, scriptKids func(*Node) ([]*Node, error)) *Expanded {
	// A section is canvas arrangement, not artwork: it is not laid out.
	if n.Type == SectionType {
		return nil
	}
	if n.Type == "ref" {
		return d.expandRef(n)
	}
	e := &Expanded{Node: n, Source: n}
	kids := n.children
	if n.Type == "script" {
		kids, e.ScriptError = scriptKids(n)
	}
	for _, c := range kids {
		ce := d.expand(c, scriptKids)
		if ce == nil {
			continue
		}
		ce.Parent = e
		e.Children = append(e.Children, ce)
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
	if _, ok := e.Node.get("theme"); ok || top && len(c.d.FrameThemes[e.Node.ID]) > 0 {
		t = maps.Clone(t)
		c.d.applyTheme(t, e.Node, top)
	}
	c.themes[e] = t
	return t
}

func (ctx *layoutCtx) layoutTop(e *Expanded) {
	t := ctx.themes.At(e)
	x := e.Node.NumOr("x", 0)
	y := e.Node.NumOr("y", 0)
	w, h := ctx.resolveSize(e, t, -1, -1)
	ctx.boxes[e] = Rect{X: x, Y: y, W: w, H: h}
	ctx.layoutChildren(e, t)
}

func (ctx *layoutCtx) resolveSize(e *Expanded, t Theme, availW, availH float64) (w, h float64) {
	n := e.Node
	ws := ctx.d.parseSizing(rawOf(n, "width"), t)
	hs := ctx.d.parseSizing(rawOf(n, "height"), t)

	var natural Rect
	if n.Type == "group" {
		// A group's own size ignores its children's natural box.
		nw, nh := ctx.d.naturalSize(e, t, ctx.meas)
		natural = Rect{W: nw, H: nh}
	} else {
		natural = ctx.natural(e, t)
	}
	wAuto, hAuto := "fit", "fit"
	if n.Type != "frame" {
		wAuto, hAuto = "fixed", "fixed"
		if n.Type == "text" || n.Type == "note" {
			// Text and notes without an explicit size take their measured size.
			wAuto, hAuto = "fit", "fit"
		}
		// Text that measures nothing is sized like a shape: an absent width
		// or height is 0, as the file says it literally.
		if natural.W == 0 && natural.H == 0 {
			wAuto, hAuto = "fixed", "fixed"
		}
	}
	wMode, hMode := ws.mode, hs.mode
	if wMode == "auto" {
		wMode = wAuto
	}
	if hMode == "auto" {
		hMode = hAuto
	}
	ws.mode, hs.mode = wMode, hMode
	w = ws.resolve(availW, natural.W)
	natural.H = ctx.heightAtWidth(e, t, w, natural.H)
	h = hs.resolve(availH, natural.H)
	return w, h
}

func (ctx *layoutCtx) natural(e *Expanded, t Theme) Rect {
	if r, ok := ctx.naturals[e]; ok {
		return r
	}
	r := ctx.measureNatural(e, t)
	ctx.naturals[e] = r
	return r
}

func (ctx *layoutCtx) measureNatural(e *Expanded, t Theme) Rect {
	n := e.Node
	if n.Type != "frame" && n.Type != "group" {
		nw, nh := ctx.d.naturalSize(e, t, ctx.meas)
		return Rect{W: nw, H: nh}
	}
	if len(e.Children) == 0 {
		return Rect{W: 0, H: 0}
	}
	pad := ctx.d.Padding(n, t)
	layout, _ := ctx.d.EvalStr(n, "layout", t)
	if layout == "" {
		layout = "horizontal"
	}
	gap, _ := ctx.d.EvalNum(n, "gap", t)

	var maxW, maxH float64
	var sumMain float64
	flow := 0
	for _, k := range e.Children {
		kt := ctx.themes.At(k)
		if isAbsolute(k.Node, ctx.d, kt) {
			continue
		}
		flow++
		kw, kh := ctx.naturalChildSize(k, kt)
		if layout == "horizontal" {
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
		sumMain += gap * float64(flow-1)
	}
	cw, ch := maxW, maxH
	if layout == "horizontal" {
		cw = sumMain
	} else {
		ch = sumMain
	}
	return Rect{W: cw + pad[1] + pad[3], H: ch + pad[0] + pad[2]}
}

// naturalChildSize measures a child without layout context (used for
// fit_content parents and un-laid-out groups).
func (ctx *layoutCtx) naturalChildSize(e *Expanded, t Theme) (w, h float64) {
	n := e.Node
	ws := ctx.d.parseSizing(rawOf(n, "width"), t)
	hs := ctx.d.parseSizing(rawOf(n, "height"), t)
	nat := ctx.natural(e, t)
	return ws.resolve(-1, nat.W), hs.resolve(-1, nat.H)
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

func (ctx *layoutCtx) layoutChildren(e *Expanded, t Theme) {
	box := ctx.boxes[e]
	n := e.Node
	pad := ctx.d.Padding(n, t)
	layout := ctx.d.childLayout(n, t)
	justify, _ := ctx.d.EvalStr(n, "justifyContent", t)
	align, _ := ctx.d.EvalStr(n, "alignItems", t)
	gap, _ := ctx.d.EvalNum(n, "gap", t)
	content := box.Inset(pad)
	cw, ch := content.W, content.H
	horizontal := layout == "horizontal"
	noLayout := layout == "none"

	var flow, abs []*Expanded
	for _, k := range e.Children {
		kt := ctx.themes.At(k)
		if noLayout || isAbsolute(k.Node, ctx.d, kt) {
			abs = append(abs, k)
			continue
		}
		flow = append(flow, k)
	}

	for _, k := range abs {
		ctx.layoutAbsolute(k, ctx.themes.At(k), box, content)
	}
	if len(flow) == 0 {
		return
	}

	type item struct {
		e  *Expanded
		t  Theme
		mw float64
		cw float64
	}
	items := make([]item, len(flow))
	var fixedMain float64
	fills := 0
	for i, k := range flow {
		kt := ctx.themes.At(k)
		ws := ctx.d.parseSizing(rawOf(k.Node, "width"), kt)
		hs := ctx.d.parseSizing(rawOf(k.Node, "height"), kt)
		mainIsW := horizontal
		var ms sizing
		if mainIsW {
			ms = ws
		} else {
			ms = hs
		}
		it := item{e: k, t: kt}
		if ms.mode == "fill" {
			fills++
			it.mw = -1 // resolved after remaining space is known
		} else {
			mw, mh := ctx.resolveFlowSize(k, kt, horizontal, cw, ch)
			if mainIsW {
				it.mw, it.cw = mw, mh
			} else {
				it.cw, it.mw = mw, mh
			}
			fixedMain += it.mw
		}
		items[i] = it
	}
	gaps := gap * float64(len(flow)-1)
	avail := cw
	if !horizontal {
		avail = ch
	}
	remaining := avail - gaps - fixedMain
	if remaining < 0 {
		remaining = 0
	}
	fillShare := 0.0
	if fills > 0 {
		fillShare = remaining / float64(fills)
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
	switch justify {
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
		kt := it.t
		cross := it.cw
		crossAvail := ch
		if !horizontal {
			crossAvail = cw
		}
		var cs sizing
		if horizontal {
			cs = ctx.d.parseSizing(rawOf(it.e.Node, "height"), kt)
		} else {
			cs = ctx.d.parseSizing(rawOf(it.e.Node, "width"), kt)
		}
		crossPos := content.Y
		if !horizontal {
			crossPos = content.X
		}
		if cs.mode == "fill" {
			cross = crossAvail
		} else if cross <= 0 || cs.mode == "auto" {
			mw, mh := ctx.resolveFlowSize(it.e, kt, horizontal, cw, ch)
			if horizontal {
				cross = mh
			} else {
				cross = mw
			}
		}
		if horizontal && cs.mode != "fixed" && cs.mode != "fill" {
			cross = ctx.heightAtWidth(it.e, kt, it.mw, cross)
		}
		switch align {
		case "center":
			crossPos += (crossAvail - cross) / 2
		case "end":
			crossPos += crossAvail - cross
		}
		var r Rect
		if horizontal {
			r = Rect{X: cursor, Y: crossPos, W: it.mw, H: cross}
		} else {
			r = Rect{X: crossPos, Y: cursor, W: cross, H: it.mw}
		}
		ctx.boxes[it.e] = r
		ctx.layoutChildren(it.e, kt)
		cursor += it.mw + gap + gapBonus
	}
}

// layoutAbsolute places an absolutely-positioned child relative to the
// parent's top-left corner (fill_container still measures against the
// padded content box).
func (ctx *layoutCtx) layoutAbsolute(e *Expanded, t Theme, box, content Rect) {
	n := e.Node
	x := n.NumOr("x", 0)
	y := n.NumOr("y", 0)
	w, h := ctx.resolveSize(e, t, content.W, content.H)
	ctx.boxes[e] = Rect{X: box.X + x, Y: box.Y + y, W: w, H: h}
	ctx.layoutChildren(e, t)
}

// resolveFlowSize resolves a flow child's (width,height) where fill on
// the main axis is handled by the caller (ms.mode == fill).
func (ctx *layoutCtx) resolveFlowSize(e *Expanded, t Theme, horizontal bool, cw, ch float64) (w, h float64) {
	n := e.Node
	ws := ctx.d.parseSizing(rawOf(n, "width"), t)
	hs := ctx.d.parseSizing(rawOf(n, "height"), t)
	nat := ctx.natural(e, t)
	// Filling the main axis is shared out by the caller, so here it has no
	// space to fill.
	if horizontal {
		cw = -1
	} else {
		ch = -1
	}
	w = ws.resolve(cw, nat.W)
	nat.H = ctx.heightAtWidth(e, t, w, nat.H)
	h = hs.resolve(ch, nat.H)
	return w, h
}

// heightAtWidth is e's fit height once its width is known. Wrapping text
// takes more lines when narrower, and so does a frame holding it, whose
// natural height was measured with every child at its own natural width.
// fallback is that width-free height.
func (ctx *layoutCtx) heightAtWidth(e *Expanded, t Theme, width, fallback float64) float64 {
	n := e.Node
	if n.Type == "text" {
		return ctx.textHeightAtWidth(e, t, width, fallback)
	}
	if n.Type != "frame" || width <= 0 || len(e.Children) == 0 {
		return fallback
	}
	layout, _ := ctx.d.EvalStr(n, "layout", t)
	if layout == "none" {
		return fallback
	}
	key := sizedNode{e, width}
	if h, ok := ctx.heights[key]; ok {
		return h
	}
	pad := ctx.d.Padding(n, t)
	gap, _ := ctx.d.EvalNum(n, "gap", t)
	cw := max(width-pad[1]-pad[3], 0)
	type flowChild struct {
		e  *Expanded
		t  Theme
		ws sizing
		w  float64
	}
	var flow []flowChild
	var fixedW float64
	fills := 0
	for _, k := range e.Children {
		kt := ctx.themes.At(k)
		if isAbsolute(k.Node, ctx.d, kt) {
			continue
		}
		c := flowChild{e: k, t: kt, ws: ctx.d.parseSizing(rawOf(k.Node, "width"), kt)}
		switch {
		case c.ws.mode != "fill":
			c.w = c.ws.resolve(-1, ctx.natural(k, kt).W)
			fixedW += c.w
		case layout == "vertical":
			c.w = cw
		default:
			fills++
		}
		flow = append(flow, c)
	}
	gaps := gap * float64(max(len(flow)-1, 0))
	share := 0.0
	if fills > 0 {
		share = max(cw-gaps-fixedW, 0) / float64(fills)
	}
	var content float64
	for _, c := range flow {
		if c.ws.mode == "fill" && layout != "vertical" {
			c.w = share
		}
		hs := ctx.d.parseSizing(rawOf(c.e.Node, "height"), c.t)
		kh := hs.resolve(-1, ctx.heightAtWidth(c.e, c.t, c.w, ctx.natural(c.e, c.t).H))
		if layout == "vertical" {
			content += kh
		} else {
			content = max(content, kh)
		}
	}
	if layout == "vertical" {
		content += gaps
	}
	h := content + pad[0] + pad[2]
	ctx.heights[key] = h
	return h
}

// Fixed-width text needs its final layout width to measure wrapped height.
func (ctx *layoutCtx) textHeightAtWidth(e *Expanded, t Theme, width, fallback float64) float64 {
	if e.Node.Type != "text" || width <= 0 {
		return fallback
	}
	growth, _ := ctx.d.EvalStr(e.Node, "textGrowth", t)
	if !TextWraps(growth) {
		return fallback
	}
	content, _ := ctx.d.EvalStr(e.Node, "content", t)
	_, height := ctx.meas.MeasureText(e.Node, ctx.d, t, content, width, growth)
	return height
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
