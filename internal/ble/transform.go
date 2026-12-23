package ble

import (
	"math"
	"slices"
)

// Transform is a node's own visual transform: the layout box is flipped about
// its centre, then rotated clockwise by Rot degrees about the box's top-left
// corner. Layout ignores it, so boxes stay axis-aligned; a child is drawn
// inside every ancestor's transform.
type Transform struct {
	Box          Rect
	Rot          float64
	FlipX, FlipY bool
}

// NodeTransform returns the visual transform of e's node: its layout box
// plus its evaluated rotation and flips.
func (d *Document) NodeTransform(e *Expanded, box Rect, t Theme) Transform {
	rot, _ := d.EvalNum(e.Node, "rotation", t)
	flipX, _ := d.EvalBool(e.Node, "flipX", t)
	flipY, _ := d.EvalBool(e.Node, "flipY", t)
	return Transform{Box: box, Rot: rot, FlipX: flipX, FlipY: flipY}
}

// Identity reports whether the transform changes nothing.
func (x Transform) Identity() bool { return math.Mod(x.Rot, 360) == 0 && !x.FlipX && !x.FlipY }

func (x Transform) origin() Point { return Point{x.Box.X, x.Box.Y} }

// Apply maps a point from the node's layout frame to its parent's frame.
func (x Transform) Apply(p Point) Point {
	if x.Identity() {
		return p
	}
	if x.FlipX {
		p.X = 2*(x.Box.X+x.Box.W/2) - p.X
	}
	if x.FlipY {
		p.Y = 2*(x.Box.Y+x.Box.H/2) - p.Y
	}
	return rotateAbout(p, x.origin(), x.Rot)
}

// Invert maps a point from the parent's frame back to the node's layout
// frame.
func (x Transform) Invert(p Point) Point {
	if x.Identity() {
		return p
	}
	p = rotateAbout(p, x.origin(), -x.Rot)
	if x.FlipX {
		p.X = 2*(x.Box.X+x.Box.W/2) - p.X
	}
	if x.FlipY {
		p.Y = 2*(x.Box.Y+x.Box.H/2) - p.Y
	}
	return p
}

// LinearInverse maps a displacement in the parent's frame to the node's
// layout frame.
func (x Transform) LinearInverse(d Point) Point {
	d = Rotate(d, -x.Rot)
	if x.FlipX {
		d.X = -d.X
	}
	if x.FlipY {
		d.Y = -d.Y
	}
	return d
}

// Rotate rotates v clockwise by deg degrees.
func Rotate(v Point, deg float64) Point {
	s, c := math.Sincos(deg * math.Pi / 180)
	return Point{v.X*c - v.Y*s, v.X*s + v.Y*c}
}

func rotateAbout(p, o Point, deg float64) Point {
	v := Rotate(Point{p.X - o.X, p.Y - o.Y}, deg)
	return Point{o.X + v.X, o.Y + v.Y}
}

// QuadBounds returns the bounding box of the four points q.
func QuadBounds(q [4]Point) Rect {
	x0, y0, x1, y1 := q[0].X, q[0].Y, q[0].X, q[0].Y
	for _, p := range q[1:] {
		x0, y0 = math.Min(x0, p.X), math.Min(y0, p.Y)
		x1, y1 = math.Max(x1, p.X), math.Max(y1, p.Y)
	}
	return Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// StrokeWidth is the thickness the canvas draws a shape's stroke with: the
// widest side when sides differ, and 1 when unset.
func (d *Document) StrokeWidth(n *Node, t Theme) float64 {
	if m, ok := n.props["strokeWidth"].(map[string]any); ok {
		w := 0.0
		for _, side := range []string{"top", "right", "bottom", "left"} {
			if f, ok := Number(m[side]); ok {
				w = math.Max(w, f)
			}
		}
		return w
	}
	if w, ok := d.EvalNum(n, "strokeWidth", t); ok && w > 0 {
		return w
	}
	return 1
}

// Chain is the stack of transforms from the document root to a node, root
// first.
type Chain []Transform

// ChainOf returns the transforms of e and its ancestors, root first.
func (d *Document) ChainOf(laid *LaidOut, e *Expanded) Chain {
	var c Chain
	for cur := e; cur != nil; cur = cur.Parent {
		if b, ok := laid.Boxes[cur]; ok {
			c = append(c, d.NodeTransform(cur, b, d.ThemeAt(cur)))
		}
	}
	slices.Reverse(c)
	return c
}

// Identity reports whether every transform in the chain is the identity.
func (c Chain) Identity() bool {
	return !slices.ContainsFunc(c, func(x Transform) bool { return !x.Identity() })
}

// ToLayout maps a point in the document frame to the node's layout frame.
func (c Chain) ToLayout(p Point) Point {
	for _, x := range c {
		p = x.Invert(p)
	}
	return p
}

// ToDoc maps a point in the node's layout frame to the document frame.
func (c Chain) ToDoc(p Point) Point {
	for _, v := range slices.Backward(c) {
		p = v.Apply(p)
	}
	return p
}
