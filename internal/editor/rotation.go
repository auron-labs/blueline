package editor

// rotation.go: hit testing, marquee selection and the selection handles
// follow the same ble.Transform the renderer draws with, so that what is
// clicked is what is drawn.

import (
	"blueline/internal/ble"
	"math"
)

// xchain is the transforms from the outermost ancestor down to a node, in
// the editor's point type.
type xchain ble.Chain

func (c xchain) identity() bool { return ble.Chain(c).Identity() }

func (c xchain) toLayout(p P) P { return P(ble.Chain(c).ToLayout(ble.Point(p))) }

func (c xchain) toDoc(p P) P { return P(ble.Chain(c).ToDoc(ble.Point(p))) }

// quad is the chain's last node's box as drawn, in document space: corners
// clockwise from the box's top-left.
func (c xchain) quad(b ble.Rect) [4]P {
	return [4]P{
		c.toDoc(P{b.X, b.Y}), c.toDoc(P{b.X + b.W, b.Y}),
		c.toDoc(P{b.X + b.W, b.Y + b.H}), c.toDoc(P{b.X, b.Y + b.H}),
	}
}

func (s *canvas) xchainOf(e *ble.Expanded) xchain {
	return xchain(s.Doc.ChainOf(s.layout(), e))
}

func (s *canvas) quadOf(e *ble.Expanded) ([4]P, bool) {
	b, ok := s.layout().Boxes[e]
	if !ok {
		return [4]P{}, false
	}
	return s.xchainOf(e).quad(b), true
}

// quadOverlapsRect reports whether a convex quad and an axis-aligned rect
// overlap with positive area, by the separating-axis test. For an axis-aligned
// quad it agrees with intersects.
func quadOverlapsRect(q [4]P, r ble.Rect) bool {
	rc := [4]P{{r.X, r.Y}, {r.X + r.W, r.Y}, {r.X + r.W, r.Y + r.H}, {r.X, r.Y + r.H}}
	axes := [4]P{{1, 0}, {0, 1}}
	for i := range 2 {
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
func resizedBox(x ble.Transform, h int, d P, constrain bool, round func(float64) float64) ble.Rect {
	b := x.Box
	local := P(x.LinearInverse(ble.Point(d)))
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
	fixed := P(x.Apply(ble.Point(anchor)))
	resized := ble.Transform{Box: ble.Rect{W: nb.W, H: nb.H}, Rot: x.Rot, FlipX: x.FlipX, FlipY: x.FlipY}
	off := P(resized.Apply(ble.Point{X: fx * nb.W, Y: fy * nb.H}))
	nb.X, nb.Y = fixed.X-off.X, fixed.Y-off.Y
	return nb
}

// orientedResize is a resize drag on a lone rotated node.
type orientedResize struct {
	id        string
	ancestors xchain        // transforms above the node
	own       ble.Transform // the node's transform with its box as the drag began
}

func (s *canvas) applyOrientedResize(g *gesture, dp P, constrain bool) {
	o := g.oriented
	e := s.FindPath(o.id)
	if e == nil {
		return
	}
	from, to := o.ancestors.toLayout(g.start), o.ancestors.toLayout(dp)
	round := roundHalf
	if appPrefs.SnapPixel {
		round = math.Round
	}
	nb := resizedBox(o.own, g.handle, P{to.X - from.X, to.Y - from.Y}, constrain, round)
	s.showError(s.WS.EditSimple("Resize", func(_ *ble.Document) {
		s.setPosition(e, nb.X, nb.Y)
		s.setProp(e, "width", nb.W)
		s.setProp(e, "height", nb.H)
	}))
}
