package editor

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

func near(a, b P) bool { return math.Hypot(a.X-b.X, a.Y-b.Y) < 1e-6 }

func TestXformRoundTripAndOrder(t *testing.T) {
	x := xform{box: rect(10, 20, 100, 40), rot: 90, flipX: true}
	// the box is flipped about its centre, then rotated about its top-left
	// corner: the top-left corner lands on the top-right after the flip, and
	// 90 degrees clockwise carries (100,0) from the pivot to (0,100).
	if got := x.apply(P{10, 20}); !near(got, P{10, 120}) {
		t.Errorf("apply(top-left) = %+v, want {10 120}", got)
	}
	for _, p := range []P{{0, 0}, {10, 20}, {57, 31}, {-30, 400}} {
		if got := x.invert(x.apply(p)); !near(got, p) {
			t.Errorf("invert(apply(%+v)) = %+v", p, got)
		}
	}
}

func TestQuadOverlapsRect(t *testing.T) {
	// a 100x100 square turned 45 degrees about (150,50): a diamond
	c := xchain{{box: rect(150, 50, 100, 100), rot: 45}}
	q := c.quad(rect(150, 50, 100, 100))
	cases := []struct {
		name string
		r    pen.Rect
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
	plain := xchain{{box: rect(0, 0, 10, 10)}}.quad(rect(0, 0, 10, 10))
	if quadOverlapsRect(plain, rect(10, 0, 5, 5)) || !quadOverlapsRect(plain, rect(9, 9, 5, 5)) {
		t.Error("an axis-aligned quad must overlap exactly like intersecting rects")
	}
}

func TestResizedBoxKeepsOppositeCornerFixed(t *testing.T) {
	x := xform{box: rect(150, 50, 100, 60), rot: 30, flipY: true}
	anchor := func(box pen.Rect, h int) P {
		return xform{box: box, rot: x.rot, flipY: x.flipY}.apply(boxHandle(box, h))
	}
	for h := 0; h < 8; h++ {
		fixed := anchor(x.box, (h+4)%8)
		for _, constrain := range []bool{false, true} {
			nb := x.resizedBox(h, P{23, -17}, constrain, func(v float64) float64 { return v })
			if got := anchor(nb, (h+4)%8); !near(got, fixed) {
				t.Errorf("handle %d constrain=%v: opposite handle moved from %+v to %+v", h, constrain, fixed, got)
			}
		}
	}
}

func TestResizedBoxFollowsThePointer(t *testing.T) {
	x := xform{box: rect(150, 50, 100, 100), rot: 45}
	grab := x.apply(boxHandle(x.box, 4))
	to := P{grab.X + 10, grab.Y + 40}
	nb := x.resizedBox(4, P{10, 40}, false, func(v float64) float64 { return v })
	moved := xform{box: nb, rot: 45}.apply(boxHandle(nb, 4))
	if !near(moved, to) {
		t.Errorf("dragged corner ends at %+v, want %+v", moved, to)
	}
}

const rotationFixture = `{"version":"2.22","children":[
 {"id":"under","type":"frame","x":0,"y":0,"width":400,"height":400,"fill":"#EEEEEE"},
 {"id":"spin","type":"rectangle","x":150,"y":50,"width":100,"height":100,"rotation":45,"fill":"#FF0000"},
 {"id":"outer","type":"frame","x":600,"y":0,"width":300,"height":100,"rotation":90,"layout":"none","fill":"#DDDDDD","children":[
  {"id":"inner","type":"rectangle","x":200,"y":20,"width":60,"height":40,"rotation":90,"fill":"#0000FF"}]}]}`

func rotationSession(t *testing.T) *session {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(rotationFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return s
}

func (s *session) screenOf(x, y float64) P { return s.toScreen(P{x, y}) }

func hitID(s *session, x, y float64, deep bool) string {
	var e *pen.Expanded
	if deep {
		e = s.hitRaw(P{x, y})
	} else {
		e = s.hit(P{x, y})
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
	if len(s.sel) != 1 || s.sel[0] != "under" {
		t.Errorf("selection after clicking a bounds corner = %v, want [under]", s.sel)
	}
	s.press(s.screenOf(150, 120), ui.InputEvent{})
	s.drop(s.screenOf(150, 120), ui.InputEvent{})
	if len(s.sel) != 1 || s.sel[0] != "spin" {
		t.Errorf("selection after clicking the shape = %v, want [spin]", s.sel)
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

func marquee(s *session, x0, y0, x1, y1 float64) {
	from, to := s.screenOf(x0, y0), s.screenOf(x1, y1)
	s.press(from, ui.InputEvent{})
	s.dragMove(to, ui.InputEvent{})
	s.drop(to, ui.InputEvent{})
}

func contains(list []string, id string) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}

func TestMarqueeUsesTheRotatedOutline(t *testing.T) {
	s := rotationSession(t)
	// overlaps spin's bounds corner but not the diamond; it does touch under
	marquee(s, -50, -50, 100, 70)
	if contains(s.sel, "spin") || !contains(s.sel, "under") {
		t.Errorf("marquee over the bounds corner selected %v, want under only", s.sel)
	}
	// reaches into the diamond
	marquee(s, -50, -50, 150, 100)
	if !contains(s.sel, "spin") {
		t.Errorf("marquee into the shape selected %v, want spin included", s.sel)
	}
	// a node inside a rotated parent is tested where it is drawn
	marquee(s, 450, 150, 570, 220)
	if !contains(s.sel, "outer") {
		t.Errorf("marquee over the rotated frame selected %v, want outer", s.sel)
	}
	s.sel = nil
	marquee(s, 450, 500, 700, 600)
	if len(s.sel) != 0 {
		t.Errorf("marquee over nothing selected %v", s.sel)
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
	if len(s.sel) != 0 {
		t.Errorf("deep marquee over the unrotated box selected %v, want nothing", s.sel)
	}
	deep(450, 150, 570, 220)
	if len(s.sel) != 1 || s.sel[0] != "outer" {
		t.Errorf("deep marquee over the rotated frame selected %v, want [outer]", s.sel)
	}
}

func TestHandlesFollowTheRotatedNode(t *testing.T) {
	s := rotationSession(t)
	s.sel = []string{"spin"}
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
	out := P{diamondRight.X + 10, diamondRight.Y}
	if h := s.handleAt(out); h != 9 {
		t.Errorf("zone just outside the drawn top-right corner = %d, want 9", h)
	}
}

func TestResizingARotatedNodeFromItsDrawnHandle(t *testing.T) {
	s := rotationSession(t)
	s.sel = []string{"spin"}
	bottom := s.screenOf(150, 50+100*math.Sqrt2) // bottom-right corner as drawn
	if h := s.handleAt(bottom); h != 4 {
		t.Fatalf("handle at the drawn bottom-right corner = %d, want 4", h)
	}
	before, _ := s.quadOf(s.findPath("spin"))
	s.press(bottom, ui.InputEvent{})
	s.dragMove(P{bottom.X, bottom.Y + 50*s.zoom}, ui.InputEvent{})
	s.drop(bottom, ui.InputEvent{})
	s.refresh()
	spin := s.doc.Find("spin")
	if x, y := spin.NumOr("x", 0), spin.NumOr("y", 0); math.Abs(x-150) > 1e-6 || math.Abs(y-50) > 1e-6 {
		t.Errorf("the pinned corner moved to %v,%v", x, y)
	}
	w, h := spin.NumOr("width", 0), spin.NumOr("height", 0)
	if math.Abs(w-(100+50/math.Sqrt2)) > 0.5 || math.Abs(h-w) > 1e-6 {
		t.Errorf("size = %vx%v, want both about %v", w, h, 100+50/math.Sqrt2)
	}
	after, _ := s.quadOf(s.findPath("spin"))
	if !near(after[0], before[0]) {
		t.Errorf("top-left corner as drawn moved from %+v to %+v", before[0], after[0])
	}
	if math.Abs(after[2].X-before[2].X) > 0.5 || math.Abs(after[2].Y-(before[2].Y+50)) > 0.5 {
		t.Errorf("dragged corner ended at %+v, want %v,%v", after[2], before[2].X, before[2].Y+50)
	}
}

func TestRotatingAnAlreadyRotatedNodeKeepsItsCentre(t *testing.T) {
	s := rotationSession(t)
	s.sel = []string{"spin"}
	centre := P{150, 50 + 50*math.Sqrt2}
	corner := s.screenOf(220.710678, 120.710678)
	from := P{corner.X + 10, corner.Y}
	c := s.screenOf(centre.X, centre.Y)
	to := P{c.X - (from.Y - c.Y), c.Y + (from.X - c.X)} // a quarter turn clockwise about the centre
	s.press(from, ui.InputEvent{})
	s.dragMove(to, ui.InputEvent{})
	s.drop(to, ui.InputEvent{})
	s.refresh()
	if got := s.doc.Find("spin").NumOr("rotation", 0); math.Abs(got-135) > 1e-6 {
		t.Errorf("rotation = %v, want 135", got)
	}
	q, _ := s.quadOf(s.findPath("spin"))
	if got := (P{(q[0].X + q[2].X) / 2, (q[0].Y + q[2].Y) / 2}); !near(got, centre) {
		t.Errorf("centre moved from %+v to %+v", centre, got)
	}
}
