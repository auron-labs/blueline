package ble

// rows.go: a screen shown at all its sizes. Its desktop design stays where the
// screen sits, and a copy at each breakpoint is laid out beside it in free
// space. Every copy is the same layers, so a layer's path names it in all of
// them; the copy at the size being edited stands for the screen in
// LaidOut.Roots, and a node of any copy says which it is in.

import (
	"math"
	"slices"
	"strings"
)

// rowGap is the space between the copies of a screen, and around them.
const rowGap = 80

// row is the laid-out copies of a screen shown at all its sizes.
type row struct {
	// copies are the desktop one, then the breakpoints' widest first.
	copies []*Expanded
	edited *Expanded
}

// ShowsAllSizes reports whether the screen is shown at all its sizes side by
// side.
func (d *Document) ShowsAllSizes(screenID string) bool {
	if !d.FrameViewports[screenID].All {
		return false
	}
	screen := d.responsive()[screenID]
	return screen != nil && len(screen.Breakpoints) > 0
}

// ShowsOneSizeEach reports whether no screen is shown at all its sizes.
func (d *Document) ShowsOneSizeEach() bool {
	for id := range d.FrameViewports {
		if d.ShowsAllSizes(id) {
			return false
		}
	}
	return true
}

// ShowOneSizeEach shows every screen shown at all its sizes at the one being
// edited, where the screen sits. Like SetView, it changes only how the document
// is laid out.
func (d *Document) ShowOneSizeEach() {
	for id, view := range d.FrameViewports {
		view.All = false
		d.SetView(id, view)
	}
}

// HoldRows keeps the copies l has where they are relative to their screens
// until ReleaseRows: what is being dragged must not move them about.
func (d *Document) HoldRows(l *LaidOut) {
	d.heldRows = nil
	for id, r := range l.rows {
		if d.heldRows == nil {
			d.heldRows = map[string][]Point{}
		}
		shifts := make([]Point, len(r.copies))
		for i, e := range r.copies {
			shifts[i] = e.shift
		}
		d.heldRows[id] = shifts
	}
}

// ReleaseRows lets the copies be placed afresh, and reports whether they were
// held.
func (d *Document) ReleaseRows() bool {
	held := d.heldRows != nil
	d.heldRows = nil
	return held
}

// Shift is how far e is laid out from where the document places it: the copies
// of a screen shown at all its sizes stand beside it.
func (e *Expanded) Shift() Point { return e.root.shift }

// CopyBreakpoint is the breakpoint of the copy e is in, of a screen shown at
// all its sizes: "" for the desktop one, and for a screen not shown so.
func (e *Expanded) CopyBreakpoint() string { return e.root.copyOf }

// Shown is every tree the layout draws: Roots, with all the copies of a screen
// shown at all its sizes in the place of its root.
func (l *LaidOut) Shown() []*Expanded {
	if l.shown == nil {
		return l.Roots
	}
	return l.shown
}

// Copies are the copies of a screen shown at all its sizes, the desktop one
// first and then widest first, and nil for any other layer.
func (l *LaidOut) Copies(screenID string) []*Expanded {
	if r := l.rows[screenID]; r != nil {
		return r.copies
	}
	return nil
}

// Beside reports whether e is in a copy other than the one of the size being
// edited, which Roots holds.
func (l *LaidOut) Beside(e *Expanded) bool {
	if len(l.rows) == 0 {
		return false
	}
	r := l.rows[e.root.Node.ID]
	return r != nil && r.edited != e.root
}

// ByPathAt is ByPath in the copy of the layer's screen at breakpoint.
func (l *LaidOut) ByPathAt(path, breakpoint string) *Expanded {
	screenID, _, _ := strings.Cut(path, "/")
	for _, root := range l.Copies(screenID) {
		if root.copyOf == breakpoint {
			return root.byPath(path)
		}
	}
	return l.ByPath(path)
}

// Placed is Roots with each screen shown at all its sizes as its desktop copy,
// which is where the document has it.
func (l *LaidOut) Placed() []*Expanded {
	if len(l.rows) == 0 {
		return l.Roots
	}
	out := slices.Clone(l.Roots)
	for i, e := range out {
		if r := l.rows[e.Node.ID]; r != nil {
			out[i] = r.copies[0]
		}
	}
	return out
}

// layoutRows lays out the screens shown at all their sizes, whose places in
// l.Roots are at and still empty. A copy that prev has is kept while its screen
// is not edited and it stays where it was.
func (ctx *layoutCtx) layoutRows(l, prev *LaidOut, edited map[*Node]bool, at []int) {
	d := ctx.d
	var occupied []Rect
	for _, e := range l.Roots {
		if e == nil {
			continue
		}
		if on, ok := d.EvalBool(e.Node, "enabled", d.ThemeAt(e)); !ok || on {
			occupied = append(occupied, e.box)
		}
	}
	// Every screen's own place is taken before any copies are placed.
	rows := make([]*row, len(at))
	lay := make([]func(i int) *Expanded, len(at))
	for n, i := range at {
		node := l.layers[i]
		list := d.Breakpoints(node.ID)
		lay[n] = func(j int) *Expanded {
			c := *ctx
			c.states = nil
			c.origins = origins{responsive: responsiveLayout{hideable: ctx.origins.responsive.hideable}}
			id := ""
			if j > 0 {
				id = list[j-1].ID
				c.origins.responsive.apply(node.ID, Viewport{Width: list[j-1].PreviewWidth, Height: list[j-1].PreviewHeight}, list)
			}
			e := c.expand(node)
			c.layoutTop(e)
			e.settle()
			e.copyOf = id
			return e
		}
		r := &row{copies: make([]*Expanded, len(list)+1)}
		var was *row
		if prev != nil && !edited[node] {
			was = prev.rows[node.ID]
		}
		for j := range r.copies {
			if was != nil && len(was.copies) == len(r.copies) {
				r.copies[j] = was.copies[j]
			} else {
				r.copies[j] = lay[n](j)
			}
		}
		rows[n] = r
		occupied = append(occupied, r.copies[0].box)
	}

	l.rows = make(map[string]*row, len(at))
	for n, i := range at {
		node, r := l.layers[i], rows[n]
		screen := r.copies[0].box
		shifts := d.heldRows[node.ID]
		if len(shifts) != len(r.copies) {
			var w, h float64
			for _, e := range r.copies[1:] {
				w, h = w+e.box.W+rowGap, max(h, e.box.H)
			}
			w -= rowGap
			to := placeBeside(screen, w, h, occupied)
			occupied = append(occupied, Rect{X: to.X, Y: to.Y, W: w, H: h})
			shifts = make([]Point, len(r.copies))
			x := to.X
			for j, e := range r.copies[1:] {
				shifts[j+1] = Point{X: x - screen.X, Y: to.Y - screen.Y}
				x += e.box.W + rowGap
			}
		}
		for j, e := range r.copies {
			if e.shift != shifts[j] {
				// A tree prev holds stays as it was drawn.
				if prev != nil && prev.held[e] {
					e = lay[n](j)
					r.copies[j] = e
				}
				e.move(shifts[j].Sub(e.shift))
				e.shift = shifts[j]
			}
		}

		editing := ""
		if bp, ok := d.ActiveBreakpoint(node.ID); ok {
			editing = bp.ID
		}
		r.edited = r.copies[max(0, slices.IndexFunc(r.copies, func(e *Expanded) bool { return e.copyOf == editing }))]
		l.Roots[i], l.rows[node.ID] = r.edited, r
	}

	for i, e := range l.Roots {
		copies := []*Expanded{e}
		if r := l.rows[l.layers[i].ID]; r != nil {
			copies = r.copies
		}
		for _, c := range copies {
			l.shown = append(l.shown, c)
			l.held[c] = true
		}
	}
}

// move moves the boxes of e and what it holds.
func (e *Expanded) move(by Point) {
	e.box.X, e.box.Y = e.box.X+by.X, e.box.Y+by.Y
	for _, k := range e.Children {
		k.move(by)
	}
}

// placeBeside is where a w by h block goes by screen, clear of occupied: to its
// right, else in the free space nearest to it that is not left of or above it.
func placeBeside(screen Rect, w, h float64, occupied []Rect) Point {
	right := Point{X: screen.X + screen.W + rowGap, Y: screen.Y}
	candidates := make([]Point, 0, 2+4*len(occupied))
	candidates = append(candidates, right, Point{X: screen.X, Y: screen.Y + screen.H + rowGap})
	for _, o := range occupied {
		x, y := o.X+o.W+rowGap, o.Y+o.H+rowGap
		candidates = append(candidates, Point{X: x, Y: screen.Y}, Point{X: x, Y: o.Y}, Point{X: screen.X, Y: y}, Point{X: o.X, Y: y})
	}
	// Past the rightmost layer is always free.
	best, apart, off := right, math.Inf(1), math.Inf(1)
	for _, p := range candidates {
		if p.X < screen.X || p.Y < screen.Y {
			continue
		}
		dx := max(0, p.X-(screen.X+screen.W), screen.X-(p.X+w))
		dy := max(0, p.Y-(screen.Y+screen.H), screen.Y-(p.Y+h))
		a, o := math.Hypot(dx, dy), p.Dist(right)
		if a > apart || a == apart && o >= off {
			continue
		}
		block := Rect{X: p.X, Y: p.Y, W: w, H: h}
		if slices.ContainsFunc(occupied, func(r Rect) bool { return block.Intersects(r.Inflate(rowGap / 2)) }) {
			continue
		}
		best, apart, off = p, a, o
	}
	return best
}
