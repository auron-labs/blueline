package pen

import (
	"math"
	"testing"
)

func nearPoint(a, b Point) bool { return math.Hypot(a.X-b.X, a.Y-b.Y) < 1e-6 }

func TestTransformRoundTripAndOrder(t *testing.T) {
	x := Transform{Box: Rect{X: 10, Y: 20, W: 100, H: 40}, Rot: 90, FlipX: true}
	// the box is flipped about its centre, then rotated about its top-left
	// corner: the top-left corner lands on the top-right after the flip, and
	// 90 degrees clockwise carries (100,0) from the pivot to (0,100).
	if got := x.Apply(Point{10, 20}); !nearPoint(got, Point{10, 120}) {
		t.Errorf("apply(top-left) = %+v, want {10 120}", got)
	}
	for _, p := range []Point{{0, 0}, {10, 20}, {57, 31}, {-30, 400}} {
		if got := x.Invert(x.Apply(p)); !nearPoint(got, p) {
			t.Errorf("invert(apply(%+v)) = %+v", p, got)
		}
	}
}
