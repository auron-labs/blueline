package render

// changes.go: what a layout paints differently from the one before it. An
// edit lays the whole of its screen or artboard out anew, though it changed
// one layer of it: found here, that layer is all that is painted again.

import (
	"blueline/internal/ble"
	"math"
)

// Change is what a layout paints differently from the layout painted before
// it.
type Change struct {
	// Area is where, in document space: where what changed was painted and
	// where it is painted now. It is empty when nothing changed.
	Area ble.Rect
	// Layer is the layer that changed when one alone did, as the layout has
	// it now, and Was the same layer before. Nothing paints differently
	// outside them, and no layer they are in holds its layers together, so
	// the layout can be painted in shares about Layer (Part).
	Layer, Was *ble.Expanded
	// Moved says Layer paints what Was painted, Shift from there.
	Moved bool
	Shift ble.Point
}

// changedLayer is a layer of the layout before and the same layer now, which
// paints differently.
type changedLayer struct {
	was, now *ble.Expanded
	moved    bool
	shift    ble.Point
}

type differ struct {
	d       *ble.Document
	x       *Extents
	touched map[*ble.Node]ble.Touch
	// components says an edit changed a node of a component, which changes
	// its instances wherever they are.
	components bool
	changed    []changedLayer
}

// Changes compares roots, the top-level layers of a layout, with was, those
// of the layout painted before it. touched is how the edits between the two
// changed the properties of each node they changed (ble.Workspace.Touched).
// It reports false when it cannot tell what changed: layers came, went or
// changed places. The two layouts must differ in nothing but those edits, as
// the layouts before and after an edit do (ble.Document.Relayout): a
// variable, a theme, a font or a picture that changed touches no node.
func (x *Extents) Changes(d *ble.Document, was, roots []*ble.Expanded, touched map[*ble.Node]ble.Touch) (Change, bool) {
	if len(was) != len(roots) {
		return Change{}, false
	}
	x.sync(d)
	df := &differ{d: d, x: x, touched: touched}
	for n := range touched {
		for ; n != nil && !df.components; n = n.Parent() {
			df.components = n.Has("reusable")
		}
	}
	for i, now := range roots {
		old := was[i]
		if old == now {
			continue
		}
		if !sameLayer(old, now) {
			return Change{}, false
		}
		df.compare(old, now)
	}
	var c Change
	var painted []ble.Rect
	var layers []changedLayer
	for _, l := range df.changed {
		l = df.together(l)
		known := false
		for _, k := range layers {
			known = known || k.now == l.now
		}
		if known {
			continue
		}
		layers = append(layers, l)
		if b, ok := df.bounds(l.was); ok {
			painted = append(painted, b)
		}
		if b, ok := df.bounds(l.now); ok {
			painted = append(painted, b)
		}
	}
	c.Area, _ = ble.UnionAll(painted...)
	if len(layers) == 1 {
		l := layers[0]
		c.Layer, c.Was, c.Moved, c.Shift = l.now, l.was, l.moved, l.shift
	}
	return c, true
}

// sameLayer reports whether now is the layer old was, whatever it holds.
func sameLayer(old, now *ble.Expanded) bool {
	return old.Source == now.Source && old.Ref == now.Ref && old.Node.ID == now.Node.ID && old.Node.Type == now.Node.Type
}

func laidBox(e *ble.Expanded) ble.Rect { return ble.Boxes{}.At(e) }

// instance reports whether e is a placed instance of a component: the layer
// that stands for the instance, with the component's layers in it.
func instance(e *ble.Expanded) bool { return e.Ref != nil }

// touch is how the edits changed what e shows of itself. A layer shows a
// node of the document. An instance shows a component as the node placing it
// says, layers and all: it is one with what it holds, and has changed when
// any node of a component has.
func (df *differ) touch(e *ble.Expanded) ble.Touch {
	if instance(e) {
		how := df.touched[e.Ref]
		if df.components {
			how |= ble.TouchChanged
		}
		return how
	}
	return df.touched[e.Source]
}

// held reports whether now shows the layers old did, one for one.
func held(old, now *ble.Expanded) bool {
	if len(old.Children) != len(now.Children) {
		return false
	}
	for i, k := range now.Children {
		if !sameLayer(old.Children[i], k) {
			return false
		}
	}
	return true
}

// compare notes where the layer now, and what it holds, paints differently
// from old, the same layer before.
func (df *differ) compare(old, now *ble.Expanded) {
	// What a script makes is made anew with every layout.
	if df.touch(now) != 0 || laidBox(old) != laidBox(now) || !held(old, now) || now.Node.Type == "script" {
		l := changedLayer{was: old, now: now}
		l.shift, l.moved = df.movedBy(old, now)
		df.changed = append(df.changed, l)
		return
	}
	if instance(now) {
		return
	}
	for i, k := range now.Children {
		df.compare(old.Children[i], k)
	}
}

// movedBy is how far now is from old when that is all that differs between
// them: the layer and all it holds are what they were, elsewhere.
func (df *differ) movedBy(old, now *ble.Expanded) (ble.Point, bool) {
	ob, nb := laidBox(old), laidBox(now)
	if ob.W != nb.W || ob.H != nb.H || df.touch(now)&ble.TouchChanged != 0 || now.Node.Type == "script" {
		return ble.Point{}, false
	}
	shift := ble.Point{X: nb.X - ob.X, Y: nb.Y - ob.Y}
	return shift, df.shifted(old, now, shift)
}

// shifted reports whether what now holds is what old held, shift from there.
func (df *differ) shifted(old, now *ble.Expanded, shift ble.Point) bool {
	if !held(old, now) {
		return false
	}
	// Boxes are sums of the offsets down to a layer, which round.
	const slack = 1e-6
	for i, k := range now.Children {
		o := old.Children[i]
		ob, nb := laidBox(o), laidBox(k)
		if ob.W != nb.W || ob.H != nb.H || math.Abs(nb.X-ob.X-shift.X) > slack || math.Abs(nb.Y-ob.Y-shift.Y) > slack ||
			k.Node.Type == "script" || !df.shifted(o, k, shift) {
			return false
		}
		// The layers of an instance are one with it.
		if (!instance(k) || k.Ref != now.Ref) && df.touch(k) != 0 {
			return false
		}
	}
	return true
}

// state is a paint's state for reading the styles and bounds of the layers
// under e's top-level layer.
func (df *differ) state(e *ble.Expanded) *drawState {
	root := e
	for root.Parent != nil {
		root = root.Parent
	}
	st := &drawState{d: df.d}
	st.use(df.x.of(df.d, root))
	return st
}

// together is the layer that l changes with: l itself, or the outermost layer
// it is in that holds its layers together. A mask holds the layers after it,
// so it changes the layer they are all in. A layer with an effect or a blur
// paints what it holds as one picture, and a turned or flipped one has a
// frame of its own, in which nothing is where its box says.
func (df *differ) together(l changedLayer) changedLayer {
	st := df.state(l.now)
	if l.now.Parent != nil && (df.d.IsMask(l.now) || df.d.IsMask(l.was)) {
		l = changedLayer{was: l.was.Parent, now: l.now.Parent}
	}
	old := l.was.Parent
	for e := l.now.Parent; e != nil && old != nil; e, old = e.Parent, old.Parent {
		s := st.style(e)
		x := ble.Transform{Rot: s.rot, FlipX: s.flipX, FlipY: s.flipY}
		if s.effects || s.blur > 0 || !x.Identity() {
			l = changedLayer{was: old, now: e}
		}
	}
	return l
}

// bounds is where e paints, in document space. No layer e is in is turned or
// flipped (together).
func (df *differ) bounds(e *ble.Expanded) (ble.Rect, bool) {
	return df.state(e).visualBounds(e)
}

// LayerBounds is where the layer e, of any depth, paints in document space,
// and false when it paints nothing. No layer e is in may be turned or flipped,
// as none of a Change's Layer is.
func (x *Extents) LayerBounds(d *ble.Document, e *ble.Expanded) (ble.Rect, bool) {
	x.sync(d)
	return (&differ{d: d, x: x}).bounds(e)
}
