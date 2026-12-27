package editor

import (
	"blueline/internal/ble"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

// walkSnap is the reference snapTargets must match: every layer but the
// moving one and its descendants considered in turn, in a walk of the layout.
func walkSnap(cv *canvas, moving string, mx, my [3]float64, tol float64) (cx, cy snapAxis) {
	cx.tol, cy.tol = tol, tol
	consider := func(s *snapAxis, from, to float64) {
		d := to - from
		if math.Abs(d) <= s.tol && (!s.ok || math.Abs(d) < math.Abs(s.delta)) {
			s.ok, s.delta, s.at = true, d, to
		}
	}
	laid := cv.layout()
	var visit func(list []*ble.Expanded)
	visit = func(list []*ble.Expanded) {
		for _, e := range list {
			if e.Path() == moving {
				continue
			}
			if b, ok := laid.Boxes.Get(e); ok {
				for _, edge := range [3]float64{b.X, b.X + b.W/2, b.X + b.W} {
					for _, m := range mx {
						consider(&cx, m, edge)
					}
				}
				for _, edge := range [3]float64{b.Y, b.Y + b.H/2, b.Y + b.H} {
					for _, m := range my {
						consider(&cy, m, edge)
					}
				}
			}
			visit(e.Children)
		}
	}
	visit(laid.Roots)
	return cx, cy
}

// checkSnapMatchesWalk compares the gesture's snapping with walkSnap for many
// positions of the moving box around the targets, at several zooms.
func checkSnapMatchesWalk(t *testing.T, cv *canvas, g *gesture, rng *rand.Rand) {
	t.Helper()
	var moving string
	var box ble.Rect
	for path, b := range g.baseBox {
		moving, box = path, b
	}
	laid := cv.layout()
	bounds, _ := laid.Bounds()
	for i := range 100 {
		tol := 6 / []float64{0.1, 0.5, 1, 2, 8}[i%5]
		x := bounds.X + rng.Float64()*bounds.W
		y := bounds.Y + rng.Float64()*bounds.H
		if i%4 == 0 { // land on whole numbers, where edges and ties are
			x, y = math.Round(x), math.Round(y)
		}
		mx := [3]float64{x, x + box.W/2, x + box.W}
		my := [3]float64{y, y + box.H/2, y + box.H}
		gx, gy := &snapAxis{tol: tol}, &snapAxis{tol: tol}
		cv.snapTargetsFor(g, laid, moving).snap(laid, mx, my, gx, gy)
		wx, wy := walkSnap(cv, moving, mx, my, tol)
		if *gx != wx || *gy != wy {
			t.Fatalf("moving %s to (%g, %g) with tolerance %g snapped x %+v y %+v, want x %+v y %+v", moving, x, y, tol, *gx, *gy, wx, wy)
		}
	}
}

func moveGesture(t *testing.T, cv *canvas, path string) *gesture {
	t.Helper()
	e := cv.FindPath(path)
	if e == nil {
		t.Fatalf("no layer %s", path)
	}
	b := cv.layout().Boxes.At(e)
	cv.Sel = []string{path}
	return &gesture{kind: gestMove, baseBox: map[string]ble.Rect{path: b}, basePos: map[string]ble.Point{path: {X: b.X, Y: b.Y}}}
}

func TestSnapMatchesConsideringEveryLayer(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 0)) //nolint:gosec // a seeded generator makes a failure repeatable
	for _, path := range []string{"s0", "s7", "s3/s3-hd", "s0/s0-hd/s0-hd-title"} {
		cv := newBenchEditor(t).cv
		g := moveGesture(t, cv, path)
		checkSnapMatchesWalk(t, cv, g, rng)
		// Moving lays the layer out again; the targets of the others are kept
		// and must still match.
		for step := range 3 {
			cv.applyMove(g, float64(step*37), float64(step*-23), false)
			checkSnapMatchesWalk(t, cv, g, rng)
		}
	}
}

// Of two edges equally far from the moving box, the first a walk of the
// layers reaches wins, whatever side it is on.
func TestSnapTiesGoToTheFirstLayer(t *testing.T) {
	for _, order := range [][2]string{{"right", "left"}, {"left", "right"}} {
		layers := map[string]string{
			"left":  `{"type":"rectangle","id":"left","x":0,"y":0,"width":47,"height":10}`,
			"right": `{"type":"rectangle","id":"right","x":53,"y":300,"width":100,"height":10}`,
		}
		src := `{"version":"1","children":[` + layers[order[0]] + `,` + layers[order[1]] +
			`,{"type":"rectangle","id":"m","x":200,"y":150,"width":40,"height":10}]}`
		doc, err := ble.Parse(strings.NewReader(src), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		cv := newCanvas(doc)
		g := moveGesture(t, cv, "m")
		// The moving box's left edge at 50 is 3 from left's right edge and 3
		// from right's left edge; no other edges are as near.
		mx := [3]float64{50, 70, 90}
		my := [3]float64{150, 155, 160}
		gx, gy := &snapAxis{tol: 6}, &snapAxis{tol: 6}
		cv.snapTargetsFor(g, cv.layout(), "m").snap(cv.layout(), mx, my, gx, gy)
		wx, _ := walkSnap(cv, "m", mx, my, 6)
		if *gx != wx {
			t.Fatalf("with %s first, snapped %+v, want %+v", order[0], *gx, wx)
		}
		if want := map[string]float64{"left": 47, "right": 53}[order[0]]; gx.at != want {
			t.Fatalf("with %s first, snapped to %g, want %g", order[0], gx.at, want)
		}
	}
}
