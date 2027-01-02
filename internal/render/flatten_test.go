package render

import (
	"blueline/internal/ble"
	"fmt"
	"image"
	"math"
	"strings"
	"testing"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// specks is the path data of n closed blobs of quadratic curves, each about
// size across, on a grid cell units apart: what a tracer makes of a texture.
func specks(n int, size, cell float64) string {
	var b strings.Builder
	side := int(math.Ceil(math.Sqrt(float64(n))))
	for i := range n {
		cx, cy := float64(i%side)*cell+cell/2, float64(i/side)*cell+cell/2
		// A wobbling circle of twelve curves.
		const curves = 12
		at := func(k int, out float64) (float64, float64) {
			a := 2 * math.Pi * float64(k) / (2 * curves)
			r := size / 2 * out * (1 + 0.15*math.Sin(float64(3*k+i)))
			return cx + r*math.Cos(a), cy + r*math.Sin(a)
		}
		x, y := at(0, 1)
		fmt.Fprintf(&b, "M%.3f %.3f", x, y)
		for k := 1; k <= curves; k++ {
			qx, qy := at(2*k-1, 1.08)
			x, y = at(2*k, 1)
			fmt.Fprintf(&b, "Q%.3f %.3f %.3f %.3f", qx, qy, x, y)
		}
		b.WriteByte('Z')
	}
	return b.String()
}

func mustGeometry(t *testing.T, data string) *Geometry {
	t.Helper()
	g, err := ParseSVGPath(data)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// fromLines is how far p is from the nearest line of the closed polyline pts.
func fromLines(p [2]float64, pts [][2]float32) float64 {
	best := math.Inf(1)
	for i := range pts {
		a, b := pts[i], pts[(i+1)%len(pts)]
		ax, ay, bx, by := float64(a[0]), float64(a[1]), float64(b[0]), float64(b[1])
		dx, dy := bx-ax, by-ay
		k := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			k = min(max(((p[0]-ax)*dx+(p[1]-ay)*dy)/l, 0), 1)
		}
		best = min(best, math.Hypot(p[0]-ax-k*dx, p[1]-ay-k*dy))
	}
	return best
}

// A flattened outline runs no farther from its curves than its tolerances
// allow, at any pixel size, with far fewer points than the painter makes of
// the curves: two to each at the least.
func TestFlattenedOutlineFollowsItsCurves(t *testing.T) {
	// A ring of large curves, and a ring of small ones.
	const data = "M100 0C155 0 200 45 200 100C200 155 155 200 100 200C45 200 0 155 0 100C0 45 45 0 100 0Z" +
		"M100 90Q110 90 110 100Q110 110 100 110Q90 110 90 100Q90 90 100 90Z"
	g := mustGeometry(t, data)
	for _, pixel := range []float64{8, 1, 0.125} {
		o := g.flatten(pixel)
		if len(o.ends) != 2 {
			t.Fatalf("pixel %v: %d subpaths, want 2", pixel, len(o.ends))
		}
		limit := pixel*(flatTolerance+1.5*thinTolerance) + 1e-3
		from := int32(0)
		for i, end := range o.ends {
			pts := o.pts[from:end]
			from = end
			// The curves of the subpath, sampled finely.
			var x, y float64
			worst := 0.0
			for _, c := range g.Cmds {
				switch c.Op {
				case 'M':
					x, y = float64(c.Pts[0]), float64(c.Pts[1])
				case 'C', 'Q':
					p := [4][2]float64{{x, y}, {float64(c.Pts[0]), float64(c.Pts[1])}, {float64(c.Pts[2]), float64(c.Pts[3])}, {float64(c.Pts[4]), float64(c.Pts[5])}}
					if c.Op == 'Q' {
						// The same curve as a cubic.
						q, e := p[1], p[2]
						p = [4][2]float64{p[0], {x + 2*(q[0]-x)/3, y + 2*(q[1]-y)/3}, {e[0] + 2*(q[0]-e[0])/3, e[1] + 2*(q[1]-e[1])/3}, e}
					}
					for k := range 51 {
						u := float64(k) / 50
						v := 1 - u
						at := [2]float64{}
						for axis := range 2 {
							at[axis] = v*v*v*p[0][axis] + 3*v*v*u*p[1][axis] + 3*v*u*u*p[2][axis] + u*u*u*p[3][axis]
						}
						// Only the curves of this subpath are near it.
						if d := fromLines(at, pts); d < 20 {
							worst = max(worst, d)
						}
					}
					x, y = p[3][0], p[3][1]
				}
			}
			if worst > limit {
				t.Errorf("pixel %v: subpath %d runs %.4f from its curves, over %.4f", pixel, i, worst, limit)
			}
		}
	}
	coarse, fine := g.flatten(8), g.flatten(0.125)
	if 3*len(coarse.pts) > len(fine.pts) {
		t.Errorf("%d points for large pixels and %d for small ones: large pixels need few", len(coarse.pts), len(fine.pts))
	}
}

// A line that goes out and comes back the same way is a spike, not a point on
// the way past it.
func TestFlattenedOutlineKeepsASpike(t *testing.T) {
	g := mustGeometry(t, "M0 0L100 0L100.001 60L100.002 0L200 0L200 -20L0 -20Z")
	o := g.flatten(1)
	tip := false
	for _, pt := range o.pts {
		tip = tip || (math.Abs(float64(pt[0])-100) < 0.1 && math.Abs(float64(pt[1])-60) < 0.1)
	}
	if !tip {
		t.Errorf("the spike's tip is gone: %v", o.pts)
	}
}

// A dot and a line have no area, but a stroke draws them: they keep their
// ends.
func TestFlattenedOutlineKeepsDotsAndLines(t *testing.T) {
	g := mustGeometry(t, "M10 10L10 10M20 20L20.01 20M0 0L50 0")
	o := g.flatten(1)
	if len(o.ends) != 3 {
		t.Fatalf("%d subpaths, want 3: %v", len(o.ends), o.pts)
	}
	for i, end := range o.ends {
		from := int32(0)
		if i > 0 {
			from = o.ends[i-1]
		}
		if end-from != 2 {
			t.Errorf("subpath %d has %d points, want its two ends", i, end-from)
		}
	}
}

// Specks far smaller than a pixel still shade what they lie on: each is
// kept as a square of its area, wound the way it was.
func TestSpecksSmallerThanAPixelKeepTheirArea(t *testing.T) {
	g := mustGeometry(t, specks(400, 0.2, 1))
	area := func(o *flatOutline) (sum float64) {
		from := int32(0)
		for _, end := range o.ends {
			pts := o.pts[from:end]
			from = end
			for i := range pts {
				a, b := pts[i], pts[(i+1)%len(pts)]
				sum += float64(a[0])*float64(b[1]) - float64(b[0])*float64(a[1])
			}
		}
		return sum / 2
	}
	fine, coarse := g.flatten(0.001), g.flatten(16)
	if len(coarse.ends) != 400 || len(coarse.pts) != 4*400 {
		t.Fatalf("%d subpaths of %d points, want 400 squares", len(coarse.ends), len(coarse.pts))
	}
	// A speck of cubic curves and a line, wound the other way.
	drop := mustGeometry(t, "M0 0C0 -0.2 0.3 -0.2 0.3 0C0.3 0.1 0.2 0.25 0.15 0.3L0 0Z")
	if want, got := area(drop.flatten(0.001)), area(drop.flatten(16)); math.Abs(got-want) > 0.005*math.Abs(want) || want >= 0 == (got < 0) {
		t.Errorf("a speck of cubic curves has area %.5f as a square, %.5f drawn finely", got, want)
	}
	if want, got := area(fine), area(coarse); math.Abs(got-want) > 0.005*math.Abs(want) || want == 0 {
		t.Errorf("area %.4f as squares, %.4f drawn finely", got, want)
	}
}

// The parts of an outline fill as the outline does: every subpath is in one
// part, and no two subpaths of different parts reach each other.
func TestOutlinePartsKeepSubpathsThatReachEachOtherTogether(t *testing.T) {
	// Specks spread over a thousand units, and a ring around some of them,
	// which joins all it reaches.
	data := specks(900, 6, 32) + "M200 200L420 200L420 420L200 420ZM210 210L210 410L410 410L410 210Z"
	g := mustGeometry(t, data)
	o := g.flatten(1)
	if len(o.parts) < 20 {
		t.Fatalf("%d parts: specks apart from each other are not in parts of their own", len(o.parts))
	}
	if int(o.parts[len(o.parts)-1]) != len(o.ends) || len(o.within) != len(o.ends) {
		t.Fatalf("the parts hold %d of %d subpaths", o.parts[len(o.parts)-1], len(o.ends))
	}
	partOf := make([]int, len(o.ends))
	first := 0
	for p, end := range o.parts {
		for i := first; i < int(end); i++ {
			partOf[i] = p
			b, all := o.within[i], o.boxes[p]
			if b[0] < all[0] || b[1] < all[1] || b[2] > all[2] || b[3] > all[3] {
				t.Fatalf("part %d's box %v does not hold its subpath's %v", p, all, b)
			}
		}
		first = int(end)
	}
	ring := -1
	for i, a := range o.within {
		for j, b := range o.within[:i] {
			if a[0] <= b[2] && b[0] <= a[2] && a[1] <= b[3] && b[1] <= a[3] && partOf[i] != partOf[j] {
				t.Fatalf("subpaths %d and %d reach each other from parts %d and %d", i, j, partOf[i], partOf[j])
			}
		}
		if a[2]-a[0] > 200 {
			ring = partOf[i]
		}
	}
	if ring < 0 {
		t.Fatal("the ring is gone")
	}
	held := 0
	for _, p := range partOf {
		if p == ring {
			held++
		}
	}
	if held < 30 {
		t.Errorf("the ring's part holds %d subpaths: it should hold the specks inside the ring", held)
	}
	// The points are all still there.
	if fresh := g.flatten(1); len(fresh.pts) != len(o.pts) {
		t.Errorf("%d points in parts, %d flattened", len(o.pts), len(fresh.pts))
	}
}

// What is cut to a box fills, inside the box, as the whole outline does,
// by either rule.
func TestOutlineCutToABoxFillsAsTheWholeInside(t *testing.T) {
	// A star that crosses itself, a ring with a hole, and specks.
	data := "M50 0L80 100L0 35L100 35L20 100Z" + "M120 10L220 10L220 110L120 110ZM150 40L150 80L190 80L190 40Z" + specks(60, 5, 14)
	g := mustGeometry(t, data)
	o := g.flatten(0.25)
	for _, rule := range []ui.FillRule{ui.NonZero, ui.EvenOdd} {
		whole := (&ui.Path{}).FillRule(rule)
		o.addTo(whole, 0, 0, 1, 1)
		for _, box := range [][4]float32{{30, 20, 170, 70}, {-10, -10, 60, 50}, {60, 30, 64, 34}, {130, 0, 400, 400}} {
			cut := (&ui.Path{}).FillRule(rule)
			var c cutter
			for i := range o.parts {
				o.addCut(cut, &c, i, 0, 0, 1, 1, box[0], box[1], box[2], box[3])
			}
			for y := box[1] + 0.37; y < box[3]; y += 1.3 {
				for x := box[0] + 0.41; x < box[2]; x += 1.3 {
					if whole.Contains(x, y) != cut.Contains(x, y) {
						t.Fatalf("rule %v, box %v: (%v, %v) is inside the whole outline: %v, inside the cut one: %v", rule, box, x, y, whole.Contains(x, y), cut.Contains(x, y))
					}
				}
			}
		}
	}
}

// paintArt paints a design of one large path into a picture: the document
// region at zoom, with a painter that shows only part of it when part is set.
func paintArt(t *testing.T, doc *ble.Document, region ble.Rect, zoom float64, part *ble.Rect) *image.RGBA {
	t.Helper()
	w, h := int(region.W*zoom), int(region.H*zoom)
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(float32(w)), s.Height(float32(h)), s.Background(s.RGB(255, 255, 255))).Draw(func(p *ui.Painter, _ ui.Rect) {
			laid := doc.Layout(ble.EstimateMeasurer{})
			boxes := laid.Boxes.Shifted(-region.X, -region.Y)
			visible := ble.Rect{W: region.W, H: region.H}
			clip := ui.Rect{W: float32(w), H: float32(h)}
			if part != nil {
				visible = *part
				clip = ui.Rect{X: float32(part.X * zoom), Y: float32(part.Y * zoom), W: float32(part.W * zoom), H: float32(part.H * zoom)}
			}
			p.Clip(clip, 0, func() {
				DrawCached(doc, p, boxes, laid.Roots, ble.EstimateMeasurer{}, NewImageCache(), zoom, &visible, true, nil)
			})
		})
	}, float32(w), float32(h))
	tt.Frame()
	return tt.Image()
}

// largeArt is an art file of one artboard with paths large enough to be
// flattened here: a filled shape with holes, and specks over it at half
// opacity.
func largeArt(t *testing.T) *ble.Document {
	t.Helper()
	ground := "M20 20L380 20L380 280L20 280Z" + specks(120, 14, 30)
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","blueline":{"schemaVersion":1,"art":{}},"children":[
	 {"id":"board","type":"frame","layout":"none","clip":true,"x":0,"y":0,"width":400,"height":300,"children":[
	  {"id":"ground","type":"path","x":0,"y":0,"width":400,"height":300,"viewBox":[0,0,400,300],"fillRule":"evenodd","fill":"#2B2320","geometry":"`+ground+`"},
	  {"id":"fur","type":"path","x":0,"y":0,"width":400,"height":300,"viewBox":[0,0,400,300],"fill":"#E88A7D","opacity":0.5,"geometry":"`+specks(500, 7, 12)+`"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// difference is the mean and the greatest difference between two pictures'
// channels, in the part of them box holds.
func difference(a, b *image.RGBA, box image.Rectangle) (mean float64, worst int) {
	sum, n := 0, 0
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			at := a.PixOffset(x, y)
			for k := range 4 {
				d := int(a.Pix[at+k]) - int(b.Pix[at+k])
				if d < 0 {
					d = -d
				}
				sum += d
				worst = max(worst, d)
				n++
			}
		}
	}
	return float64(sum) / float64(max(n, 1)), worst
}

// A large path flattened here paints as the painter paints its curves: the
// same picture but for a shade at some edges.
func TestLargePathPaintsAsItsCurvesDo(t *testing.T) {
	doc := largeArt(t)
	region := ble.Rect{W: 400, H: 300}
	for _, zoom := range []float64{0.25, 1, 2.5} {
		was := flattenFrom
		flattenFrom = math.MaxInt
		geometries.DeleteAll()
		curves := paintArt(t, doc, region, zoom, nil)
		flattenFrom = was
		geometries.DeleteAll()
		lines := paintArt(t, doc, region, zoom, nil)
		mean, worst := difference(curves, lines, curves.Bounds())
		if mean > 1 || worst > 48 {
			t.Errorf("zoom %v: flattened, the drawing differs by %.3f a channel, %d at most", zoom, mean, worst)
		}
		// It is not an empty picture that matches.
		if blank, _ := difference(curves, image.NewRGBA(curves.Bounds()), curves.Bounds()); blank < 20 {
			t.Fatalf("zoom %v: nothing was painted", zoom)
		}
	}
}

// A paint of part of a view cuts large outlines to that part. Where it
// paints, it paints what a paint of the whole view does.
func TestPartOfALargePathPaintsAsTheWholeDoes(t *testing.T) {
	doc := largeArt(t)
	region := ble.Rect{W: 400, H: 300}
	const zoom = 2
	whole := paintArt(t, doc, region, zoom, nil)
	for _, part := range []ble.Rect{{X: 100, Y: 0, W: 12, H: 300}, {X: 37.5, Y: 41.25, W: 150, H: 90}, {X: 0, Y: 250, W: 400, H: 50}} {
		cut := paintArt(t, doc, region, zoom, &part)
		box := image.Rect(int(math.Ceil(part.X*zoom)), int(math.Ceil(part.Y*zoom)), int((part.X+part.W)*zoom), int((part.Y+part.H)*zoom))
		if mean, worst := difference(whole, cut, box); mean > 0.05 || worst > 4 {
			t.Errorf("part %v differs from the whole by %.4f a channel, %d at most", part, mean, worst)
		}
	}
}

// Outlines are flattened again when they are drawn much larger, and one
// fine enough is used for the sizes near it.
func TestFlattenedOutlinesAreKeptBySize(t *testing.T) {
	g := mustGeometry(t, specks(40, 20, 30))
	at := g.flattened(1)
	if g.flattened(1.9) != at || g.flattened(3.5) != at {
		t.Error("a drawing shown up to four times smaller was flattened again")
	}
	if g.flattened(0.4) == at {
		t.Error("a drawing shown larger was not flattened more finely")
	}
	if g.flattened(1) != at {
		t.Error("the outline of the size before was not kept")
	}
}

// A drawing laid out at a size of nothing, or without end, is still an
// outline: however odd the pixel size, flattening neither fails nor makes
// parts without number.
func TestFlatteningSurvivesAnyPixelSize(t *testing.T) {
	g := mustGeometry(t, "M0 0L1000000 0L1000000 1Z"+specks(50, 8, 20)+"M5 5C5 2000 900000 -2000 900000 5Z")
	for _, pixel := range []float64{0, 1e-30, 1e-6, 1, 1e6, 1e30, math.Inf(1)} {
		o := g.flattened(pixel)
		if len(o.ends) != 52 || len(o.parts) == 0 || len(o.parts) > (maxPartsAcross+1)*(maxPartsAcross+1) {
			t.Errorf("pixel %v: %d subpaths in %d parts", pixel, len(o.ends), len(o.parts))
		}
		if int(o.parts[len(o.parts)-1]) != len(o.ends) || len(o.pts) < 2*len(o.ends) || len(o.pts) > 64*len(g.Cmds) {
			t.Errorf("pixel %v: %d points in %d subpaths", pixel, len(o.pts), len(o.ends))
		}
		path := &ui.Path{}
		o.addTo(path, 0, 0, 1, 1)
		// Under a pixel across, a subpath is a square of its area where it was.
		if b := path.Bounds(); b.W > 1000001 || pixel <= 1 && b.W < 999999 || pixel > 1 && b.W < 400000 {
			t.Errorf("pixel %v: the outline is %v wide", pixel, b.W)
		}
	}
}
