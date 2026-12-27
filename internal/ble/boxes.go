package ble

// Boxes are the boxes of a layout's expanded nodes, in document coordinates.
// Each node carries its own, so a layout that keeps most layers of the one
// before it has nothing to copy.
type Boxes struct {
	// of is the layout whose nodes have a box here; nil takes any node that
	// has been laid out.
	of     *LaidOut
	dx, dy float64
}

// Get returns e's box, and false when e is nil or not in the layout.
func (b Boxes) Get(e *Expanded) (Rect, bool) {
	if e == nil || e.root == nil || (b.of != nil && !b.of.held[e.root]) {
		return Rect{}, false
	}
	r := e.box
	r.X += b.dx
	r.Y += b.dy
	return r, true
}

// At returns e's box, or the zero Rect when Get finds none.
func (b Boxes) At(e *Expanded) Rect {
	r, _ := b.Get(e)
	return r
}

// Len is the number of nodes that have a box in the layout.
func (b Boxes) Len() int {
	n := 0
	if b.of != nil {
		b.of.each(func(*Expanded) bool { n++; return true })
	}
	return n
}

// Shifted returns the boxes moved by (dx, dy).
func (b Boxes) Shifted(dx, dy float64) Boxes {
	b.dx += dx
	b.dy += dy
	return b
}

// Unshifted returns the boxes where the layout put them, and how far Shifted
// had moved them.
func (b Boxes) Unshifted() (at Boxes, dx, dy float64) {
	dx, dy = b.dx, b.dy
	b.dx, b.dy = 0, 0
	return b, dx, dy
}

// Within returns the boxes for walking down from a root of the layout: they
// answer for any node laid out, without looking up which layout it is in.
func (b Boxes) Within() Boxes {
	b.of = nil
	return b
}
