package editor

// penpoints.go: pen tool (click/drag anchor points, smooth handles,
// closing) and node-edit mode for path nodes — point/handle dragging,
// smooth↔corner toggling, insertion, deletion, splitting.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// penPoint is an editable anchor. C1/C2 are absolute doc-space control
// handles; nil means the point has no handle on that side.
type penPoint struct {
	P  P
	C1 *P // handle before the point (arrives)
	C2 *P // handle after the point (leaves)
}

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

func penBounds(pts []penPoint) ble.Rect {
	r := ble.Rect{}
	first := true
	grow := func(x, y float64) {
		if first {
			r = ble.Rect{X: x, Y: y}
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
func geoToPen(g *render.Geometry) (pts []penPoint, closed bool, ok bool) {
	if g == nil || len(g.Cmds) == 0 || g.Cmds[0].Op != 'M' {
		return nil, false, false
	}
	cur := P{float64(g.Cmds[0].Pts[0]), float64(g.Cmds[0].Pts[1])}
	pts = append(pts, penPoint{P: cur})
	for _, c := range g.Cmds[1:] {
		switch c.Op {
		case 'L':
			cur = P{float64(c.Pts[0]), float64(c.Pts[1])}
			pts = append(pts, penPoint{P: cur})
		case 'C':
			c1 := P{float64(c.Pts[0]), float64(c.Pts[1])}
			c2 := P{float64(c.Pts[2]), float64(c.Pts[3])}
			end := P{float64(c.Pts[4]), float64(c.Pts[5])}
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

// penPress handles a pen-tool click: append a corner point (drag turns
// it smooth) or close the path by clicking the first anchor.
func (cv *canvas) penPress(dp P) {
	if !cv.pen.active() {
		cv.pen.pts = []penPoint{{P: dp}}
		return
	}
	if d := dist(dp, cv.pen.pts[0].P); len(cv.pen.pts) > 2 && d < 8/cv.zoom {
		cv.pen.closed = true
		cv.commitPen()
		return
	}
	cv.pen.pts = append(cv.pen.pts, penPoint{P: dp})
	cv.drag = &gesture{kind: gestPenPoint, mode: &cv.pen, start: dp, handle: len(cv.pen.pts) - 1}
}

// penDragPull makes the just-placed point smooth by dragging out
// symmetric handles.
func (cv *canvas) penDragPull(dp P) {
	g := cv.drag
	i := g.handle
	if i < 0 || i >= len(cv.pen.pts) {
		return
	}
	base := cv.pen.pts[i].P
	c2 := P{base.X + (dp.X - base.X), base.Y + (dp.Y - base.Y)}
	c1 := P{base.X - (dp.X - base.X), base.Y - (dp.Y - base.Y)}
	cv.pen.pts[i].C2 = &c2
	cv.pen.pts[i].C1 = &c1
}

func (cv *canvas) commitPen() {
	pts, closed := cv.pen.pts, cv.pen.closed
	cv.pen.pts, cv.pen.closed = nil, false
	if len(pts) < 2 {
		return
	}
	parent := cv.DrawParent()
	r := penBounds(pts)
	o := cv.drawOrigin()
	var created *ble.Node
	err := cv.WS.Edit("Pen path", func(d *ble.Document) error {
		n := &ble.Node{Type: "path", ID: d.NewID("path"), Props: map[string]any{
			"x": r.X - o.X, "y": r.Y - o.Y, "width": r.W, "height": r.H,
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
		cv.Status = err.Error()
		return
	}
	if created != nil {
		_ = cv.SelectByID([]string{created.ID})
	}
}

// enterPathEdit loads a path node's geometry into editable points. The
// node is first normalized so geometry coords equal doc coords minus
// the node's x/y (geometry units → doc units, no viewBox scaling).
func (cv *canvas) enterPathEdit(e *ble.Expanded) {
	n := e.Node
	path := e.Path()
	geom, _ := cv.Doc.EvalStr(n, "geometry", cv.Doc.ThemeAt(e))
	g, err := render.ParseSVGPath(geom)
	if err != nil {
		cv.Status = "path not editable: " + err.Error()
		return
	}
	pts, closed, ok := geoToPen(g)
	if !ok {
		cv.Status = "path not editable: multi-subpath or arc geometry"
		return
	}
	b, ok2 := cv.layout().Boxes[e]
	if !ok2 {
		return
	}
	// Normalize: map geometry space onto the node's current box, then
	// rewrite geometry in doc coords so handles live at doc points.
	vb := g.Bounds
	if vb.W <= 0 || vb.H <= 0 {
		vb = ui.Rect{W: 1, H: 1}
	}
	sx, sy := b.W/float64(vb.W), b.H/float64(vb.H)
	toDoc := func(p P) P {
		return P{b.X + (p.X-float64(vb.X))*sx, b.Y + (p.Y-float64(vb.Y))*sy}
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
	o := cv.parentOrigin(e)
	err = cv.WS.Edit("Edit path", func(d *ble.Document) error {
		if tgt := d.Find(n.ID); tgt != nil {
			n = tgt
		}
		n.Set("x", r.X-o.X)
		n.Set("y", r.Y-o.Y)
		n.Set("width", r.W)
		n.Set("height", r.H)
		n.Set("geometry", penGeometry(pts, closed, r.X, r.Y))
		n.Set("viewBox", nil)
		return nil
	})
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.pathEdit.path = path
	cv.pathEdit.pts = pts
	cv.pathEdit.closed = closed
	cv.pathEdit.sel = -1
}

func (cv *canvas) exitPathEdit() {
	cv.pathEdit.path = ""
	cv.pathEdit.pts = nil
	cv.pathEdit.sel = -1
}

func (cv *canvas) editNode() *ble.Expanded {
	if !cv.pathEdit.active() {
		return nil
	}
	return cv.FindPath(cv.pathEdit.path)
}

func (cv *canvas) writeBackPoints(label string) {
	e := cv.editNode()
	if e == nil {
		return
	}
	pts, closed := cv.pathEdit.pts, cv.pathEdit.closed
	r := penBounds(pts)
	o := cv.parentOrigin(e)
	cv.WS.EditSimple(label, func(d *ble.Document) {
		n := e.Node
		if tgt := d.Find(n.ID); tgt != nil {
			n = tgt
		}
		n.Set("x", r.X-o.X)
		n.Set("y", r.Y-o.Y)
		n.Set("width", r.W)
		n.Set("height", r.H)
		n.Set("geometry", penGeometry(pts, closed, r.X, r.Y))
	})
}

// pathEditPress hit-tests point/handle grips; returns true if a point
// gesture started.
func (cv *canvas) pathEditPress(dp P, ev mods) bool {
	tol := 7 / cv.zoom
	// handles first (they sit on top)
	for i, pt := range cv.pathEdit.pts {
		if pt.C1 != nil && dist(dp, *pt.C1) < tol {
			cv.pathEdit.sel = i
			cv.drag = &gesture{kind: gestHandleMove, mode: &cv.pathEdit, handle: i, rotPos: map[string]P{"which": {1, 0}}, moved: true}
			cv.WS.BeginGesture()
			return true
		}
		if pt.C2 != nil && dist(dp, *pt.C2) < tol {
			cv.pathEdit.sel = i
			cv.drag = &gesture{kind: gestHandleMove, mode: &cv.pathEdit, handle: i, rotPos: map[string]P{"which": {2, 0}}, moved: true}
			cv.WS.BeginGesture()
			return true
		}
	}
	for i, pt := range cv.pathEdit.pts {
		if dist(dp, pt.P) < tol {
			if ev.dbl {
				cv.togglePointSmooth(i)
				return true
			}
			cv.pathEdit.sel = i
			cv.drag = &gesture{kind: gestPointMove, mode: &cv.pathEdit, handle: i, start: dp, moved: true}
			cv.WS.BeginGesture()
			return true
		}
	}
	if ev.alt {
		if seg, t := cv.nearestSegment(dp); seg >= 0 && t > 0.05 && t < 0.95 {
			cv.insertPoint(seg, t)
			return true
		}
	}
	return false
}

type mods struct{ dbl, alt bool }

// togglePointSmooth switches a point between corner and smooth: smooth
// gets reflected handles; corner drops them.
func (cv *canvas) togglePointSmooth(i int) {
	if i < 0 || i >= len(cv.pathEdit.pts) {
		return
	}
	pt := &cv.pathEdit.pts[i]
	if pt.C1 == nil && pt.C2 == nil {
		d := P{40, 0}
		c1, c2 := P{pt.P.X - d.X, pt.P.Y - d.Y}, P{pt.P.X + d.X, pt.P.Y + d.Y}
		pt.C1, pt.C2 = &c1, &c2
	} else {
		pt.C1, pt.C2 = nil, nil
	}
	cv.writeBackPoints("Toggle point")
}

// nearestSegment finds the segment index (i → i+1) closest to dp.
func (cv *canvas) nearestSegment(dp P) (seg int, t float64) {
	best := math.MaxFloat64
	n := len(cv.pathEdit.pts)
	last := n - 1
	if cv.pathEdit.closed {
		last = n
	}
	for i := range last {
		j := (i + 1) % n
		a, b := cv.pathEdit.pts[i].P, cv.pathEdit.pts[j].P
		tt, d := segDist(dp, a, b)
		if d < best {
			best, seg, t = d, i, tt
		}
	}
	if best > 10/cv.zoom {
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
func (cv *canvas) insertPoint(seg int, t float64) {
	a := cv.pathEdit.pts[seg]
	b := cv.pathEdit.pts[(seg+1)%len(cv.pathEdit.pts)]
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
		cv.pathEdit.pts[seg].C2 = &q0
		nb := penPoint{P: np.P, C1: &r1}
		b2 := cv.pathEdit.pts[(seg+1)%len(cv.pathEdit.pts)]
		b2.C1 = &q2
		cv.pathEdit.pts[(seg+1)%len(cv.pathEdit.pts)] = b2
		cv.pathEdit.pts = append(cv.pathEdit.pts[:seg+1], append([]penPoint{nb}, cv.pathEdit.pts[seg+1:]...)...)
	} else {
		cv.pathEdit.pts = append(cv.pathEdit.pts[:seg+1], append([]penPoint{np}, cv.pathEdit.pts[seg+1:]...)...)
	}
	cv.writeBackPoints("Insert point")
}

// deletePoint removes the selected point (≥2 must remain; keeps the
// path's closed state).
func (cv *canvas) deletePoint() {
	i := cv.pathEdit.sel
	if i < 0 || i >= len(cv.pathEdit.pts) || len(cv.pathEdit.pts) <= 2 {
		return
	}
	cv.pathEdit.pts = append(cv.pathEdit.pts[:i], cv.pathEdit.pts[i+1:]...)
	cv.pathEdit.sel = -1
	cv.writeBackPoints("Delete point")
}

func (cv *canvas) ptMove(i int, dp P) {
	if i < 0 || i >= len(cv.pathEdit.pts) {
		return
	}
	d := P{dp.X - cv.drag.start.X, dp.Y - cv.drag.start.Y}
	base := cv.dragBase(i)
	cv.pathEdit.pts[i].P = P{base.P.X + d.X, base.P.Y + d.Y}
	if cv.pathEdit.pts[i].C1 != nil && base.C1 != nil {
		c := P{base.C1.X + d.X, base.C1.Y + d.Y}
		cv.pathEdit.pts[i].C1 = &c
	}
	if cv.pathEdit.pts[i].C2 != nil && base.C2 != nil {
		c := P{base.C2.X + d.X, base.C2.Y + d.Y}
		cv.pathEdit.pts[i].C2 = &c
	}
}

func (cv *canvas) dragBase(i int) penPoint {
	if cv.drag.rotPos == nil {
		cv.drag.rotPos = map[string]P{}
	}
	key := fmt.Sprintf("pt%d", i)
	if _, ok := cv.drag.rotPos[key]; !ok {
		pt := cv.pathEdit.pts[i]
		cv.drag.rotPos[key] = pt.P
		if pt.C1 != nil {
			cv.drag.rotPos[key+"c1"] = *pt.C1
		}
		if pt.C2 != nil {
			cv.drag.rotPos[key+"c2"] = *pt.C2
		}
	}
	out := penPoint{P: cv.drag.rotPos[key]}
	if p, ok := cv.drag.rotPos[key+"c1"]; ok {
		c := p
		out.C1 = &c
	}
	if p, ok := cv.drag.rotPos[key+"c2"]; ok {
		c := p
		out.C2 = &c
	}
	return out
}

// hMove drags handle which(1|2) of point i to dp; holding Alt breaks
// the mirror (independent handle).
func (cv *canvas) hMove(i int, which float64, dp P, alt bool) {
	if i < 0 || i >= len(cv.pathEdit.pts) {
		return
	}
	pt := &cv.pathEdit.pts[i]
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
func (cv *canvas) splitAtPoint() {
	i := cv.pathEdit.sel
	if i < 0 || i >= len(cv.pathEdit.pts) {
		return
	}
	if cv.pathEdit.closed {
		// open the loop: order points so i is first and last; the first
		// endpoint loses its incoming handle, the duplicated last keeps it
		rot := append(append([]penPoint{}, cv.pathEdit.pts[i:]...), cv.pathEdit.pts[:i]...)
		c1 := rot[0].C1
		rot[0].C1 = nil
		rot = append(rot, penPoint{P: rot[0].P, C1: c1})
		cv.pathEdit.pts = rot
		cv.pathEdit.closed = false
		cv.pathEdit.sel = 0
		cv.writeBackPoints("Split path")
		return
	}
	if i == 0 || i == len(cv.pathEdit.pts)-1 {
		return // splitting at an endpoint is a no-op
	}
	tail := append([]penPoint{}, cv.pathEdit.pts[i:]...)
	cv.pathEdit.pts = cv.pathEdit.pts[:i+1]
	cv.pathEdit.sel = -1
	e := cv.editNode()
	r2 := penBounds(tail)
	err := cv.WS.Edit("Split path", func(d *ble.Document) error {
		if e != nil {
			n := e.Node
			if tgt := d.Find(n.ID); tgt != nil {
				n = tgt
			}
			o := cv.parentOrigin(e)
			r := penBounds(cv.pathEdit.pts)
			n.Set("x", r.X-o.X)
			n.Set("y", r.Y-o.Y)
			n.Set("width", r.W)
			n.Set("height", r.H)
			n.Set("geometry", penGeometry(cv.pathEdit.pts, false, r.X, r.Y))
			nn := &ble.Node{Type: "path", ID: d.NewID("path"), Props: map[string]any{
				"x": r2.X - o.X, "y": r2.Y - o.Y, "width": r2.W, "height": r2.H,
				"geometry":    penGeometry(tail, false, r2.X, r2.Y),
				"stroke":      n.Str("stroke"),
				"strokeWidth": n.NumOr("strokeWidth", 2),
			}}
			d.AddChild(n.Parent(), nn)
		}
		return nil
	})
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.pathEdit.path = ""
}

func (cv *canvas) startTextEdit(e *ble.Expanded) {
	cv.textEdit.path = e.Path()
	cv.textEdit.buf, _ = cv.Doc.EvalStr(e.Node, "content", cv.Doc.ThemeAt(e))
	cv.Sel = []string{cv.textEdit.path}
}

// liveTextEdit writes the buffer into the node on each keystroke; the
// whole edit coalesces into one undo step.
func (cv *canvas) liveTextEdit() {
	e := cv.FindPath(cv.textEdit.path)
	if e == nil {
		cv.textEdit.path = ""
		return
	}
	cv.WS.Coalesce("text:" + cv.textEdit.path)
	if err := cv.editProps("Edit text", e, func() { cv.setProp(e, "content", cv.textEdit.buf) }); err != nil {
		cv.Status = err.Error()
	}
}

func (cv *canvas) commitTextEdit() {
	cv.textEdit.path = ""
	cv.textEdit.buf = ""
}
