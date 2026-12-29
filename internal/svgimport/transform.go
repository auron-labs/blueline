package svgimport

// transform.go reads SVG transform lists and viewBox placement.

import (
	"blueline/internal/ble"
	"math"
	"strings"
)

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) < 1e7 }

// parseTransform reads a transform list; its last function applies first.
// Reading stops at the first it cannot read.
func parseTransform(s string) ble.Affine {
	m := ble.IdentityAffine
	for {
		name, rest, ok := strings.Cut(s, "(")
		if !ok {
			return m
		}
		args, after, ok := strings.Cut(rest, ")")
		if !ok {
			return m
		}
		s = after
		next, ok := transformOf(strings.Trim(name, " \t\r\n,"), numbers(args))
		if !ok {
			return m
		}
		m = next.Then(m)
	}
}

func transformOf(name string, v []float64) (ble.Affine, bool) {
	arg := func(i int, otherwise float64) float64 {
		if i < len(v) {
			return v[i]
		}
		return otherwise
	}
	if len(v) == 0 {
		return ble.IdentityAffine, false
	}
	switch name {
	case "matrix":
		if len(v) != 6 {
			return ble.IdentityAffine, false
		}
		return ble.Affine(v), true
	case "translate":
		return ble.Affine{1, 0, 0, 1, v[0], arg(1, 0)}, true
	case "scale":
		return ble.Affine{v[0], 0, 0, arg(1, v[0]), 0, 0}, true
	case "rotate":
		return ble.Rotation(v[0], ble.Point{X: arg(1, 0), Y: arg(2, 0)}), true
	case "skewX":
		return ble.Affine{1, 0, math.Tan(v[0] * math.Pi / 180), 1, 0, 0}, true
	case "skewY":
		return ble.Affine{1, math.Tan(v[0] * math.Pi / 180), 0, 1, 0, 0}, true
	}
	return ble.IdentityAffine, false
}

// viewBoxTransform maps the view box vb onto a viewport of w by h at the
// origin, as preserveAspectRatio says.
func viewBoxTransform(vb ble.Rect, w, h float64, preserve string) ble.Affine {
	sx, sy := w/vb.W, h/vb.H
	fields := strings.Fields(preserve)
	align := "xMidYMid"
	if len(fields) > 0 {
		align = fields[0]
	}
	tx, ty := 0.0, 0.0
	if align != "none" {
		s := min(sx, sy)
		if len(fields) > 1 && fields[1] == "slice" {
			s = max(sx, sy)
		}
		sx, sy = s, s
		place := func(at string, room float64) float64 {
			switch at {
			case "Min":
				return 0
			case "Max":
				return room
			}
			return room / 2
		}
		if len(align) == 8 {
			tx, ty = place(align[1:4], w-vb.W*s), place(align[5:8], h-vb.H*s)
		}
	}
	return ble.Affine{sx, 0, 0, sy, tx - vb.X*sx, ty - vb.Y*sy}
}

// viewBox reads a viewBox attribute with a size.
func viewBox(s string) (ble.Rect, bool) {
	v := numbers(s)
	if len(v) != 4 || v[2] <= 0 || v[3] <= 0 {
		return ble.Rect{}, false
	}
	return ble.Rect{X: v[0], Y: v[1], W: v[2], H: v[3]}, true
}

// axisAligned reports whether m keeps rectangles upright.
func axisAligned(m ble.Affine) bool { return math.Abs(m[1]) < 1e-9 && math.Abs(m[2]) < 1e-9 }

// strokeScale is what m makes of a stroke's width, and whether it does so the
// same in every direction.
func strokeScale(m ble.Affine) (scale float64, uniform bool) {
	x, y := math.Hypot(m[0], m[1]), math.Hypot(m[2], m[3])
	scale = math.Sqrt(math.Abs(m[0]*m[3] - m[1]*m[2]))
	return scale, math.Abs(x-y) <= 0.01*max(x, y) && math.Abs(m[0]*m[2]+m[1]*m[3]) <= 0.01*x*y
}
