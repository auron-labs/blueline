package ble

// scale.go: proportional scaling. Unlike resizing, which only
// changes box geometry, scaling multiplies every absolute length a node
// carries: strokes, radii, effects, type, spacing and children.
//
// Values bound to a variable ("$name") are left bound: the binding keeps
// its token value, so scaling never detaches a node from the design
// system. Sizing keywords (fit_content, fill_container) and ratios such
// as lineHeight stay as they are; path geometry is mapped onto the node
// box through its viewBox, so it follows the box without being rewritten.

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// ScaleNodes scales the subtrees of the nodes with the given ids by
// factor about anchor (document coordinates). Nodes placed by a layout
// keep their slot; only their size and contents scale. Instances scale
// their expansion through descendant overrides, leaving the component
// untouched; an instance of an artboard scales its contents with its box, so
// only its width and height change. A node whose ancestor is also listed is scaled with that
// ancestor. meas sizes text for the layout that positions the nodes.
func (d *Document) ScaleNodes(ids []string, factor float64, anchor Point, meas Measurer) error {
	if factor <= 0 || !finite(factor) {
		return fmt.Errorf("scale factor %v must be positive", factor)
	}
	var nodes []*Node
	for _, id := range ids {
		n := d.FindLocal(id)
		if n == nil {
			return fmt.Errorf("no node %q to scale", id)
		}
		nodes = append(nodes, n)
	}
	nodes = withoutScaledAncestors(nodes)

	// Resolve positions before editing: sizes feed the layout.
	laid := d.Layout(meas)
	expanded := map[*Node]*Expanded{}
	var index func(e *Expanded)
	index = func(e *Expanded) {
		if e.Ref != nil {
			expanded[e.Ref] = e
			return
		}
		expanded[e.Node] = e
		for _, c := range e.Children {
			index(c)
		}
	}
	for _, r := range laid.Roots {
		index(r)
	}

	type placement struct{ x, y float64 }
	place := map[*Node]*placement{}
	for _, n := range nodes {
		e := expanded[n]
		if e == nil || !d.freelyPositioned(e) {
			continue
		}
		var origin Rect
		if e.Parent != nil {
			origin = laid.Boxes.At(e.Parent)
		}
		place[n] = &placement{
			x: anchor.X + (origin.X+n.NumOr("x", 0)-anchor.X)*factor - origin.X,
			y: anchor.Y + (origin.Y+n.NumOr("y", 0)-anchor.Y)*factor - origin.Y,
		}
	}

	for _, n := range nodes {
		if err := d.scaleSubtree(n, factor); err != nil {
			return err
		}
		if p := place[n]; p != nil {
			setScaledPosition(n, "x", p.x)
			setScaledPosition(n, "y", p.y)
		}
	}
	return nil
}

// RestoreNode puts the node with base's id back to base's props and
// children, so a drag can rescale from its starting state on every step.
func (d *Document) RestoreNode(base *Node) error {
	n := d.FindLocal(base.ID)
	if n == nil {
		return fmt.Errorf("no node %q to restore", base.ID)
	}
	c := base.Clone()
	for _, k := range slices.Clone(n.children) {
		k.Remove()
	}
	n.SetProps(c.props)
	for _, k := range c.children {
		d.AddChild(n, k)
	}
	d.attach()
	return nil
}

func withoutScaledAncestors(nodes []*Node) []*Node {
	listed := map[*Node]bool{}
	for _, n := range nodes {
		listed[n] = true
	}
	var out []*Node
	for _, n := range nodes {
		covered := false
		for p := n.parent; p != nil; p = p.parent {
			if listed[p] {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, n)
		}
	}
	return out
}

func (d *Document) freelyPositioned(e *Expanded) bool {
	if e.Parent == nil {
		return true
	}
	if d.childLayout(e.Parent.Node, d.ThemeAt(e.Parent)) == "none" {
		return true
	}
	return isAbsolute(e.Node, d, d.ThemeAt(e))
}

func setScaledPosition(n *Node, key string, v float64) {
	if raw, ok := n.get(key); ok {
		if _, numeric := Number(raw); !numeric {
			return
		}
	}
	n.Set(key, RoundTo(v, 3))
}

func (d *Document) scaleSubtree(n *Node, factor float64) error {
	if n.Type == "ref" {
		return d.scaleInstance(n, factor)
	}
	for k, v := range scaledProps(n.Type, n.props, factor) {
		n.Set(k, v)
	}
	for _, c := range n.children {
		if err := d.scaleSubtree(c, factor); err != nil {
			return err
		}
	}
	return nil
}

// scaleInstance scales an instance by rewriting the values it shows: its
// own size and an override on each descendant whose scaled value differs.
func (d *Document) scaleInstance(ref *Node, factor float64) error {
	root, err := d.instanceRoot(ref)
	if err != nil {
		return err
	}
	if target := d.Reusable(ref.RefID()); target.Artboard() {
		// The artwork follows the box; what the instance overrides does not,
		// so those lengths are scaled here.
		theme := d.NodeTheme(ref)
		for _, key := range []string{"width", "height"} {
			if size, ok := d.EvalNum(root.Node, key, theme); ok {
				ref.Set(key, RoundTo(size*factor, 3))
			}
		}
		if overrides := ref.descendantsMap(); len(overrides) > 0 {
			scaled := make(map[string]any, len(overrides))
			for path, spec := range overrides {
				scaled[path] = scaleOverride(spec, factor)
			}
			ref.Set("descendants", scaled)
		}
		return nil
	}
	own := scaledProps(root.Node.Type, root.Node.props, factor)
	// The ref's position is placed by the caller; descendants of the
	// expansion are positioned relative to it.
	delete(own, "x")
	delete(own, "y")
	for k, v := range own {
		ref.Set(k, v)
	}
	// Paths come from the expansion itself and overrides here change only
	// properties, so every path stays valid while the map is assembled.
	all := map[string]any{}
	maps.Copy(all, ref.descendantsMap())
	changed := false
	var walk func(e *Expanded, prefix string)
	walk = func(e *Expanded, prefix string) {
		for _, k := range e.Children {
			path := prefix + k.Source.ID
			if changes := scaledProps(k.Node.Type, k.Node.props, factor); len(changes) > 0 {
				spec := map[string]any{}
				if existing, ok := all[path].(map[string]any); ok {
					spec = CloneValue(existing).(map[string]any)
				}
				for key, v := range changes {
					spec[key] = CloneValue(v)
				}
				all[path] = spec
				changed = true
			}
			next := prefix
			if k.Source.Type == "ref" {
				next += k.Source.ID + "/"
			}
			walk(k, next)
		}
	}
	walk(root, "")
	if changed {
		ref.Set("descendants", all)
	}
	return nil
}

// scaleOverride scales the lengths a descendant override sets, including
// those of the layers it replaces one with.
func scaleOverride(spec any, f float64) any {
	m, ok := spec.(map[string]any)
	if !ok {
		return spec
	}
	out := CloneValue(m).(map[string]any)
	nodeType, _ := m["type"].(string)
	if _, sized := m["fontSize"]; sized {
		nodeType = "text"
	}
	maps.Copy(out, scaledProps(nodeType, m, f))
	if children, ok := out["children"].([]any); ok {
		for i, child := range children {
			children[i] = scaleOverride(child, f)
		}
	}
	return out
}

func scaledProps(nodeType string, props map[string]any, f float64) map[string]any {
	out := map[string]any{}
	for _, key := range []string{"x", "y", "gap", "letterSpacing", "cornerRadius", "strokeWidth", "padding"} {
		if v, ok := props[key]; ok {
			setIfChanged(out, key, v, scaleLengths(v, f))
		}
	}
	for _, key := range []string{"width", "height"} {
		if v, ok := props[key]; ok {
			setIfChanged(out, key, v, scaleSize(v, f))
		}
	}
	if v, ok := props["effect"]; ok {
		setIfChanged(out, "effect", v, scaleEffects(v, f))
	}
	if nodeType == "text" {
		if v, ok := props["fontSize"]; ok {
			setIfChanged(out, "fontSize", v, scaleLengths(v, f))
		} else {
			out["fontSize"] = RoundTo(DefaultFontSize*f, 3)
		}
	}
	return out
}

func setIfChanged(out map[string]any, key string, old, scaled any) {
	if !sameValue(old, scaled) {
		out[key] = scaled
	}
}

// scaleLengths scales a number, a list of numbers, or a map of numbers
// (per-side stroke widths). Variable bindings and other values are kept.
func scaleLengths(v any, f float64) any {
	if n, ok := Number(v); ok {
		return RoundTo(n*f, 3)
	}
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = scaleLengths(item, f)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = scaleLengths(item, f)
		}
		return out
	}
	return v
}

// scaleSize scales a numeric size, or the fallback inside fit_content(n)
// and fill_container(n); the keywords themselves keep their behaviour.
func scaleSize(v any, f float64) any {
	s, ok := v.(string)
	if !ok {
		return scaleLengths(v, f)
	}
	kw, ok := sizingKeyword(s)
	if !ok || !kw.hasFB {
		return v
	}
	name, _, _ := strings.Cut(s, "(")
	return name + "(" + strconv.FormatFloat(RoundTo(kw.fallback*f, 3), 'f', -1, 64) + ")"
}

// effectLengths are the keys of an effect that hold lengths.
func effectLengths(effect map[string]any) []string {
	if EffectKind(effect) == EffectNoise {
		return []string{"size"}
	}
	return []string{"blur", "spread", "radius", "offset"}
}

func scaleEffects(v any, f float64) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = scaleEffects(item, f)
		}
		return out
	case map[string]any:
		out := CloneValue(t).(map[string]any)
		if _, sized := out["size"]; !sized && EffectKind(t) == EffectNoise {
			out["size"] = 1.0 // the default grain scales too
		}
		for _, key := range effectLengths(t) {
			if item, ok := out[key]; ok {
				out[key] = scaleLengths(item, f)
			}
		}
		return out
	}
	return v
}
