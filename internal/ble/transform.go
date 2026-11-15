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

func (d *Document) NodeTransform(e *Expanded, box Rect, t Theme) Transform {
	rot, _ := d.EvalNum(e.Node, "rotation", t)
	flipX, _ := d.EvalBool(e.Node, "flipX", t)
	flipY, _ := d.EvalBool(e.Node, "flipY", t)
	return Transform{Box: box, Rot: rot, FlipX: flipX, FlipY: flipY}
}

func (x Transform) Identity() bool { return math.Mod(x.Rot, 360) == 0 && !x.FlipX && !x.FlipY }

func (x Transform) origin() Point { return Point{x.Box.X, x.Box.Y} }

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

func Rotate(v Point, deg float64) Point {
	s, c := math.Sincos(deg * math.Pi / 180)
	return Point{v.X*c - v.Y*s, v.X*s + v.Y*c}
}

func rotateAbout(p, o Point, deg float64) Point {
	v := Rotate(Point{p.X - o.X, p.Y - o.Y}, deg)
	return Point{o.X + v.X, o.Y + v.Y}
}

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
	if m, ok := n.Props["strokeWidth"].(map[string]any); ok {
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

type Chain []Transform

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

func (c Chain) Identity() bool {
	return !slices.ContainsFunc(c, func(x Transform) bool { return !x.Identity() })
}

func (c Chain) ToLayout(p Point) Point {
	for _, x := range c {
		p = x.Invert(p)
	}
	return p
}

func (c Chain) ToDoc(p Point) Point {
	for i := len(c) - 1; i >= 0; i-- {
		p = c[i].Apply(p)
	}
	return p
}
