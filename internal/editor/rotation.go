package editor

// rotation.go: hit testing, marquee selection and the selection handles
// follow the same ble.Transform the renderer draws with, so that what is
// clicked is what is drawn.

import (
	"blueline/internal/ble"
	"math"
)

// drawnQuad is the chain's last node's box b as drawn, in document space:
// corners clockwise from the box's top-left.
func drawnQuad(c ble.Chain, b ble.Rect) [4]ble.Point {
	q := b.Corners()
	for i := range q {
		q[i] = c.ToDoc(q[i])
	}
	return q
}

func (s *canvas) chainOf(e *ble.Expanded) ble.Chain {
	return s.Doc.ChainOf(s.layout(), e)
}

func (s *canvas) quadOf(e *ble.Expanded) ([4]ble.Point, bool) {
	b, ok := s.layout().Boxes.Get(e)
	if !ok {
		return [4]ble.Point{}, false
	}
	return drawnQuad(s.chainOf(e), b), true
}

// quadOverlapsRect reports whether a convex quad and an axis-aligned rect
// overlap with positive area, by the separating-axis test. Unlike
// ble.Rect.Intersects, touching edges do not count.
func quadOverlapsRect(q [4]ble.Point, r ble.Rect) bool {
	rc := [4]ble.Point{{X: r.X, Y: r.Y}, {X: r.X + r.W, Y: r.Y}, {X: r.X + r.W, Y: r.Y + r.H}, {X: r.X, Y: r.Y + r.H}}
	axes := [4]ble.Point{{X: 1, Y: 0}, {X: 0, Y: 1}}
	for i := range 2 {
		edge := ble.Point{X: q[i+1].X - q[i].X, Y: q[i+1].Y - q[i].Y}
		axes[2+i] = ble.Point{X: -edge.Y, Y: edge.X}
	}
	span := func(pts [4]ble.Point, axis ble.Point) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for _, p := range pts {
			v := p.X*axis.X + p.Y*axis.Y
			lo, hi = min(lo, v), max(hi, v)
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
func quadHandles(q [4]ble.Point) [8]ble.Point {
	mid := func(a, b ble.Point) ble.Point { return ble.Point{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2} }
	return [8]ble.Point{q[0], mid(q[0], q[1]), q[1], mid(q[1], q[2]), q[2], mid(q[2], q[3]), q[3], mid(q[3], q[0])}
}

// resizedBox returns the layout box a node takes when handle h of its box is
// dragged by d, a displacement in the parent's frame. The edge or corner
// opposite the handle stays where it is drawn: the box rotates about its own
// top-left corner, so moving that corner would otherwise move the whole shape.
// constrain keeps the aspect ratio on a corner handle; round snaps the size.
func resizedBox(x ble.Transform, h int, d ble.Point, constrain bool, round func(float64) float64) ble.Rect {
	b := x.Box
	local := x.LinearInverse(d)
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
	fixed := x.Apply(anchor)
	resized := ble.Transform{Box: ble.Rect{W: nb.W, H: nb.H}, Rot: x.Rot, FlipX: x.FlipX, FlipY: x.FlipY}
	off := resized.Apply(ble.Point{X: fx * nb.W, Y: fy * nb.H})
	nb.X, nb.Y = fixed.X-off.X, fixed.Y-off.Y
	return nb
}

// orientedResize is a resize drag on a lone rotated node.
type orientedResize struct {
	id        string
	ancestors ble.Chain     // transforms above the node
	own       ble.Transform // the node's transform with its box as the drag began
}

func (s *canvas) applyOrientedResize(g *gesture, dp ble.Point, constrain bool) {
	o := g.oriented
	e := s.FindPath(o.id)
	if e == nil {
		return
	}
	from, to := o.ancestors.ToLayout(g.start), o.ancestors.ToLayout(dp)
	nb := resizedBox(o.own, g.handle, to.Sub(from), constrain, s.sh.prefs.pixelRound)
	s.showError(s.WS.EditSimple("Resize", func(_ *ble.Document) {
		// A previewed screen stays where it sits.
		if e.Parent != nil || !s.previewed(e) {
			s.setPosition(e, nb.X, nb.Y)
		}
		s.setProp(e, "width", nb.W)
		s.setProp(e, "height", nb.H)
	}))
}
