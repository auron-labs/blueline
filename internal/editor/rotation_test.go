package editor

import (
	"blueline/internal/ble"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func near(a, b ble.Point) bool { return math.Hypot(a.X-b.X, a.Y-b.Y) < 1e-6 }

func TestQuadOverlapsRect(t *testing.T) {
	// a 100x100 square turned 45 degrees about (150,50): a diamond
	c := ble.Chain{{Box: rect(150, 50, 100, 100), Rot: 45}}
	q := drawnQuad(c, rect(150, 50, 100, 100))
	cases := []struct {
		name string
		r    ble.Rect
		want bool
	}{
		{"covers the middle", rect(140, 100, 20, 20), true},
		{"bounding-box corner", rect(80, 51, 15, 15), false},
		{"contains it", rect(0, 0, 400, 400), true},
		{"inside it", rect(145, 115, 10, 10), true},
		{"far away", rect(500, 500, 10, 10), false},
		{"touching only", rect(220.8, 100, 20, 20), false},
	}
	for _, tc := range cases {
		if got := quadOverlapsRect(q, tc.r); got != tc.want {
			t.Errorf("%s: overlap = %v, want %v", tc.name, got, tc.want)
		}
	}
	plain := drawnQuad(ble.Chain{{Box: rect(0, 0, 10, 10)}}, rect(0, 0, 10, 10))
	if quadOverlapsRect(plain, rect(10, 0, 5, 5)) || !quadOverlapsRect(plain, rect(9, 9, 5, 5)) {
		t.Error("an axis-aligned quad must overlap exactly like intersecting rects")
	}
}

func TestResizedBoxKeepsOppositeCornerFixed(t *testing.T) {
	x := ble.Transform{Box: rect(150, 50, 100, 60), Rot: 30, FlipY: true}
	anchor := func(box ble.Rect, h int) ble.Point {
		return ble.Transform{Box: box, Rot: x.Rot, FlipY: x.FlipY}.Apply(boxHandle(box, h))
	}
	for h := range 8 {
		fixed := anchor(x.Box, (h+4)%8)
		for _, constrain := range []bool{false, true} {
			nb := resizedBox(x, h, ble.Point{X: 23, Y: -17}, constrain, func(v float64) float64 { return v })
			if got := anchor(nb, (h+4)%8); !near(got, fixed) {
				t.Errorf("handle %d constrain=%v: opposite handle moved from %+v to %+v", h, constrain, fixed, got)
			}
		}
	}
}

func TestResizedBoxFollowsThePointer(t *testing.T) {
	x := ble.Transform{Box: rect(150, 50, 100, 100), Rot: 45}
	grab := x.Apply(boxHandle(x.Box, 4))
	to := ble.Point{X: grab.X + 10, Y: grab.Y + 40}
	nb := resizedBox(x, 4, ble.Point{X: 10, Y: 40}, false, func(v float64) float64 { return v })
	moved := ble.Transform{Box: nb, Rot: 45}.Apply(boxHandle(nb, 4))
	if !near(moved, to) {
		t.Errorf("dragged corner ends at %+v, want %+v", moved, to)
	}
}

const rotationFixture = `{"version":"1","children":[
 {"id":"under","type":"frame","x":0,"y":0,"width":400,"height":400,"fill":"#EEEEEE"},
 {"id":"spin","type":"rectangle","x":150,"y":50,"width":100,"height":100,"rotation":45,"fill":"#FF0000"},
 {"id":"outer","type":"frame","x":600,"y":0,"width":300,"height":100,"rotation":90,"layout":"none","fill":"#DDDDDD","children":[
  {"id":"inner","type":"rectangle","x":200,"y":20,"width":60,"height":40,"rotation":90,"fill":"#0000FF"}]}]}`

func rotationSession(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(rotationFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	return s
}

func (cv *canvas) screenOf(x, y float64) ble.Point { return cv.toScreen(ble.Point{X: x, Y: y}) }

func hitID(cv *canvas, x, y float64, deep bool) string {
	var e *ble.Expanded
	if deep {
		e = cv.hitRaw(ble.Point{X: x, Y: y})
	} else {
		e = cv.hit(ble.Point{X: x, Y: y})
	}
	if e == nil {
		return ""
	}
	return e.Node.ID
}

func TestClickHitsTheRotatedShapeNotItsBounds(t *testing.T) {
	s := rotationSession(t)
	cases := []struct {
		name string
		x, y float64
		want string
	}{
		{"middle of the diamond", 150, 120, "spin"},
		{"near its bottom point", 150, 185, "spin"},
		{"bounds corner falls through", 90, 60, "under"},
		{"unrotated box area is empty now", 240, 60, "under"},
		{"outside everything", 450, 450, ""},
	}
	for _, tc := range cases {
		if got := hitID(s, tc.x, tc.y, false); got != tc.want {
			t.Errorf("%s: hit(%v,%v) = %q, want %q", tc.name, tc.x, tc.y, got, tc.want)
		}
	}
}

func TestClickThroughTheEntryPointSelectsTheUnderlyingNode(t *testing.T) {
	s := rotationSession(t)
	s.press(s.screenOf(90, 60), ui.InputEvent{})
	s.drop(s.screenOf(90, 60), ui.InputEvent{})
	if len(s.Sel) != 1 || s.Sel[0] != "under" {
		t.Errorf("selection after clicking a bounds corner = %v, want [under]", s.Sel)
	}
	s.press(s.screenOf(150, 120), ui.InputEvent{})
	s.drop(s.screenOf(150, 120), ui.InputEvent{})
	if len(s.Sel) != 1 || s.Sel[0] != "spin" {
		t.Errorf("selection after clicking the shape = %v, want [spin]", s.Sel)
	}
}

func TestHitInRotatedChildOfRotatedParent(t *testing.T) {
	// outer turns 90 degrees about (600,0): its box covers x 500..600, y 0..300.
	// inner turns 90 degrees about its own corner (800,20) inside that frame.
	s := rotationSession(t)
	cases := []struct {
		name       string
		x, y       float64
		deep, want string
	}{
		{"inner as drawn, deep", 550, 180, "deep", "inner"},
		{"inner as drawn, shallow selects the frame", 550, 180, "", "outer"},
		{"outer only", 550, 100, "deep", "outer"},
		{"inner's layout box, outside its drawn shape", 550, 250, "deep", "outer"},
		{"outer's unrotated box is empty", 700, 50, "deep", ""},
	}
	for _, tc := range cases {
		if got := hitID(s, tc.x, tc.y, tc.deep != ""); got != tc.want {
			t.Errorf("%s: hit(%v,%v) = %q, want %q", tc.name, tc.x, tc.y, got, tc.want)
		}
	}
}

func marquee(cv *canvas, x0, y0, x1, y1 float64) {
	from, to := cv.screenOf(x0, y0), cv.screenOf(x1, y1)
	cv.press(from, ui.InputEvent{})
	cv.dragMove(to, ui.InputEvent{})
	cv.drop(to, ui.InputEvent{})
}

func contains(list []string, id string) bool {
	return slices.Contains(list, id)
}

func TestMarqueeUsesTheRotatedOutline(t *testing.T) {
	s := rotationSession(t)
	// overlaps spin's bounds corner but not the diamond; it does touch under
	marquee(s, -50, -50, 100, 70)
	if contains(s.Sel, "spin") || !contains(s.Sel, "under") {
		t.Errorf("marquee over the bounds corner selected %v, want under only", s.Sel)
	}
	// reaches into the diamond
	marquee(s, -50, -50, 150, 100)
	if !contains(s.Sel, "spin") {
		t.Errorf("marquee into the shape selected %v, want spin included", s.Sel)
	}
	// a node inside a rotated parent is tested where it is drawn
	marquee(s, 450, 150, 570, 220)
	if !contains(s.Sel, "outer") {
		t.Errorf("marquee over the rotated frame selected %v, want outer", s.Sel)
	}
	s.Sel = nil
	marquee(s, 450, 500, 700, 600)
	if len(s.Sel) != 0 {
		t.Errorf("marquee over nothing selected %v", s.Sel)
	}
}

func TestDeepMarqueeUsesTheRotatedOutline(t *testing.T) {
	s := rotationSession(t)
	deep := func(x0, y0, x1, y1 float64) {
		from, to := s.screenOf(x0, y0), s.screenOf(x1, y1)
		s.press(from, ui.InputEvent{Mods: ui.Cmd})
		s.dragMove(to, ui.InputEvent{Mods: ui.Cmd})
		s.drop(to, ui.InputEvent{})
	}
	deep(700, 20, 850, 80) // where the frame's unrotated box was
	if len(s.Sel) != 0 {
		t.Errorf("deep marquee over the unrotated box selected %v, want nothing", s.Sel)
	}
	deep(450, 150, 570, 220)
	if len(s.Sel) != 1 || s.Sel[0] != "outer" {
		t.Errorf("deep marquee over the rotated frame selected %v, want [outer]", s.Sel)
	}
}

func TestHandlesFollowTheRotatedNode(t *testing.T) {
	s := rotationSession(t)
	s.Sel = []string{"spin"}
	diamondRight := s.screenOf(220.710678, 120.710678)
	if h := s.handleAt(diamondRight); h != 2 {
		t.Errorf("handle at the drawn top-right corner = %d, want 2", h)
	}
	if h := s.handleAt(s.screenOf(250, 50)); h != -1 {
		t.Errorf("handle at the unrotated top-right corner = %d, want none", h)
	}
	pts, ok := s.handlePoints()
	if !ok || !near(pts[2], diamondRight) {
		t.Errorf("handle 2 drawn at %+v, want %+v", pts[2], diamondRight)
	}
	// just outside a drawn corner is a rotate zone
	out := ble.Point{X: diamondRight.X + 10, Y: diamondRight.Y}
	if h := s.handleAt(out); h != 9 {
		t.Errorf("zone just outside the drawn top-right corner = %d, want 9", h)
	}
}

func TestResizingARotatedNodeFromItsDrawnHandle(t *testing.T) {
	s := rotationSession(t)
	s.Sel = []string{"spin"}
	bottom := s.screenOf(150, 50+100*math.Sqrt2) // bottom-right corner as drawn
	if h := s.handleAt(bottom); h != 4 {
		t.Fatalf("handle at the drawn bottom-right corner = %d, want 4", h)
	}
	before, _ := s.quadOf(s.FindPath("spin"))
	s.press(bottom, ui.InputEvent{})
	s.dragMove(ble.Point{X: bottom.X, Y: bottom.Y + 50*s.zoom}, ui.InputEvent{})
	s.drop(bottom, ui.InputEvent{})
	s.InvalidateLayout()
	spin := s.Doc.Find("spin")
	if x, y := spin.NumOr("x", 0), spin.NumOr("y", 0); math.Abs(x-150) > 1e-6 || math.Abs(y-50) > 1e-6 {
		t.Errorf("the pinned corner moved to %v,%v", x, y)
	}
	w, h := spin.NumOr("width", 0), spin.NumOr("height", 0)
	if math.Abs(w-(100+50/math.Sqrt2)) > 0.5 || math.Abs(h-w) > 1e-6 {
		t.Errorf("size = %vx%v, want both about %v", w, h, 100+50/math.Sqrt2)
	}
	after, _ := s.quadOf(s.FindPath("spin"))
	if !near(after[0], before[0]) {
		t.Errorf("top-left corner as drawn moved from %+v to %+v", before[0], after[0])
	}
	if math.Abs(after[2].X-before[2].X) > 0.5 || math.Abs(after[2].Y-(before[2].Y+50)) > 0.5 {
		t.Errorf("dragged corner ended at %+v, want %v,%v", after[2], before[2].X, before[2].Y+50)
	}
}

func TestRotatingAnAlreadyRotatedNodeKeepsItsCentre(t *testing.T) {
	s := rotationSession(t)
	s.Sel = []string{"spin"}
	centre := ble.Point{X: 150, Y: 50 + 50*math.Sqrt2}
	corner := s.screenOf(220.710678, 120.710678)
	from := ble.Point{X: corner.X + 10, Y: corner.Y}
	c := s.screenOf(centre.X, centre.Y)
	to := ble.Point{X: c.X - (from.Y - c.Y), Y: c.Y + (from.X - c.X)} // a quarter turn clockwise about the centre
	s.press(from, ui.InputEvent{})
	s.dragMove(to, ui.InputEvent{})
	s.drop(to, ui.InputEvent{})
	s.InvalidateLayout()
	if got := s.Doc.Find("spin").NumOr("rotation", 0); math.Abs(got-135) > 1e-6 {
		t.Errorf("rotation = %v, want 135", got)
	}
	q, _ := s.quadOf(s.FindPath("spin"))
	if got := (ble.Point{X: (q[0].X + q[2].X) / 2, Y: (q[0].Y + q[2].Y) / 2}); !near(got, centre) {
		t.Errorf("centre moved from %+v to %+v", centre, got)
	}
}
