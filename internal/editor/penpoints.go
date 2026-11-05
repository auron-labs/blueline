package editor

// penpoints.go: pen tool (click/drag anchor points, smooth handles,
// closing) and node-edit mode for path nodes — point/handle dragging,
// smooth↔corner toggling, insertion, deletion, splitting.

import (
	"fmt"
	"math"
	"strings"

	"penpoc/internal/pen"
)

// penPoint is an editable anchor. C1/C2 are absolute doc-space control
// handles; nil means the point has no handle on that side.
type penPoint struct {
	P  P
	C1 *P // handle before the point (arrives)
	C2 *P // handle after the point (leaves)
}

// penGeometry serializes points (in coords relative to origin ox,oy) as
// an SVG path string.
func penGeometry(pts []penPoint, closed bool, ox, oy float64) string {
	if len(pts) == 0 {
		return ""
	}
	f := func(v float64) string { return fmt.Sprintf("%g", math.Round(v*100)/100) }
	var b strings.Builder
	fmt.Fprintf(&b, "M%s %s", f(pts[0].P.X-ox), f(pts[0].P.Y-oy))
	for i := 1; i <= len(pts); i++ {
		if i == len(pts) {
			if !closed {
				break
			}
		}
		var dst penPoint
		if i == len(pts) {
			dst = pts[0]
		} else {
			dst = pts[i]
		}
		prev := pts[i-1]
		if prev.C2 != nil || dst.C1 != nil {
			c1x, c1y := prev.P.X, prev.P.Y
			if prev.C2 != nil {
				c1x, c1y = prev.C2.X, prev.C2.Y
			}
			c2x, c2y := dst.P.X, dst.P.Y
			if dst.C1 != nil {
				c2x, c2y = dst.C1.X, dst.C1.Y
			}
			fmt.Fprintf(&b, " C%s %s %s %s %s %s",
				f(c1x-ox), f(c1y-oy), f(c2x-ox), f(c2y-oy), f(dst.P.X-ox), f(dst.P.Y-oy))
		} else {
			fmt.Fprintf(&b, " L%s %s", f(dst.P.X-ox), f(dst.P.Y-oy))
		}
	}
	if closed {
		b.WriteString(" Z")
	}
	return b.String()
}

// penBounds returns the doc-space bounds of points incl. handles.
func penBounds(pts []penPoint) pen.Rect {
	r := pen.Rect{}
	first := true
	grow := func(x, y float64) {
		if first {
			r = pen.Rect{X: x, Y: y}
			first = false
			return
		}
		if x < r.X {
			r.W += r.X - x
			r.X = x
		}
		if y < r.Y {
			r.H += r.Y - y
			r.Y = y
		}
		r.W = math.Max(r.W, x-r.X)
		r.H = math.Max(r.H, y-r.Y)
	}
	for _, pt := range pts {
		grow(pt.P.X, pt.P.Y)
		if pt.C1 != nil {
			grow(pt.C1.X, pt.C1.Y)
		}
		if pt.C2 != nil {
			grow(pt.C2.X, pt.C2.Y)
		}
	}
	if r.W < 1 {
		r.W = 1
	}
	if r.H < 1 {
		r.H = 1
	}
	return r
}

// geoToPen converts a parsed geometry into pen points in geometry
// coordinates. Only M/L/C/Z (single subpath) is convertible.
func geoToPen(g *geoPath) (pts []penPoint, closed bool, ok bool) {
	if g == nil || len(g.cmds) == 0 || g.cmds[0].op != 'M' {
		return nil, false, false
	}
	cur := P{float64(g.cmds[0].pts[0]), float64(g.cmds[0].pts[1])}
	pts = append(pts, penPoint{P: cur})
	for _, c := range g.cmds[1:] {
		switch c.op {
		case 'L':
			cur = P{float64(c.pts[0]), float64(c.pts[1])}
			pts = append(pts, penPoint{P: cur})
		case 'C':
			c1 := P{float64(c.pts[0]), float64(c.pts[1])}
			c2 := P{float64(c.pts[2]), float64(c.pts[3])}
			end := P{float64(c.pts[4]), float64(c.pts[5])}
			pts[len(pts)-1].C2 = &c1
			pts = append(pts, penPoint{P: end, C1: &c2})
			cur = end
		case 'Z':
			closed = true
		default:
			return nil, false, false
		}
	}
	// A closed path's final segment ends back at the first anchor;
	// merge its incoming handle instead of duplicating the point.
	if closed && len(pts) > 1 {
		last := pts[len(pts)-1]
		if math.Abs(last.P.X-pts[0].P.X) < 1e-3 && math.Abs(last.P.Y-pts[0].P.Y) < 1e-3 {
			pts[0].C1 = last.C1
			pts = pts[:len(pts)-1]
		}
	}
	return pts, closed, true
}

// ---------- pen tool ----------

// penPress handles a pen-tool click: append a corner point (drag turns
// it smooth) or close the path by clicking the first anchor.
func (s *session) penPress(dp P) {
	if len(s.penPts) == 0 {
		s.penPts = []penPoint{{P: dp}}
		return
	}
	if d := dist(dp, s.penPts[0].P); len(s.penPts) > 2 && d < 8/s.zoom {
		s.penClosed = true
		s.commitPen()
		return
	}
	s.penPts = append(s.penPts, penPoint{P: dp})
	s.drag = &gesture{kind: "penpoint", start: dp, handle: len(s.penPts) - 1}
}

// penDragPull makes the just-placed point smooth by dragging out
// symmetric handles.
func (s *session) penDragPull(dp P) {
	g := s.drag
	i := g.handle
	if i < 0 || i >= len(s.penPts) {
		return
	}
	base := s.penPts[i].P
	c2 := P{base.X + (dp.X - base.X), base.Y + (dp.Y - base.Y)}
	c1 := P{base.X - (dp.X - base.X), base.Y - (dp.Y - base.Y)}
	s.penPts[i].C2 = &c2
	s.penPts[i].C1 = &c1
}

// commitPen turns the in-progress pen path into a path node.
func (s *session) commitPen() {
	pts, closed := s.penPts, s.penClosed
	s.penPts, s.penClosed = nil, false
	if len(pts) < 2 {
		return
	}
	parent := s.drawParent()
	r := penBounds(pts)
	var created *pen.Node
	err := s.ws.Edit("Pen path", func(d *pen.Document) error {
		n := &pen.Node{Type: "path", ID: d.NewID("path"), Props: map[string]any{
			"x": r.X, "y": r.Y, "width": r.W, "height": r.H,
			"geometry": penGeometry(pts, closed, r.X, r.Y),
			"stroke":   "#202430", "strokeWidth": 2.0,
		}}
		if closed {
			n.Set("fill", "#D9D9D9")
		}
		d.AddChild(parent, n)
		created = n
		return nil
	})
	if err != nil {
		s.status = err.Error()
		return
	}
	if created != nil {
		s.refresh()
		if e := s.findPath(created.ID); e != nil {
			s.sel = []string{s.pathOf(e)}
		}
	}
}

// ---------- node-edit mode ----------

// enterPathEdit loads a path node's geometry into editable points. The
// node is first normalized so geometry coords equal doc coords minus
// the node's x/y (geometry units → doc units, no viewBox scaling).
func (s *session) enterPathEdit(e *pen.Expanded) {
	n := e.Node
	geom, _ := s.doc.EvalStr(n, "geometry", s.themeOf(e))
	g, err := parseSVGPath(geom)
	if err != nil {
		s.status = "path not editable: " + err.Error()
		return
	}
	pts, closed, ok := geoToPen(g)
	if !ok {
		s.status = "path not editable: multi-subpath or arc geometry"
		return
	}
	b, ok2 := s.boxes[e]
	if !ok2 {
		return
	}
	// Normalize: map geometry space onto the node's current box, then
	// rewrite geometry in doc coords so handles live at doc points.
	vb := g.bounds
	if vb.w <= 0 || vb.h <= 0 {
		vb = rect4{0, 0, 1, 1}
	}
	sx, sy := b.W/float64(vb.w), b.H/float64(vb.h)
	toDoc := func(p P) P {
		return P{b.X + (p.X-float64(vb.x))*sx, b.Y + (p.Y-float64(vb.y))*sy}
	}
	for i := range pts {
		pts[i].P = toDoc(pts[i].P)
		if pts[i].C1 != nil {
			c := toDoc(*pts[i].C1)
			pts[i].C1 = &c
		}
		if pts[i].C2 != nil {
			c := toDoc(*pts[i].C2)
			pts[i].C2 = &c
		}
	}
	r := penBounds(pts)
	err = s.ws.Edit("Edit path", func(d *pen.Document) error {
		if tgt := d.Find(n.ID); tgt != nil {
			n = tgt
		}
		n.Set("x", r.X)
		n.Set("y", r.Y)
		n.Set("width", r.W)
		n.Set("height", r.H)
		n.Set("geometry", penGeometry(pts, closed, r.X, r.Y))
		n.Set("viewBox", nil)
		return nil
	})
	if err != nil {
		s.status = err.Error()
		return
	}
	s.pathEdit = s.pathOf(e)
	s.editPts = pts
	s.editClosed = closed
	s.editSel = -1
}

// exitPathEdit leaves node-edit mode.
func (s *session) exitPathEdit() {
	s.pathEdit = ""
	s.editPts = nil
	s.editSel = -1
}

// editNode returns the node being point-edited.
func (s *session) editNode() *pen.Expanded {
	if s.pathEdit == "" {
		return nil
	}
	return s.byPath[s.pathEdit]
}

// writeBackPoints serializes editPts to the node's geometry.
func (s *session) writeBackPoints(label string) {
	e := s.editNode()
	if e == nil {
		return
	}
	pts, closed := s.editPts, s.editClosed
	r := penBounds(pts)
	s.ws.EditSimple(label, func(d *pen.Document) {
		n := e.Node
		if tgt := d.Find(n.ID); tgt != nil {
			n = tgt
		}
		n.Set("x", r.X)
		n.Set("y", r.Y)
		n.Set("width", r.W)
		n.Set("height", r.H)
		n.Set("geometry", penGeometry(pts, closed, r.X, r.Y))
	})
	s.refresh()
}

// pathEditPress hit-tests point/handle grips; returns true if a point
// gesture started.
func (s *session) pathEditPress(dp P, ev mods) bool {
	tol := 7 / s.zoom
	// handles first (they sit on top)
	for i, pt := range s.editPts {
		if pt.C1 != nil && dist(dp, *pt.C1) < tol {
			s.editSel = i
			s.drag = &gesture{kind: "hmove", handle: i, rotPos: map[string]P{"which": {1, 0}}, moved: true}
			s.ws.BeginGesture()
			return true
		}
		if pt.C2 != nil && dist(dp, *pt.C2) < tol {
			s.editSel = i
			s.drag = &gesture{kind: "hmove", handle: i, rotPos: map[string]P{"which": {2, 0}}, moved: true}
			s.ws.BeginGesture()
			return true
		}
	}
	for i, pt := range s.editPts {
		if dist(dp, pt.P) < tol {
			if ev.dbl {
				// double-click toggles smooth ↔ corner
				s.togglePointSmooth(i)
				return true
			}
			s.editSel = i
			s.drag = &gesture{kind: "ptmove", handle: i, start: dp, moved: true}
			s.ws.BeginGesture()
			return true
		}
	}
	if ev.alt {
		if seg, t := s.nearestSegment(dp); seg >= 0 && t > 0.05 && t < 0.95 {
			s.insertPoint(seg, t)
			return true
		}
	}
	return false
}

// mods is the modifier state pathEditPress needs.
type mods struct{ dbl, alt bool }

// togglePointSmooth switches a point between corner and smooth: smooth
// gets reflected handles; corner drops them.
func (s *session) togglePointSmooth(i int) {
	if i < 0 || i >= len(s.editPts) {
		return
	}
	pt := &s.editPts[i]
	if pt.C1 == nil && pt.C2 == nil {
		d := P{40, 0}
		c1, c2 := P{pt.P.X - d.X, pt.P.Y - d.Y}, P{pt.P.X + d.X, pt.P.Y + d.Y}
		pt.C1, pt.C2 = &c1, &c2
	} else {
		pt.C1, pt.C2 = nil, nil
	}
	s.writeBackPoints("Toggle point")
}

// nearestSegment finds the segment index (i → i+1) closest to dp.
func (s *session) nearestSegment(dp P) (seg int, t float64) {
	best := math.MaxFloat64
	n := len(s.editPts)
	last := n - 1
	if s.editClosed {
		last = n
	}
	for i := 0; i < last; i++ {
		j := (i + 1) % n
		a, b := s.editPts[i].P, s.editPts[j].P
		tt, d := segDist(dp, a, b)
		if d < best {
			best, seg, t = d, i, tt
		}
	}
	if best > 10/s.zoom {
		return -1, 0
	}
	return seg, t
}

// segDist returns parameter t and distance of p to segment a-b
// (straight-line approximation; curves use their chord).
func segDist(p, a, b P) (t, d float64) {
	dx, dy := b.X-a.X, b.Y-a.Y
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return 0, dist(p, a)
	}
	t = ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / l2
	tc := math.Max(0, math.Min(1, t))
	return t, dist(p, P{a.X + dx*tc, a.Y + dy*tc})
}

// insertPoint splits segment seg at parameter t (de Casteljau for
// curves), creating a new point there.
func (s *session) insertPoint(seg int, t float64) {
	a := s.editPts[seg]
	b := s.editPts[(seg+1)%len(s.editPts)]
	np := penPoint{P: P{a.P.X + (b.P.X-a.P.X)*t, a.P.Y + (b.P.Y-a.P.Y)*t}}
	if a.C2 != nil || b.C1 != nil {
		// de Casteljau split of cubic a.P→C2→C1→b.P
		p0, p1, p2, p3 := a.P, a.C2, b.C1, b.P
		c2, c1 := P{a.P.X, a.P.Y}, P{b.P.X, b.P.Y}
		if p1 != nil {
			c2 = *p1
		}
		if p2 != nil {
			c1 = *p2
		}
		l := func(u, v P) P { return P{u.X + (v.X-u.X)*t, u.Y + (v.Y-u.Y)*t} }
		q0, q1, q2 := l(p0, c2), l(c2, c1), l(c1, p3)
		r0, r1 := l(q0, q1), l(q1, q2)
		np.P = l(r0, r1)
		s.editPts[seg].C2 = &q0
		nb := penPoint{P: np.P, C1: &r1}
		b2 := s.editPts[(seg+1)%len(s.editPts)]
		b2.C1 = &q2
		s.editPts[(seg+1)%len(s.editPts)] = b2
		s.editPts = append(s.editPts[:seg+1], append([]penPoint{nb}, s.editPts[seg+1:]...)...)
	} else {
		s.editPts = append(s.editPts[:seg+1], append([]penPoint{np}, s.editPts[seg+1:]...)...)
	}
	s.writeBackPoints("Insert point")
}

// deletePoint removes the selected point (≥2 must remain; keeps the
// path's closed state).
func (s *session) deletePoint() {
	i := s.editSel
	if i < 0 || i >= len(s.editPts) || len(s.editPts) <= 2 {
		return
	}
	s.editPts = append(s.editPts[:i], s.editPts[i+1:]...)
	s.editSel = -1
	s.writeBackPoints("Delete point")
}

// ptMove drags point i (and its handles) by delta.
func (s *session) ptMove(i int, dp P) {
	if i < 0 || i >= len(s.editPts) {
		return
	}
	d := P{dp.X - s.drag.start.X, dp.Y - s.drag.start.Y}
	base := s.dragBase(i)
	s.editPts[i].P = P{base.P.X + d.X, base.P.Y + d.Y}
	if s.editPts[i].C1 != nil && base.C1 != nil {
		c := P{base.C1.X + d.X, base.C1.Y + d.Y}
		s.editPts[i].C1 = &c
	}
	if s.editPts[i].C2 != nil && base.C2 != nil {
		c := P{base.C2.X + d.X, base.C2.Y + d.Y}
		s.editPts[i].C2 = &c
	}
}

// dragBase stashes the point pre-drag on first move.
func (s *session) dragBase(i int) penPoint {
	if s.drag.rotPos == nil {
		s.drag.rotPos = map[string]P{}
	}
	key := fmt.Sprintf("pt%d", i)
	if _, ok := s.drag.rotPos[key]; !ok {
		pt := s.editPts[i]
		s.drag.rotPos[key] = pt.P
		if pt.C1 != nil {
			s.drag.rotPos[key+"c1"] = *pt.C1
		}
		if pt.C2 != nil {
			s.drag.rotPos[key+"c2"] = *pt.C2
		}
	}
	out := penPoint{P: s.drag.rotPos[key]}
	if p, ok := s.drag.rotPos[key+"c1"]; ok {
		c := p
		out.C1 = &c
	}
	if p, ok := s.drag.rotPos[key+"c2"]; ok {
		c := p
		out.C2 = &c
	}
	return out
}

// hMove drags handle which(1|2) of point i to dp; holding Alt breaks
// the mirror (independent handle).
func (s *session) hMove(i int, which float64, dp P, alt bool) {
	if i < 0 || i >= len(s.editPts) {
		return
	}
	pt := &s.editPts[i]
	d := dp
	if which == 1 {
		pt.C1 = &d
		if !alt && pt.C2 != nil {
			c := P{2*pt.P.X - dp.X, 2*pt.P.Y - dp.Y}
			pt.C2 = &c
		}
	} else {
		pt.C2 = &d
		if !alt && pt.C1 != nil {
			c := P{2*pt.P.X - dp.X, 2*pt.P.Y - dp.Y}
			pt.C1 = &c
		}
	}
}

func dist(a, b P) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// splitAtPoint opens a closed path at the selected anchor (the anchor
// becomes both endpoints) or splits an open path into two path nodes.
func (s *session) splitAtPoint() {
	i := s.editSel
	if i < 0 || i >= len(s.editPts) {
		return
	}
	if s.editClosed {
		// open the loop: order points so i is first and last; the first
		// endpoint loses its incoming handle, the duplicated last keeps it
		rot := append(append([]penPoint{}, s.editPts[i:]...), s.editPts[:i]...)
		c1 := rot[0].C1
		rot[0].C1 = nil
		rot = append(rot, penPoint{P: rot[0].P, C1: c1})
		s.editPts = rot
		s.editClosed = false
		s.editSel = 0
		s.writeBackPoints("Split path")
		return
	}
	if i == 0 || i == len(s.editPts)-1 {
		return // splitting at an endpoint is a no-op
	}
	tail := append([]penPoint{}, s.editPts[i:]...)
	s.editPts = s.editPts[:i+1]
	s.editSel = -1
	e := s.editNode()
	r2 := penBounds(tail)
	err := s.ws.Edit("Split path", func(d *pen.Document) error {
		if e != nil {
			n := e.Node
			if tgt := d.Find(n.ID); tgt != nil {
				n = tgt
			}
			r := penBounds(s.editPts)
			n.Set("x", r.X)
			n.Set("y", r.Y)
			n.Set("width", r.W)
			n.Set("height", r.H)
			n.Set("geometry", penGeometry(s.editPts, false, r.X, r.Y))
			nn := &pen.Node{Type: "path", ID: d.NewID("path"), Props: map[string]any{
				"x": r2.X, "y": r2.Y, "width": r2.W, "height": r2.H,
				"geometry":    penGeometry(tail, false, r2.X, r2.Y),
				"stroke":      n.Str("stroke"),
				"strokeWidth": n.NumOr("strokeWidth", 2),
			}}
			d.AddChild(n.Parent(), nn)
		}
		return nil
	})
	if err != nil {
		s.status = err.Error()
		return
	}
	s.refresh()
	s.pathEdit = ""
}

// ---------- in-canvas text editing ----------

// startTextEdit opens the overlay editor on a text or note node.
func (s *session) startTextEdit(e *pen.Expanded) {
	s.textEdit = s.pathOf(e)
	s.textBuf, _ = s.doc.EvalStr(e.Node, "content", s.themeOf(e))
	s.sel = []string{s.textEdit}
}

// liveTextEdit writes the buffer into the node on each keystroke; the
// whole edit coalesces into one undo step.
func (s *session) liveTextEdit() {
	e := s.findPath(s.textEdit)
	if e == nil {
		s.textEdit = ""
		return
	}
	s.ws.Coalesce("text:" + s.textEdit)
	s.ws.EditSimple("Edit text", func(d *pen.Document) { s.setProp(e, "content", s.textBuf) })
}

// commitTextEdit closes the overlay; the live writes already landed.
func (s *session) commitTextEdit() {
	s.textEdit = ""
	s.textBuf = ""
}
