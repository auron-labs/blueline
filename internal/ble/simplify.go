package ble

// simplify.go removes layers that change nothing in how a frame draws.

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// Simplify removes layers under root that paint nothing and whose removal
// moves and resizes nothing else, and returns their ids. A frame or group with
// children is removed by putting its children in its place; no property of
// any layer is changed. Each removal is kept only when every remaining layer
// of root's top-level layer keeps its box in every mode.
//
// Only layers with generated ids such as frame-3 are removed, since a chosen
// id says someone meant the layer to be there. Components and what is inside
// them, instances, script layers, and layers with comments or metadata are
// kept. Implementation links are on top-level layers and components, and
// override keys on components' contents, so neither can name a removed layer.
func (d *Document) Simplify(root *Node, meas Measurer) ([]string, error) {
	for p := root; p != nil; p = p.parent {
		if p.Reusable() {
			return nil, fmt.Errorf("%q is part of component %q; simplify only works on layers outside components", root.ID, p.ID)
		}
	}
	if meas == nil {
		meas = EstimateMeasurer{}
	}
	keep := map[string]bool{}
	for _, c := range d.Comments() {
		for id := range strings.SplitSeq(c.NodeID, "/") {
			keep[id] = true
		}
	}
	if d.Blueline != nil {
		for id := range d.Blueline.LayerMetadata {
			keep[id] = true
		}
	}
	layer := root
	for layer.parent != nil {
		layer = layer.parent
	}
	saved, frames := d.ThemeOverride, d.FrameThemes
	// A frame pinned to one mode would go unchecked in the others.
	d.FrameThemes = nil
	defer func() { d.ThemeOverride, d.FrameThemes = saved, frames }()
	themes := d.modeThemes()
	var want []map[*Node]Rect

	removed := []string{}
	// visit decides on p's children after everything below them, so a layer
	// is tried in the place it has once its own wrappers are gone. Removable
	// siblings are tried together, then in halves of what failed: one layout
	// when they can all go, about log n per sibling that has to stay.
	var visit func(p *Node)
	visit = func(p *Node) {
		if p.Reusable() || p.Type == "ref" || p.Type == "script" {
			return
		}
		for _, c := range slices.Clone(p.children) {
			visit(c)
		}
		var batch []*Node
		for _, c := range p.children {
			if !keep[c.ID] && generatedID.MatchString(c.ID) && paintsNothing(c) {
				batch = append(batch, c)
			}
		}
		if len(batch) == 0 {
			return
		}
		if want == nil {
			want = make([]map[*Node]Rect, len(themes))
			for i, t := range themes {
				d.ThemeOverride = t
				ctx, e := d.layoutAlone(layer, meas)
				ctx.layoutTop(e)
				want[i] = localBoxes(ctx, e)
			}
		}
		natural := make([]Rect, len(themes))
		for i, t := range themes {
			d.ThemeOverride = t
			ctx, e := d.layoutAlone(p, meas)
			natural[i] = ctx.natural(e, ctx.themes.At(e))
		}
		var try func(batch []*Node)
		try = func(batch []*Node) {
			restores := make([]func(), len(batch))
			for i, c := range batch {
				restores[i] = d.removeLayer(c)
			}
			if d.layoutKept(p, meas, themes, natural, want) {
				for _, c := range batch {
					removed = append(removed, c.ID)
				}
				return
			}
			for _, restore := range slices.Backward(restores) {
				restore()
			}
			if len(batch) > 1 {
				try(batch[:len(batch)/2])
				try(batch[len(batch)/2:])
			}
		}
		try(batch)
	}
	visit(root)
	return removed, nil
}

// removeLayer takes n out of the document, putting its children in its place,
// and returns a func that puts it back as it was. Undo removals in the reverse
// order of making them.
func (d *Document) removeLayer(n *Node) (restore func()) {
	parent, at := n.parent, n.Index()
	kids := slices.Clone(n.children)
	n.Remove()
	for i, k := range kids {
		d.Move(k, parent, at+i)
	}
	return func() {
		d.Insert(parent, at, n)
		for i, k := range kids {
			d.Move(k, n, i)
		}
	}
}

// paintsNothing reports whether n draws nothing itself and does not change how
// its children draw: every property it has either only places things, which
// Simplify checks by laying out again, or is set to have no visible effect.
// Unknown properties count as visible.
func paintsNothing(n *Node) bool {
	switch n.Type {
	case "frame", "group", "rectangle", "ellipse", "polygon", "path":
	default:
		return false
	}
	for key, v := range n.props {
		switch key {
		case "name", "x", "y", "width", "height", "layout", "gap", "padding",
			"justifyContent", "alignItems", "layoutPosition",
			"cornerRadius", "strokeWidth", "strokeAlignment", "strokeLinecap", "strokeLinejoin",
			"innerRadius", "startAngle", "sweepAngle", "polygonCount", "geometry":
		case "fill", "stroke", "effect":
			if slices.ContainsFunc(FillList(v), PaintEnabled) {
				return false
			}
		case "opacity":
			if f, ok := Number(v); !ok || f != 1 {
				return false
			}
		case "rotation":
			if f, ok := Number(v); !ok || f != 0 {
				return false
			}
		case "enabled":
			if v != true {
				return false
			}
		case "clip":
			if v != false && len(n.children) > 0 {
				return false
			}
		case "flipX", "flipY":
			if v != false {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// modeThemes is the current theme selection, then that selection with each
// other mode of each axis.
func (d *Document) modeThemes() []Theme {
	base := d.DefaultTheme()
	themes := []Theme{base}
	axes := d.AvailableThemes()
	for _, axis := range sortedKeys(axes) {
		for _, mode := range axes[axis] {
			if base[axis] != mode {
				t := maps.Clone(base)
				t[axis] = mode
				themes = append(themes, t)
			}
		}
	}
	return themes
}

// layoutAlone expands the local layer n on its own, in the theme it has in
// the document, ready to measure or lay out.
func (d *Document) layoutAlone(n *Node, meas Measurer) (*layoutCtx, *Expanded) {
	ctx := &layoutCtx{d: d, meas: meas, themes: d.NewThemeCache(), naturals: map[*Expanded]Rect{}, heights: map[sizedNode]float64{}, boxes: map[*Expanded]Rect{}}
	e := ctx.expand(n)
	ctx.themes.themes[e] = d.NodeTheme(n)
	return ctx, e
}

// localBoxes is the box ctx gave each local layer from e down, and each
// instance by its ref node. What an instance or a script layer holds follows
// from its own box, so it is not listed.
func localBoxes(ctx *layoutCtx, e *Expanded) map[*Node]Rect {
	out := map[*Node]Rect{}
	var walk func(e *Expanded)
	walk = func(e *Expanded) {
		if e.Ref != nil {
			out[e.Ref] = ctx.boxes[e]
			return
		}
		out[e.Node] = ctx.boxes[e]
		if e.Node.Type == "script" {
			return
		}
		for _, k := range e.Children {
			walk(k)
		}
	}
	walk(e)
	return out
}

// layoutKept reports whether, after a removal from parent, every layer keeps
// the box want holds for it in each of themes. Layout outside parent reads it
// only through its own properties and its natural size, so when that size is
// still natural, laying out parent's subtree alone in its old box is enough.
// Sizes are summed in whatever order the tree gives, so they are compared to
// within a thousandth of a pixel.
func (d *Document) layoutKept(parent *Node, meas Measurer, themes []Theme, natural []Rect, want []map[*Node]Rect) bool {
	same := func(a, b Rect) bool {
		return math.Abs(a.X-b.X) < 1e-3 && math.Abs(a.Y-b.Y) < 1e-3 && math.Abs(a.W-b.W) < 1e-3 && math.Abs(a.H-b.H) < 1e-3
	}
	for i, t := range themes {
		d.ThemeOverride = t
		ctx, e := d.layoutAlone(parent, meas)
		pt := ctx.themes.At(e)
		if !same(ctx.natural(e, pt), natural[i]) {
			return false
		}
		ctx.boxes[e] = want[i][parent]
		ctx.layoutChildren(e, pt)
		for n, got := range localBoxes(ctx, e) {
			if w, ok := want[i][n]; !ok || !same(got, w) {
				return false
			}
		}
	}
	return true
}
