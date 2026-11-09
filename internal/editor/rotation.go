package editor

// rotation.go: the visual transform of a node (rotation and flips), shared
// by the renderer and by hit testing, marquee selection and the selection
// handles so that what is clicked is what is drawn.

import (
	"math"

	"penpoc/internal/pen"
)

// xform is a node's own visual transform as the renderer applies it: the
// layout box is flipped about its centre, then rotated clockwise by rot
// degrees about the box's top-left corner. Layout ignores it, so boxes stay
// axis-aligned; a child is drawn inside every ancestor's transform.
type xform struct {
	box          pen.Rect
	rot          float64
	flipX, flipY bool
}

// nodeXform reads e's transform properties for its layout box.
func nodeXform(d *pen.Document, e *pen.Expanded, box pen.Rect, t pen.Theme) xform {
	rot, _ := d.EvalNum(e.Node, "rotation", t)
	flipX, _ := d.EvalBool(e.Node, "flipX", t)
	flipY, _ := d.EvalBool(e.Node, "flipY", t)
	return xform{box: box, rot: rot, flipX: flipX, flipY: flipY}
}

func (x xform) identity() bool { return math.Mod(x.rot, 360) == 0 && !x.flipX && !x.flipY }

func (x xform) origin() P { return P{x.box.X, x.box.Y} }

// apply maps a point of the node's layout frame to its parent's frame.
func (x xform) apply(p P) P {
	if x.identity() {
		return p
	}
	if x.flipX {
		p.X = 2*(x.box.X+x.box.W/2) - p.X
	}
	if x.flipY {
		p.Y = 2*(x.box.Y+x.box.H/2) - p.Y
	}
	return rotateAbout(p, x.origin(), x.rot)
}

// invert maps a point of the parent's frame back to the node's layout frame.
func (x xform) invert(p P) P {
	if x.identity() {
		return p
	}
	p = rotateAbout(p, x.origin(), -x.rot)
	if x.flipX {
		p.X = 2*(x.box.X+x.box.W/2) - p.X
	}
	if x.flipY {
		p.Y = 2*(x.box.Y+x.box.H/2) - p.Y
	}
	return p
}

// linearInverse maps a displacement in the parent's frame to the node's
// layout frame.
func (x xform) linearInverse(d P) P {
	d = rotate(d, -x.rot)
	if x.flipX {
		d.X = -d.X
	}
	if x.flipY {
		d.Y = -d.Y
	}
	return d
}

// rotate turns v clockwise by deg degrees (y points down).
func rotate(v P, deg float64) P {
	s, c := math.Sincos(deg * math.Pi / 180)
	return P{v.X*c - v.Y*s, v.X*s + v.Y*c}
}

func rotateAbout(p, o P, deg float64) P {
	v := rotate(P{p.X - o.X, p.Y - o.Y}, deg)
	return P{o.X + v.X, o.Y + v.Y}
}

// xchain is the transforms from the outermost ancestor down to a node.
type xchain []xform

func (c xchain) identity() bool {
	for _, x := range c {
		if !x.identity() {
			return false
		}
	}
	return true
}

// toLayout maps a document point into the frame of the chain's last node.
func (c xchain) toLayout(p P) P {
	for _, x := range c {
		p = x.invert(p)
	}
	return p
}

// toDoc maps a point of the chain's last node's layout frame to the document.
func (c xchain) toDoc(p P) P {
	for i := len(c) - 1; i >= 0; i-- {
		p = c[i].apply(p)
	}
	return p
}

// quad is the chain's last node's box as drawn, in document space: corners
// clockwise from the box's top-left.
func (c xchain) quad(b pen.Rect) [4]P {
	return [4]P{
		c.toDoc(P{b.X, b.Y}), c.toDoc(P{b.X + b.W, b.Y}),
		c.toDoc(P{b.X + b.W, b.Y + b.H}), c.toDoc(P{b.X, b.Y + b.H}),
	}
}

// xchainOf is the transform chain of e from its outermost ancestor.
func (s *session) xchainOf(e *pen.Expanded) xchain {
	return xchainFor(s.doc, s.boxes, e)
}

// xchainFor is the transform chain of e from its outermost ancestor, for a
// laid-out document.
func xchainFor(d *pen.Document, boxes map[*pen.Expanded]pen.Rect, e *pen.Expanded) xchain {
	var c xchain
	for cur := e; cur != nil; cur = cur.Parent {
		if b, ok := boxes[cur]; ok {
			c = append(c, nodeXform(d, cur, b, d.ThemeAt(cur)))
		}
	}
	for i, j := 0, len(c)-1; i < j; i, j = i+1, j-1 {
		c[i], c[j] = c[j], c[i]
	}
	return c
}

// quadOf is e's box as drawn, in document space.
func (s *session) quadOf(e *pen.Expanded) ([4]P, bool) {
	b, ok := s.boxes[e]
	if !ok {
		return [4]P{}, false
	}
	return s.xchainOf(e).quad(b), true
}

// quadOverlapsRect reports whether a convex quad and an axis-aligned rect
// overlap with positive area, by the separating-axis test. For an axis-aligned
// quad it agrees with intersects.
func quadOverlapsRect(q [4]P, r pen.Rect) bool {
	rc := [4]P{{r.X, r.Y}, {r.X + r.W, r.Y}, {r.X + r.W, r.Y + r.H}, {r.X, r.Y + r.H}}
	axes := [4]P{{1, 0}, {0, 1}}
	for i := 0; i < 2; i++ {
		edge := P{q[i+1].X - q[i].X, q[i+1].Y - q[i].Y}
		axes[2+i] = P{-edge.Y, edge.X}
	}
	span := func(pts [4]P, axis P) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for _, p := range pts {
			v := p.X*axis.X + p.Y*axis.Y
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
		return lo, hi
	}
	for _, axis := range axes {
		if axis.X == 0 && axis.Y == 0 {
			continue // a collapsed edge has no direction to separate along
		}
		qlo, qhi := span(q, axis)
		rlo, rhi := span(rc, axis)
		if qhi <= rlo || rhi <= qlo {
			return false
		}
	}
	return true
}

// quadBounds is the axis-aligned bounds of a quad.
func quadBounds(q [4]P) pen.Rect {
	x0, y0, x1, y1 := q[0].X, q[0].Y, q[0].X, q[0].Y
	for _, p := range q[1:] {
		x0, y0 = math.Min(x0, p.X), math.Min(y0, p.Y)
		x1, y1 = math.Max(x1, p.X), math.Max(y1, p.Y)
	}
	return pen.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// quadHandles are the eight resize handles of a quad: the corners clockwise
// from the top-left, each followed by the midpoint of the edge after it.
func quadHandles(q [4]P) [8]P {
	mid := func(a, b P) P { return P{(a.X + b.X) / 2, (a.Y + b.Y) / 2} }
	return [8]P{q[0], mid(q[0], q[1]), q[1], mid(q[1], q[2]), q[2], mid(q[2], q[3]), q[3], mid(q[3], q[0])}
}

// resizedBox returns the layout box a node takes when handle h of its box is
// dragged by d, a displacement in the parent's frame. The edge or corner
// opposite the handle stays where it is drawn: the box rotates about its own
// top-left corner, so moving that corner would otherwise move the whole shape.
// constrain keeps the aspect ratio on a corner handle; round snaps the size.
func (x xform) resizedBox(h int, d P, constrain bool, round func(float64) float64) pen.Rect {
	b := x.box
	local := x.linearInverse(d)
	nb := resizeRect(b, h, local.X, local.Y)
	anchor := boxHandle(b, (h+4)%8)
	// where the anchor sits within the new box, as a fraction of each side
	fx, fy := 0.5, 0.5
	if nb.W > 0 {
		fx = (anchor.X - nb.X) / nb.W
	}
	if nb.H > 0 {
		fy = (anchor.Y - nb.Y) / nb.H
	}
	if constrain && h%2 == 0 {
		sx, sy := nb.W/b.W, nb.H/b.H
		s := sx
		if math.Abs(sy-1) > math.Abs(sx-1) {
			s = sy
		}
		nb.W, nb.H = b.W*s, b.H*s
		fx, fy = (anchor.X-b.X)/b.W, (anchor.Y-b.Y)/b.H
	}
	nb.W, nb.H = round(nb.W), round(nb.H)
	// the anchor's position as drawn before the resize, and its offset from
	// the top-left in the resized box
	fixed := x.apply(anchor)
	resized := xform{box: pen.Rect{W: nb.W, H: nb.H}, rot: x.rot, flipX: x.flipX, flipY: x.flipY}
	off := resized.apply(P{fx * nb.W, fy * nb.H})
	nb.X, nb.Y = fixed.X-off.X, fixed.Y-off.Y
	return nb
}

// orientedResize is a resize drag on a lone rotated node.
type orientedResize struct {
	id        string
	ancestors xchain // transforms above the node
	own       xform  // the node's transform with its box as the drag began
}

func (s *session) applyOrientedResize(g *gesture, dp P, constrain bool) {
	o := g.oriented
	e := s.findPath(o.id)
	if e == nil {
		return
	}
	from, to := o.ancestors.toLayout(g.start), o.ancestors.toLayout(dp)
	round := roundHalf
	if appPrefs.SnapPixel {
		round = math.Round
	}
	nb := o.own.resizedBox(g.handle, P{to.X - from.X, to.Y - from.Y}, constrain, round)
	s.ws.EditSimple("Resize", func(d *pen.Document) {
		s.setPosition(e, nb.X, nb.Y)
		s.setProp(e, "width", nb.W)
		s.setProp(e, "height", nb.H)
	})
}
