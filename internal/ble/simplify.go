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
// Only layers with generated ids such as frame-482915037 are removed, since a chosen
// id says someone meant the layer to be there. Components and what is inside
// them, instances, script layers, and layers with comments, metadata or
// breakpoint overrides are kept, and in a screen with breakpoints the boxes are
// checked at each breakpoint's preview size too.
// Implementation links are on top-level layers and components, and
// override keys on components' contents, so neither can name a removed layer.
func (d *Document) Simplify(root *Node, meas Measurer) ([]string, error) {
	for p := root; p != nil; p = p.parent {
		if p.Reusable() {
			return nil, fmt.Errorf("%q is part of component %q; simplify only works on layers outside components", root.ID, p.ID)
		}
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
	layer := root.layer()
	for _, b := range d.Breakpoints(layer.ID) {
		for id := range b.Overrides {
			keep[id] = true
		}
	}
	saved, frames, viewports := d.ThemeOverride, d.FrameThemes, d.FrameViewports
	// A frame pinned to one mode would go unchecked in the others.
	d.FrameThemes = nil
	defer func() { d.ThemeOverride, d.FrameThemes, d.FrameViewports = saved, frames, viewports }()
	looks := d.screenLooks(layer.ID)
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
			want = make([]map[*Node]Rect, len(looks))
			for i, l := range looks {
				d.ThemeOverride, d.FrameViewports = l.theme, l.viewports
				ctx, e := d.layoutAlone(layer, meas)
				ctx.placeTop(e)
				want[i] = localBoxes(e)
			}
		}
		natural := make([]Rect, len(looks))
		for i, l := range looks {
			d.ThemeOverride, d.FrameViewports = l.theme, l.viewports
			ctx, e := d.layoutAlone(p, meas)
			natural[i] = ctx.natural(e)
		}
		var try func(batch []*Node)
		try = func(batch []*Node) {
			restores := make([]func(), len(batch))
			for i, c := range batch {
				restores[i] = d.dissolve(c)
			}
			if d.layoutKept(p, meas, looks, natural, want) {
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
	if n.holdsMask() {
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

// look is a mode selection and screen size that layers are drawn in.
type look struct {
	theme     Theme
	viewports map[string]Viewport
}

// screenLooks are the modes of modeThemes at the screen's own size, then the
// current modes at each of its breakpoints.
func (d *Document) screenLooks(screenID string) []look {
	themes := d.modeThemes()
	looks := make([]look, 0, len(themes))
	for _, t := range themes {
		looks = append(looks, look{theme: t})
	}
	for _, b := range d.Breakpoints(screenID) {
		looks = append(looks, look{themes[0], map[string]Viewport{screenID: {Width: b.PreviewWidth, Height: b.PreviewHeight}}})
	}
	return looks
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
	ctx := d.newLayoutCtx(meas)
	e := ctx.expand(n)
	ctx.begin(e)
	s := ctx.state(e)
	s.theme, s.themed = d.NodeTheme(n), true
	return ctx, e
}

// localBoxes is the box a layout gave each local layer from e down, and each
// instance by its ref node. What an instance or a script layer holds follows
// from its own box, so it is not listed.
func localBoxes(e *Expanded) map[*Node]Rect {
	out := map[*Node]Rect{}
	var walk func(e *Expanded)
	walk = func(e *Expanded) {
		if e.Ref != nil {
			out[e.Ref] = e.box
			return
		}
		out[e.Node] = e.box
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
// the box want holds for it in each of looks. Layout outside parent reads it
// only through its own properties and its natural size, so when that size is
// still natural, laying out parent's subtree alone in its old box is enough.
// Sizes are summed in whatever order the tree gives, so they are compared to
// within a thousandth of a pixel.
func (d *Document) layoutKept(parent *Node, meas Measurer, looks []look, natural []Rect, want []map[*Node]Rect) bool {
	same := func(a, b Rect) bool {
		return math.Abs(a.X-b.X) < 1e-3 && math.Abs(a.Y-b.Y) < 1e-3 && math.Abs(a.W-b.W) < 1e-3 && math.Abs(a.H-b.H) < 1e-3
	}
	for i, l := range looks {
		d.ThemeOverride, d.FrameViewports = l.theme, l.viewports
		ctx, e := d.layoutAlone(parent, meas)
		if !same(ctx.natural(e), natural[i]) {
			return false
		}
		e.box = want[i][parent]
		ctx.layoutChildren(e)
		for n, got := range localBoxes(e) {
			if w, ok := want[i][n]; !ok || !same(got, w) {
				return false
			}
		}
	}
	return true
}
