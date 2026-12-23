package ble

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

func nearPt(a, b Point) bool { return near(a.X, b.X) && near(a.Y, b.Y) }

func TestLinearHandlesFollowRotation(t *testing.T) {
	const w, h = 200.0, 100.0
	cases := []struct {
		rotation   float64
		start, end Point
	}{
		{180, Point{100, 0}, Point{100, 100}}, // down: top to bottom
		{0, Point{100, 100}, Point{100, 0}},   // up
		{90, Point{200, 50}, Point{0, 50}},    // left
		{270, Point{0, 50}, Point{200, 50}},   // right
	}
	for _, c := range cases {
		g := GradientSpec{Type: "linear", CenterX: 0.5, CenterY: 0.5, SizeW: 1, SizeH: 1, Rotation: c.rotation}
		start, end := g.LinearLine(w, h)
		if !nearPt(start, c.start) || !nearPt(end, c.end) {
			t.Errorf("rotation %v: line %v -> %v, want %v -> %v", c.rotation, start, end, c.start, c.end)
		}
	}
	diag := GradientSpec{Type: "linear", CenterX: 0.5, CenterY: 0.5, SizeW: 1, SizeH: 0.5, Rotation: 225}
	start, end := diag.LinearLine(w, h)
	if got := end.Sub(start).length(); !near(got, 0.5*(w+h)/math.Sqrt2) {
		t.Errorf("half-size diagonal length = %v", got)
	}
}

func TestGradientHandleDragRoundTrip(t *testing.T) {
	const w, h = 240.0, 120.0
	specs := []GradientSpec{
		{Type: "linear", CenterX: 0.4, CenterY: 0.6, SizeW: 1, SizeH: 0.7, Rotation: 30},
		{Type: "radial", CenterX: 0.3, CenterY: 0.5, SizeW: 0.8, SizeH: 1.2, Rotation: 40},
		{Type: "angular", CenterX: 0.5, CenterY: 0.5, SizeW: 1, SizeH: 1, Rotation: 75},
	}
	for _, g := range specs {
		for _, hd := range GradientHandles(g, []float64{0, 1}, w, h) {
			if hd.Kind == HandleStop {
				continue
			}
			got := DragGradientHandle(g, hd.Kind, hd.At, w, h)
			if !near(got.CenterX, g.CenterX) || !near(got.CenterY, g.CenterY) || !near(got.SizeH, g.SizeH) ||
				!near(got.SizeW, g.SizeW) || !near(normDegrees(got.Rotation-g.Rotation+180), 180) {
				t.Errorf("%s %s: dragging a handle onto itself changed %+v to %+v", g.Type, hd.Kind, g, got)
			}
		}
	}
}

func TestDraggingALinearEndKeepsTheOtherFixed(t *testing.T) {
	const w, h = 200.0, 100.0
	g := GradientSpec{Type: "linear", CenterX: 0.5, CenterY: 0.5, SizeW: 1, SizeH: 1, Rotation: 180}
	start, _ := g.LinearLine(w, h)
	moved := DragGradientHandle(g, HandleEnd, Point{150, 80}, w, h)
	gotStart, gotEnd := moved.LinearLine(w, h)
	if !nearPt(gotStart, start) || !nearPt(gotEnd, Point{150, 80}) {
		t.Errorf("line = %v -> %v, want %v -> (150,80)", gotStart, gotEnd, start)
	}
}

func TestRadialRadiiAndStops(t *testing.T) {
	const w, h = 200.0, 100.0
	g := GradientSpec{Type: "radial", CenterX: 0.5, CenterY: 0.5, SizeW: 1, SizeH: 1}
	hs := GradientHandles(g, []float64{0, 0.5}, w, h)
	if !nearPt(hs[1].At, Point{200, 50}) || !nearPt(hs[2].At, Point{100, 100}) {
		t.Errorf("radius handles = %v %v", hs[1].At, hs[2].At)
	}
	if hs[4].Kind != HandleStop || !nearPt(hs[4].At, Point{150, 50}) {
		t.Errorf("second stop = %+v", hs[4])
	}
	if got := DragGradientHandle(g, HandleRadiusX, Point{150, 50}, w, h); !near(got.SizeW, 0.5) || got.SizeH != 1 {
		t.Errorf("size after dragging the x radius = %v x %v", got.SizeW, got.SizeH)
	}
	if got := GradientStopAt(g, Point{175, 90}, w, h); !near(got, 0.75) {
		t.Errorf("stop at = %v, want 0.75", got)
	}
	if got := GradientStopAt(g, Point{900, 0}, w, h); got != 1 {
		t.Errorf("stop beyond the end = %v, want 1", got)
	}
}

func TestCSSLinearMatchesDefaultAndOffsets(t *testing.T) {
	const w, h = 200.0, 100.0
	g := GradientSpec{Type: "linear", CenterX: 0.5, CenterY: 0.5, SizeW: 1, SizeH: 1, Rotation: 90}
	angle, from, to := CSSLinear(g, w, h)
	if angle != 270 || !near(from, 0) || !near(to, 1) {
		t.Errorf("default = %v %v %v, want the box's own gradient line at 270", angle, from, to)
	}
	g.SizeH = 0.5
	if _, from, to := CSSLinear(g, w, h); !near(from, 0.25) || !near(to, 0.75) {
		t.Errorf("half size = %v..%v", from, to)
	}
	g.CenterX = 0.75 // the whole line slides along its direction (leftwards, so it moves away from the tail)
	if _, from, to := CSSLinear(g, w, h); !near(from, 0) || !near(to, 0.5) {
		t.Errorf("shifted = %v..%v", from, to)
	}
}

func TestReadAndWriteGradient(t *testing.T) {
	paint := map[string]any{"type": "gradient", "colors": []any{map[string]any{"color": "#000", "position": 0.25}}}
	g := ReadGradient(paint)
	if g.Type != "linear" || g.CenterX != 0.5 || g.SizeH != 1 || g.Rotation != 0 {
		t.Errorf("defaults = %+v", g)
	}
	g.Rotation, g.CenterX = -90, 0.2
	WriteGradient(paint, g)
	if paint["rotation"] != 270.0 || paint["center"].(map[string]any)["x"] != 0.2 {
		t.Errorf("written = %v", paint)
	}
	if got := StopPositions(paint); len(got) != 1 || got[0] != 0.25 {
		t.Errorf("stops = %v", got)
	}
}
