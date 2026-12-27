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
func (x Transform) Identity() bool {
	return (x.Rot == 0 || math.Mod(x.Rot, 360) == 0) && !x.FlipX && !x.FlipY
}

// Matrix maps the node's layout frame to its parent's frame. The renderer
// draws with it and hit testing inverts it.
func (x Transform) Matrix() Affine {
	m := IdentityAffine
	if x.FlipX || x.FlipY {
		sx, sy := 1.0, 1.0
		if x.FlipX {
			sx = -1
		}
		if x.FlipY {
			sy = -1
		}
		m = Scaling(sx, sy, x.Box.Centre())
	}
	return m.Then(Rotation(x.Rot, Point{x.Box.X, x.Box.Y}))
}

// Apply maps a point from the node's layout frame to its parent's frame.
func (x Transform) Apply(p Point) Point {
	if x.Identity() {
		return p
	}
	return x.Matrix().Apply(p)
}

// Invert maps a point from the parent's frame back to the node's layout
// frame.
func (x Transform) Invert(p Point) Point {
	if x.Identity() {
		return p
	}
	return x.Matrix().Invert().Apply(p)
}

// LinearInverse maps a displacement in the parent's frame to the node's
// layout frame.
func (x Transform) LinearInverse(d Point) Point {
	return x.Matrix().Linear().Invert().Apply(d)
}

// Rotate turns the displacement v clockwise by deg degrees about the origin.
func Rotate(v Point, deg float64) Point { return Rotation(deg, Point{}).Apply(v) }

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
		if b, ok := laid.Boxes.Get(cur); ok {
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
