package pen

import "math"

// PolygonVertices are the corners of a regular polygon inscribed in box with
// one corner at the top. The side count is count rounded to the nearest
// integer, and at least 3.
func PolygonVertices(count float64, box Rect) []Point {
	sides := max(3, int(count+0.5))
	cx, cy := box.X+box.W/2, box.Y+box.H/2
	rx, ry := box.W/2, box.H/2
	out := make([]Point, sides)
	for i := range out {
		a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(sides)
		out[i] = Point{cx + rx*math.Cos(a), cy + ry*math.Sin(a)}
	}
	return out
}
