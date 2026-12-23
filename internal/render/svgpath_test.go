package render

import (
	"math"
	"testing"
)

func TestParseSVGPathReadsNumbersRunTogether(t *testing.T) {
	g, err := ParseSVGPath("M0.5.5L1-2e1 3e-1.5")
	if err != nil {
		t.Fatal(err)
	}
	want := []Cmd{
		{Op: 'M', Pts: [6]float32{0.5, 0.5}},
		{Op: 'L', Pts: [6]float32{1, -20}},
		{Op: 'L', Pts: [6]float32{0.3, 0.5}},
	}
	if len(g.Cmds) != len(want) {
		t.Fatalf("commands = %v, want %v", g.Cmds, want)
	}
	for i := range want {
		if g.Cmds[i] != want[i] {
			t.Errorf("command %d = %v, want %v", i, g.Cmds[i], want[i])
		}
	}
}

func TestParseSVGPathReadsArcFlagsWithoutSeparators(t *testing.T) {
	for _, d := range []string{"M0 0a5 5 0 0110 0", "M0 0a5 5 0 0 1 10 0"} {
		g, err := ParseSVGPath(d)
		if err != nil {
			t.Fatalf("%q: %v", d, err)
		}
		last := g.Cmds[len(g.Cmds)-1]
		if last.Op != 'C' || math.Abs(float64(last.Pts[4]-10)) > 1e-4 || math.Abs(float64(last.Pts[5])) > 1e-4 {
			t.Errorf("%q ends with %v, want a curve to (10, 0)", d, last)
		}
		// Sweeping clockwise from (0,0) to (10,0) bulges up, to y = -5.
		if g.Bounds.Y > -4 {
			t.Errorf("%q: bounds %v do not reach the top of the arc", d, g.Bounds)
		}
	}
}
