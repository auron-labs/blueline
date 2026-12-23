package render

import (
	"math"
	"testing"

	"github.com/auron-labs/mygo/ui"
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

func TestSVGPathParser(t *testing.T) {
	g, err := ParseSVGPath("M0 0 L10 0 L10 10 Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Cmds) != 4 {
		t.Fatalf("cmds = %d", len(g.Cmds))
	}
	if g.Bounds.W != 10 || g.Bounds.H != 10 {
		t.Fatalf("bounds = %+v", g.Bounds)
	}
	g2, err := ParseSVGPath("m5 5 c0 10 20 10 20 0 z")
	if err != nil {
		t.Fatal(err)
	}
	if len(g2.Cmds) != 3 {
		t.Fatalf("relative cmds = %d", len(g2.Cmds))
	}
	g3, err := ParseSVGPath("M5 5 L-3 8 L4 20")
	if err != nil {
		t.Fatal(err)
	}
	if want := (ui.Rect{X: -3, Y: 5, W: 8, H: 15}); g3.Bounds != want {
		t.Fatalf("off-origin bounds = %+v, want %+v", g3.Bounds, want)
	}
}
