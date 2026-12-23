package ble

// geom.go: the plane every box, handle and transform is measured in, y down.

import "math"

// Point is a position or displacement in document coordinates.
type Point struct{ X, Y float64 }

// Add is p moved by q.
func (p Point) Add(q Point) Point { return Point{p.X + q.X, p.Y + q.Y} }

// Sub is the displacement from q to p.
func (p Point) Sub(q Point) Point { return Point{p.X - q.X, p.Y - q.Y} }

func (p Point) scale(f float64) Point { return Point{p.X * f, p.Y * f} }
func (p Point) dot(q Point) float64   { return p.X*q.X + p.Y*q.Y }
func (p Point) length() float64       { return math.Hypot(p.X, p.Y) }

// Dist is the distance between p and q.
func (p Point) Dist(q Point) float64 { return p.Sub(q).length() }

// Rect is an axis-aligned box in document coordinates.
type Rect struct {
	X, Y, W, H float64
}

// Empty reports whether the rect has no area.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Centre is the point in the middle of the rect.
func (r Rect) Centre() Point { return Point{r.X + r.W/2, r.Y + r.H/2} }

// Corners are the rect's corners clockwise from the top-left.
func (r Rect) Corners() [4]Point {
	return [4]Point{{r.X, r.Y}, {r.X + r.W, r.Y}, {r.X + r.W, r.Y + r.H}, {r.X, r.Y + r.H}}
}

// Contains reports whether p is inside the rect or on its edge.
func (r Rect) Contains(p Point) bool {
	return p.X >= r.X && p.X <= r.X+r.W && p.Y >= r.Y && p.Y <= r.Y+r.H
}

// Intersects reports whether the two rects meet, touching edges included, so
// a rect with no width or height still meets the rects it crosses.
func (r Rect) Intersects(o Rect) bool {
	return r.X <= o.X+o.W && o.X <= r.X+r.W && r.Y <= o.Y+o.H && o.Y <= r.Y+r.H
}

// Intersect is the part of r inside o; it is Empty when they share no area.
func (r Rect) Intersect(o Rect) Rect {
	x0, y0 := max(r.X, o.X), max(r.Y, o.Y)
	x1, y1 := min(r.X+r.W, o.X+o.W), min(r.Y+r.H, o.Y+o.H)
	return Rect{X: x0, Y: y0, W: max(0, x1-x0), H: max(0, y1-y0)}
}

// Union is the smallest rect containing both r and o. An empty rect still
// counts at its position.
func (r Rect) Union(o Rect) Rect {
	x, y := min(r.X, o.X), min(r.Y, o.Y)
	return Rect{X: x, Y: y, W: max(r.X+r.W, o.X+o.W) - x, H: max(r.Y+r.H, o.Y+o.H) - y}
}

// UnionAll is the smallest rect containing every rect, or false when there
// are none.
func UnionAll(rects ...Rect) (Rect, bool) {
	if len(rects) == 0 {
		return Rect{}, false
	}
	u := rects[0]
	for _, r := range rects[1:] {
		u = u.Union(r)
	}
	return u, true
}

// Inflate grows the rect by d on every side; a negative d shrinks it.
func (r Rect) Inflate(d float64) Rect {
	return Rect{X: r.X - d, Y: r.Y - d, W: r.W + 2*d, H: r.H + 2*d}
}

// ScaleToFit is the largest scale at which content fits inside the rect.
func (r Rect) ScaleToFit(content Rect) float64 { return min(r.W/content.W, r.H/content.H) }

// CentredOrigin is where content's origin falls when content, drawn at scale,
// sits centred in the rect.
func (r Rect) CentredOrigin(content Rect, scale float64) Point {
	return Point{r.X + (r.W-content.W*scale)/2 - content.X*scale, r.Y + (r.H-content.H*scale)/2 - content.Y*scale}
}

// Inset shrinks the rect by top, right, bottom and left, as padding does,
// leaving no negative size.
func (r Rect) Inset(sides [4]float64) Rect {
	return Rect{X: r.X + sides[3], Y: r.Y + sides[0], W: max(0, r.W-sides[1]-sides[3]), H: max(0, r.H-sides[0]-sides[2])}
}

// BoundsOf is the smallest rect containing every point; two opposite corners
// give the rect between them.
func BoundsOf(points ...Point) Rect {
	if len(points) == 0 {
		return Rect{}
	}
	x0, y0, x1, y1 := points[0].X, points[0].Y, points[0].X, points[0].Y
	for _, p := range points[1:] {
		x0, y0 = min(x0, p.X), min(y0, p.Y)
		x1, y1 = max(x1, p.X), max(y1, p.Y)
	}
	return Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// Affine is a 2D affine transform [a b c d e f]. It maps (x, y) to
// (a·x + c·y + e, b·x + d·y + f), the order of SVG's matrix().
type Affine [6]float64

// IdentityAffine is the transform that changes nothing.
var IdentityAffine = Affine{1, 0, 0, 1, 0, 0}

// Apply maps p.
func (m Affine) Apply(p Point) Point {
	return Point{m[0]*p.X + m[2]*p.Y + m[4], m[1]*p.X + m[3]*p.Y + m[5]}
}

// Then is m followed by n.
func (m Affine) Then(n Affine) Affine {
	return Affine{
		n[0]*m[0] + n[2]*m[1], n[1]*m[0] + n[3]*m[1],
		n[0]*m[2] + n[2]*m[3], n[1]*m[2] + n[3]*m[3],
		n[0]*m[4] + n[2]*m[5] + n[4], n[1]*m[4] + n[3]*m[5] + n[5],
	}
}

// Invert is the transform that undoes m. m must not collapse the plane.
func (m Affine) Invert() Affine {
	det := m[0]*m[3] - m[1]*m[2]
	a, b, c, d := m[3]/det, -m[1]/det, -m[2]/det, m[0]/det
	return Affine{a, b, c, d, -(a*m[4] + c*m[5]), -(b*m[4] + d*m[5])}
}

// Linear is m without its translation, for mapping displacements.
func (m Affine) Linear() Affine {
	m[4], m[5] = 0, 0
	return m
}

// MapRect is the bounding box of r mapped by m.
func (m Affine) MapRect(r Rect) Rect {
	c := r.Corners()
	return BoundsOf(m.Apply(c[0]), m.Apply(c[1]), m.Apply(c[2]), m.Apply(c[3]))
}

// Rotation turns the plane clockwise by deg degrees about the point about.
func Rotation(deg float64, about Point) Affine {
	s, c := math.Sincos(deg * math.Pi / 180)
	return Affine{c, s, -s, c, about.X - c*about.X + s*about.Y, about.Y - s*about.X - c*about.Y}
}

// Scaling scales the plane by sx across and sy down about the point about; a
// negative factor flips that axis.
func Scaling(sx, sy float64, about Point) Affine {
	return Affine{sx, 0, 0, sy, about.X * (1 - sx), about.Y * (1 - sy)}
}

// RoundTo rounds v to places decimal places.
func RoundTo(v float64, places int) float64 {
	p := math.Pow10(places)
	return math.Round(v*p) / p
}
