package render

// flatten.go: the outlines of large paths as straight lines. The painter
// flattens the curves of a path it is given every time the path is drawn, two
// lines or more to each; a traced drawing is hundreds of thousands of curves
// a fraction of a pixel long. Flattened here, once for about the size the path
// is drawn at, they are fewer points, which the painter then only copies, and
// which an edit or a zoom lays out again without reading a curve.

import (
	"math"

	"github.com/auron-labs/mygo/ui"
)

// flattenFrom is how many commands make an outline worth flattening here.
// Smaller ones are left to the painter, as before. Tests set it.
var flattenFrom = 256

// flatTolerance is how far a curve's lines may run from the curve, and
// thinTolerance how far a line may then run from the points it takes the place
// of, in pixels. The painter moves every point to a quarter of a pixel, which
// is more than the two together.
const (
	flatTolerance = 0.04
	thinTolerance = 0.05
)

// maxCurveLines is the most lines a curve is flattened to, which is the
// painter's own limit.
const maxCurveLines = 64

// flatOutlines is how many flattened outlines a geometry keeps: the one in
// use and the one a zoom just left. flatReuse is how many times finer than
// asked for a kept outline may be and still be used: a drawing shown at
// several sizes at once, as the previews of an artboard are, is then not
// flattened again for each.
const (
	flatOutlines = 2
	flatReuse    = 4
)

// flatOutline is a geometry as straight lines, in the geometry's own units.
type flatOutline struct {
	// tol is the size of the pixel it is fine enough for.
	tol float64
	pts [][2]float32
	// subpath i is pts[ends[i-1]:ends[i]], closed when closed[i].
	ends   []int32
	closed []bool
	// The subpaths are in parts: part i is subpaths parts[i-1] to parts[i],
	// and boxes[i] holds its points, as the least and greatest of x and y. No
	// subpath reaches into the box of a subpath of another part, so filling
	// the parts one at a time fills the outline. within[i] is the box of
	// subpath i.
	parts  []int32
	boxes  [][4]float32
	within [][4]float32
}

// partSide is about how many pixels across a part of an outline is: a traced
// drawing has paths of thousands of specks spread over all of it, and the
// painter draws a path from a mask the size of its box. maxPartsAcross bounds
// how many parts an outline has across and down, however large it is drawn.
const (
	partSide       = 64
	maxPartsAcross = 64
)

// gather sorts the subpaths into parts, boxes[i] being the box of subpath i:
// the subpaths in one cell of a grid over the outline are a part, with those
// of the cells that a subpath spanning several joins.
func (o *flatOutline) gather(boxes [][4]float32) {
	n := len(o.ends)
	if n == 0 {
		return
	}
	all := boxes[0]
	for _, b := range boxes[1:] {
		all = [4]float32{min(all[0], b[0]), min(all[1], b[1]), max(all[2], b[2]), max(all[3], b[3])}
	}
	w, h := float64(all[2]-all[0]), float64(all[3]-all[1])
	cell := max(partSide*o.tol, max(w, h)/maxPartsAcross)
	if !(cell > 0) {
		cell = 1
	}
	cols, rows := int(w/cell)+1, int(h/cell)+1
	col := func(x float32) int { return min(int(float64(x-all[0])/cell), cols-1) }
	row := func(y float32) int { return min(int(float64(y-all[1])/cell), rows-1) }
	// joined[c] is a cell that c is joined with, itself at the end.
	joined := make([]int32, cols*rows)
	for i := range joined {
		joined[i] = int32(i)
	}
	find := func(c int32) int32 {
		for joined[c] != c {
			joined[c] = joined[joined[c]]
			c = joined[c]
		}
		return c
	}
	cells := make([]int32, n)
	for i, b := range boxes {
		c0, c1, r0, r1 := col(b[0]), col(b[2]), row(b[1]), row(b[3])
		root := find(int32(r0*cols + c0)) //nolint:gosec // G115: maxPartsAcross bounds it
		for r := r0; r <= r1; r++ {
			for c := c0; c <= c1; c++ {
				if other := find(int32(r*cols + c)); other != root { //nolint:gosec // G115: as above
					joined[other] = root
				}
			}
		}
		cells[i] = root
	}
	// The parts in the order of their cells, and how many subpaths each has.
	partOf := make([]int32, cols*rows)
	for i := range partOf {
		partOf[i] = -1
	}
	var counts []int32
	for i := range cells {
		root := find(cells[i])
		if partOf[root] < 0 {
			partOf[root] = int32(len(counts)) //nolint:gosec // G115: as above
			counts = append(counts, 0)
		}
		cells[i] = partOf[root]
		counts[cells[i]]++
	}
	o.parts = make([]int32, len(counts))
	o.boxes = make([][4]float32, len(counts))
	if len(counts) == 1 {
		o.parts[0], o.boxes[0], o.within = int32(n), all, boxes //nolint:gosec // G115: a path of two billion subpaths is not drawn
		return
	}
	// next[p] is where part p's next subpath goes.
	next := make([]int32, len(counts))
	at := int32(0)
	for p, c := range counts {
		next[p] = at
		at += c
		o.parts[p] = at
	}
	order := make([]int32, n)
	seen := make([]bool, len(counts))
	for i, p := range cells {
		order[next[p]] = int32(i)
		next[p]++
		if b := boxes[i]; !seen[p] {
			seen[p], o.boxes[p] = true, b
		} else {
			q := o.boxes[p]
			o.boxes[p] = [4]float32{min(q[0], b[0]), min(q[1], b[1]), max(q[2], b[2]), max(q[3], b[3])}
		}
	}
	pts, ends, closed := make([][2]float32, 0, len(o.pts)), make([]int32, 0, n), make([]bool, 0, n)
	o.within = make([][4]float32, 0, n)
	for _, i := range order {
		from := int32(0)
		if i > 0 {
			from = o.ends[i-1]
		}
		pts = append(pts, o.pts[from:o.ends[i]]...)
		ends = append(ends, int32(len(pts))) //nolint:gosec // G115: as above
		closed = append(closed, o.closed[i])
		o.within = append(o.within, boxes[i])
	}
	o.pts, o.ends, o.closed = pts, ends, closed
}

// cutter cuts the subpaths of an outline to a box, keeping its memory for the
// next.
type cutter struct {
	a, b [][2]float32
}

// addCut adds to path, for filling, what part i of the outline, laid at
// (dx, dy) and scaled by (sx, sy), has inside the box from (x0, y0) to
// (x1, y1): the subpaths inside it whole, and those that cross its edge cut
// to it. A cut subpath runs along the edge where it was outside, which fills
// as the whole one does everywhere inside the box. It returns how many points
// it added.
func (o *flatOutline) addCut(path *ui.Path, c *cutter, i int, dx, dy, sx, sy float64, x0, y0, x1, y1 float32) int {
	first, added := 0, 0
	if i > 0 {
		first = int(o.parts[i-1])
	}
	for j := first; j < int(o.parts[i]); j++ {
		b := o.within[j]
		bx0, bx1 := float32(dx+float64(b[0])*sx), float32(dx+float64(b[2])*sx)
		by0, by1 := float32(dy+float64(b[1])*sy), float32(dy+float64(b[3])*sy)
		if bx0 > bx1 {
			bx0, bx1 = bx1, bx0
		}
		if by0 > by1 {
			by0, by1 = by1, by0
		}
		if bx0 > x1 || by0 > y1 || bx1 < x0 || by1 < y0 {
			continue
		}
		if bx0 >= x0 && by0 >= y0 && bx1 <= x1 && by1 <= y1 {
			added += o.addSubpaths(path, j, j+1, dx, dy, sx, sy)
			continue
		}
		from := int32(0)
		if j > 0 {
			from = o.ends[j-1]
		}
		// A run of points all outside one edge of the box is its first point
		// and its last: what lies between them is as far from the box as
		// the line between them is. beyond is the edges every point of the
		// run being read is outside of, and run how many points it has.
		pts := c.a[:0]
		beyond, run := 0, 0
		for _, pt := range o.pts[from:o.ends[j]] {
			x, y := float32(dx+float64(pt[0])*sx), float32(dy+float64(pt[1])*sy)
			side := 0
			if x < x0 {
				side |= 1
			} else if x > x1 {
				side |= 2
			}
			if y < y0 {
				side |= 4
			} else if y > y1 {
				side |= 8
			}
			if beyond&side == 0 {
				pts = append(pts, [2]float32{x, y})
				beyond, run = side, 1
				continue
			}
			beyond &= side
			if run++; run > 2 {
				pts[len(pts)-1] = [2]float32{x, y}
			} else {
				pts = append(pts, [2]float32{x, y})
			}
		}
		c.a = pts
		// Against each edge in turn, from one list of points into the other.
		pts, c.b = cutEdge(c.b[:0], pts, 0, x0, true), pts
		pts, c.b = cutEdge(c.b[:0], pts, 0, x1, false), pts
		pts, c.b = cutEdge(c.b[:0], pts, 1, y0, true), pts
		pts, c.b = cutEdge(c.b[:0], pts, 1, y1, false), pts
		c.a = pts
		if len(pts) < 3 {
			continue
		}
		path.MoveTo(pts[0][0], pts[0][1])
		for _, pt := range pts[1:] {
			path.LineTo(pt[0], pt[1])
		}
		path.Close()
		added += len(pts)
	}
	return added
}

// cutEdge adds to dst the polygon src cut to one side of a line along an
// axis: the points whose coordinate on axis is at least at, or at most at
// when above is false, and the points where its edges cross the line.
func cutEdge(dst, src [][2]float32, axis int, at float32, above bool) [][2]float32 {
	if len(src) == 0 {
		return dst
	}
	inside := func(p [2]float32) bool { return (p[axis] >= at) == above || p[axis] == at }
	prev := src[len(src)-1]
	prevIn := inside(prev)
	for _, cur := range src {
		curIn := inside(cur)
		if curIn != prevIn {
			t := (at - prev[axis]) / (cur[axis] - prev[axis])
			cross := [2]float32{prev[0] + (cur[0]-prev[0])*t, prev[1] + (cur[1]-prev[1])*t}
			cross[axis] = at
			dst = append(dst, cross)
		}
		if curIn {
			dst = append(dst, cur)
		}
		prev, prevIn = cur, curIn
	}
	return dst
}

// flattened is the geometry as straight lines fine enough for pixels of tol
// of its units. Outlines are made for pixel sizes in steps of two, and one
// kept is used while it is fine enough (flatReuse): a zoom in flattens the
// geometry again once in a doubling, and a zoom out less often. It is shared
// and must not be modified.
func (g *Geometry) flattened(tol float64) *flatOutline {
	tol = math.Exp2(math.Floor(math.Log2(tol)))
	g.flatMu.Lock()
	defer g.flatMu.Unlock()
	// The coarsest kept that is fine enough, unless it is finer than flatReuse
	// times what is asked for.
	at := -1
	for i, o := range g.flat {
		if o != nil && o.tol <= tol && o.tol*flatReuse >= tol && (at < 0 || o.tol > g.flat[at].tol) {
			at = i
		}
	}
	if at >= 0 {
		// The latest first.
		o := g.flat[at]
		copy(g.flat[1:at+1], g.flat[:at])
		g.flat[0] = o
		return o
	}
	o := g.flatten(tol)
	copy(g.flat[1:], g.flat[:])
	g.flat[0] = o
	return o
}

// addTo adds the outline to path, which is empty, laid at (dx, dy) and scaled
// by (sx, sy).
func (o *flatOutline) addTo(path *ui.Path, dx, dy, sx, sy float64) {
	o.addSubpaths(path, 0, len(o.ends), dx, dy, sx, sy)
}

// addPart is addTo for part i alone, and returns how many points it has.
func (o *flatOutline) addPart(path *ui.Path, i int, dx, dy, sx, sy float64) int {
	first := 0
	if i > 0 {
		first = int(o.parts[i-1])
	}
	return o.addSubpaths(path, first, int(o.parts[i]), dx, dy, sx, sy)
}

// addSubpaths adds the subpaths from first up to last to path, and returns
// how many points they have.
func (o *flatOutline) addSubpaths(path *ui.Path, first, last int, dx, dy, sx, sy float64) int {
	from := int32(0)
	if first > 0 {
		from = o.ends[first-1]
	}
	start := from
	for i := first; i < last; i++ {
		end := o.ends[i]
		pts := o.pts[from:end]
		from = end
		path.MoveTo(float32(dx+float64(pts[0][0])*sx), float32(dy+float64(pts[0][1])*sy))
		for _, pt := range pts[1:] {
			path.LineTo(float32(dx+float64(pt[0])*sx), float32(dy+float64(pt[1])*sy))
		}
		if o.closed[i] {
			path.Close()
		}
	}
	return int(from - start)
}

// flattener builds a flatOutline a subpath at a time, from the points of its
// lines as they come. It keeps the points where the outline turns: a run of
// points that one straight line passes within thin of is that line.
type flattener struct {
	out *flatOutline
	// thin is how far a line may run from the points it replaces.
	thin float64
	// from is where the subpath being read starts in out.pts, and open says
	// there is one.
	from int
	open bool
	// anchor is the point kept last. run says points have come since, last
	// being the latest: the end of the line from anchor that stands for them.
	// Such a line goes out between lo and hi, the directions that pass within
	// thin of each of them, unless none is farther than thin from anchor
	// (near), and reach is how far the farthest is.
	anchor, last [2]float64
	run, near    bool
	lo, hi       [2]float64
	reach        float64
	// start is the subpath's first point, area twice the signed area of its
	// lines and curves as they are, before flattening, and the rest its
	// bounds.
	start                  [2]float64
	area                   float64
	minX, minY, maxX, maxY float64
	// boxes are the boxes of the subpaths finished, by the points kept.
	boxes [][4]float32
}

func (f *flattener) keep(x, y float64) {
	f.anchor, f.run = [2]float64{x, y}, false
	f.out.pts = append(f.out.pts, [2]float32{float32(x), float32(y)})
}

func (f *flattener) begin(x, y float64) {
	f.from, f.open = len(f.out.pts), true
	f.last, f.start = [2]float64{x, y}, [2]float64{x, y}
	f.area = 0
	f.minX, f.minY, f.maxX, f.maxY = x, y, x, y
	f.keep(x, y)
}

// add takes the next point of the subpath.
func (f *flattener) add(x, y float64) {
	f.minX, f.maxX = min(f.minX, x), max(f.maxX, x)
	f.minY, f.maxY = min(f.minY, y), max(f.maxY, y)
	vx, vy := x-f.anchor[0], y-f.anchor[1]
	d2 := vx*vx + vy*vy
	if f.run {
		// The line to this point must pass the points of the run as near, and
		// not turn back: a spike is not on the way to where it returns.
		fits := f.near || (f.lo[0]*vy-f.lo[1]*vx >= 0 && vx*f.hi[1]-vy*f.hi[0] >= 0)
		if back := f.reach - f.thin; fits && (back <= 0 || d2 >= back*back) {
			f.narrow(vx, vy, d2)
			f.last = [2]float64{x, y}
			return
		}
		f.keep(f.last[0], f.last[1])
		vx, vy = x-f.anchor[0], y-f.anchor[1]
		d2 = vx*vx + vy*vy
	}
	f.run, f.near, f.reach = true, true, 0
	f.narrow(vx, vy, d2)
	f.last = [2]float64{x, y}
}

// narrow holds the lines from anchor to those that pass within thin of the
// point (vx, vy) from it, d2 being that distance squared.
func (f *flattener) narrow(vx, vy, d2 float64) {
	e := f.thin
	if d2 <= e*e {
		return
	}
	f.reach = max(f.reach, math.Sqrt(d2))
	// The directions touching the circle of radius thin about the point, a
	// turn either way from the one to it.
	k := math.Sqrt(d2 - e*e)
	lo, hi := [2]float64{vx*k + vy*e, vy*k - vx*e}, [2]float64{vx*k - vy*e, vy*k + vx*e}
	if f.near {
		f.near, f.lo, f.hi = false, lo, hi
		return
	}
	if f.lo[0]*lo[1]-f.lo[1]*lo[0] > 0 {
		f.lo = lo
	}
	if hi[0]*f.hi[1]-hi[1]*f.hi[0] > 0 {
		f.hi = hi
	}
}

// end finishes the subpath, closed or left open.
func (f *flattener) end(closed bool) {
	if !f.open {
		return
	}
	f.open = false
	o := f.out
	// The end of a subpath is a point of it: where an open one's cap goes.
	if f.run && f.last != f.anchor {
		f.keep(f.last[0], f.last[1])
	}
	if len(o.pts)-f.from < 3 {
		o.pts = o.pts[:f.from]
		// Too small to keep its shape. What it covers still counts, as thousands
		// of specks shade a drawing seen small: a square of its area, wound
		// the way it was.
		area := f.area + f.last[0]*f.start[1] - f.start[0]*f.last[1]
		if side := math.Sqrt(math.Abs(area) / 2); side > 0 {
			cx, cy, h := (f.minX+f.maxX)/2, (f.minY+f.maxY)/2, side/2
			w := h
			if area < 0 {
				w = -w
			}
			f.keep(cx-w, cy-h)
			f.keep(cx+w, cy-h)
			f.keep(cx+w, cy+h)
			f.keep(cx-w, cy+h)
			closed = true
		} else {
			// No area: a line or a dot, which a stroke still draws, from its
			// first point to its last.
			f.keep(f.start[0], f.start[1])
			f.keep(f.last[0], f.last[1])
		}
	}
	box := [4]float32{o.pts[f.from][0], o.pts[f.from][1], o.pts[f.from][0], o.pts[f.from][1]}
	for _, pt := range o.pts[f.from+1:] {
		box = [4]float32{min(box[0], pt[0]), min(box[1], pt[1]), max(box[2], pt[0]), max(box[3], pt[1])}
	}
	f.boxes = append(f.boxes, box)
	o.ends = append(o.ends, int32(len(o.pts))) //nolint:gosec // G115: a path of two billion points is not drawn
	o.closed = append(o.closed, closed)
}

// curveLines is how many lines flatten a curve that one line leaves by the
// square root of err2 times the tolerance.
func curveLines(err2 float64) int {
	const most = maxCurveLines * maxCurveLines * maxCurveLines * maxCurveLines
	switch {
	case !(err2 > 1):
		return 1
	case err2 >= most:
		return maxCurveLines
	}
	return int(math.Ceil(math.Sqrt(math.Sqrt(err2))))
}

// flatten is the geometry as straight lines for a pixel of 1/tol of its
// units: no farther than flatTolerance of those from its curves, and the
// lines that thinTolerance lets stand for several.
func (g *Geometry) flatten(tol float64) *flatOutline {
	f := flattener{out: &flatOutline{tol: tol, pts: make([][2]float32, 0, len(g.Cmds)/2)}, thin: tol * thinTolerance}
	tol *= flatTolerance
	var x, y float64 // the pen
	// A command after a close goes on from where the closed subpath began.
	resume := func() {
		if !f.open {
			f.begin(x, y)
		}
	}
	// A quadratic curve leaves its chord by a quarter of its second difference
	// at most, a cubic by three quarters of the larger of its two, and n lines
	// cut that by n squared.
	quad, cube := 1/(16*tol*tol), 9/(16*tol*tol)
	for i := range g.Cmds {
		c := &g.Cmds[i]
		switch c.Op {
		case 'M':
			f.end(false)
			x, y = float64(c.Pts[0]), float64(c.Pts[1])
			f.begin(x, y)
		case 'L':
			resume()
			ex, ey := float64(c.Pts[0]), float64(c.Pts[1])
			f.area += x*ey - ex*y
			x, y = ex, ey
			f.add(x, y)
		case 'Q':
			resume()
			cx, cy := float64(c.Pts[0]), float64(c.Pts[1])
			ex, ey := float64(c.Pts[2]), float64(c.Pts[3])
			// The curve holds two thirds of the triangle of its points more
			// than its chord does.
			f.area += x*ey - ex*y + 2*((cx-x)*(ey-y)-(cy-y)*(ex-x))/3
			ddx, ddy := x-2*cx+ex, y-2*cy+ey
			n := curveLines((ddx*ddx + ddy*ddy) * quad)
			for k := 1; k < n; k++ {
				t := float64(k) / float64(n)
				u := 1 - t
				f.add(u*u*x+2*u*t*cx+t*t*ex, u*u*y+2*u*t*cy+t*t*ey)
			}
			f.add(ex, ey)
			x, y = ex, ey
		case 'C':
			resume()
			c1x, c1y := float64(c.Pts[0]), float64(c.Pts[1])
			c2x, c2y := float64(c.Pts[2]), float64(c.Pts[3])
			ex, ey := float64(c.Pts[4]), float64(c.Pts[5])
			f.area += (6*(x*c1y-c1x*y) + 3*(x*c2y-c2x*y) + (x*ey - ex*y) + 3*(c1x*c2y-c2x*c1y) + 3*(c1x*ey-ex*c1y) + 6*(c2x*ey-ex*c2y)) / 10
			ax, ay := x-2*c1x+c2x, y-2*c1y+c2y
			bx, by := c1x-2*c2x+ex, c1y-2*c2y+ey
			n := curveLines(max(ax*ax+ay*ay, bx*bx+by*by) * cube)
			for k := 1; k < n; k++ {
				t := float64(k) / float64(n)
				u := 1 - t
				a, b, cc, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
				f.add(a*x+b*c1x+cc*c2x+d*ex, a*y+b*c1y+cc*c2y+d*ey)
			}
			f.add(ex, ey)
			x, y = ex, ey
		case 'Z':
			if f.open {
				x, y = f.start[0], f.start[1]
			}
			f.end(true)
		}
	}
	f.end(false)
	f.out.gather(f.boxes)
	return f.out
}
