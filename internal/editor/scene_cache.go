package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"math"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// sceneCache keeps a painted document in a bitmap the size of the area showing it.
// Hover, selection and the panels redraw the window constantly; a document of
// thousands of layers is painted again only when it or the viewport changes,
// and then only where it changed: a pan shifts the last bitmap and paints the
// strip it uncovers, and an edit paints where the layers it changed were and
// are now.
type sceneCache struct {
	// canvas shows the scene; spare is the bitmap the next partial paint
	// draws into, from canvas.
	canvas, spare *ui.Canvas
	valid         bool
	gen           uint64  // the layout generation drawn
	zoom          float64 // the zoom drawn
	ox, oy        int     // where the document origin was drawn, in pixels
	drawnAt       time.Time
	extents       *render.Extents
	// roots are the top-level layers drawn, and bounds where they paint, in
	// document space.
	roots  []*ble.Expanded
	bounds map[*ble.Expanded]ble.Rect
}

func (cv *canvas) paintScene(p *ui.Painter, r ui.Rect) {
	cv.scene.paint(p, r, cv.Doc, cv.layout, cv.Images(), cv.LayoutGen(), cv.zoom, cv.panX, cv.panY)
}

// pixRect is a rectangle of the scene bitmap's pixels.
type pixRect struct{ x0, y0, x1, y1 int }

func (r pixRect) empty() bool { return r.x0 >= r.x1 || r.y0 >= r.y1 }

func (r pixRect) area() int {
	if r.empty() {
		return 0
	}
	return (r.x1 - r.x0) * (r.y1 - r.y0)
}

func (r pixRect) intersect(o pixRect) pixRect {
	return pixRect{max(r.x0, o.x0), max(r.y0, o.y0), min(r.x1, o.x1), min(r.y1, o.y1)}
}

func (r pixRect) ui() ui.Rect {
	return ui.Rect{X: float32(r.x0), Y: float32(r.y0), W: float32(r.x1 - r.x0), H: float32(r.y1 - r.y0)}
}

// around is r without hole, as up to four rectangles that do not overlap.
func (r pixRect) around(hole pixRect) []pixRect {
	hole = r.intersect(hole)
	if hole.empty() {
		return []pixRect{r}
	}
	var out []pixRect
	for _, part := range []pixRect{
		{r.x0, r.y0, r.x1, hole.y0},
		{r.x0, hole.y1, r.x1, r.y1},
		{r.x0, hole.y0, hole.x0, hole.y1},
		{hole.x1, hole.y0, r.x1, hole.y1},
	} {
		if !part.empty() {
			out = append(out, part)
		}
	}
	return out
}

// paint shows d in r at zoom, with the document origin at (panX, panY) from
// r's corner. It paints the bitmap again only when the layout generation gen,
// the zoom, the pan or r's size changed; layout is asked for only then.
func (c *sceneCache) paint(p *ui.Painter, r ui.Rect, d *ble.Document, layout func() *ble.LaidOut, images *render.ImageCache, gen uint64, zoom, panX, panY float64) {
	scale := p.Scale()
	w, h := int(math.Ceil(float64(r.W*scale))), int(math.Ceil(float64(r.H*scale)))
	// Whole pixels only: the painter has already rounded every edge to the
	// pixel grid, and a fractional shift would smear them across two.
	ox, oy := int(math.Round(float64(float32(panX)*scale))), int(math.Round(float64(float32(panY)*scale)))
	if c.canvas == nil {
		c.canvas = ui.NewCanvas(w, h)
		c.valid = false
	} else if cw, ch := c.canvas.Size(); cw != w || ch != h {
		c.canvas, c.spare, c.valid = ui.NewCanvas(w, h), nil, false
	}
	// A frame whose glyph atlas fills is painted again with its glyphs moved;
	// what this frame already drew must be drawn again too, or text corrupts.
	full := !c.valid || c.zoom != zoom || p.Now().Equal(c.drawnAt)
	if full || c.gen != gen || c.ox != ox || c.oy != oy {
		if c.extents == nil {
			c.extents = render.NewExtents()
		}
		laid := layout()
		scene := pixRect{0, 0, w, h}
		var copied, redraw []pixRect
		if !full {
			// Where the last bitmap's content lands in this one.
			kept := scene.intersect(pixRect{ox - c.ox, oy - c.oy, ox - c.ox + w, oy - c.oy + h})
			changed, ok := c.changed(d, laid)
			full = !ok || kept.empty()
			if !full {
				redraw = scene.around(kept)
				if changed != (ble.Rect{}) {
					px := zoom * float64(scale)
					// Two pixels of margin take in anti-aliased edges.
					dirty := kept.intersect(pixRect{
						int(math.Floor(changed.X*px)) + ox - 2, int(math.Floor(changed.Y*px)) + oy - 2,
						int(math.Ceil((changed.X+changed.W)*px)) + ox + 2, int(math.Ceil((changed.Y+changed.H)*px)) + oy + 2,
					})
					copied = kept.around(dirty)
					if !dirty.empty() {
						redraw = append(redraw, dirty)
					}
				} else {
					copied = []pixRect{kept}
				}
				area := 0
				for _, rr := range redraw {
					area += rr.area()
				}
				// Past most of the scene, a partial paint saves nothing.
				full = area*10 > scene.area()*7
			}
		}
		target := c.canvas
		if !full {
			if c.spare == nil {
				c.spare = ui.NewCanvas(w, h)
			}
			target = c.spare
		}
		last := c.canvas.Bitmap()
		dx, dy := float32(ox-c.ox), float32(oy-c.oy)
		target.Draw(p, func(cp *ui.Painter) {
			draw := func(region *pixRect) {
				// Zoom is baked into the geometry: a scaling transform would turn
				// every clip into a mask the GPU rasterises on the CPU.
				cp.Transform(ui.Translation(float32(ox), float32(oy)).Around(0, 0), func() {
					px := zoom * float64(scale)
					view := ble.Rect{X: float64(-ox) / px, Y: float64(-oy) / px, W: float64(w) / px, H: float64(h) / px}
					if region != nil {
						view = ble.Rect{X: float64(region.x0-ox) / px, Y: float64(region.y0-oy) / px, W: float64(region.x1-region.x0) / px, H: float64(region.y1-region.y0) / px}
					}
					render.DrawCached(d, cp, laid.Boxes, laid.Roots, render.Measurer{Painter: cp}, images, px, &view, true, c.extents)
				})
			}
			if full {
				draw(nil)
				return
			}
			for _, rr := range copied {
				cp.Clip(rr.ui(), 0, func() { cp.Image(last, ui.Rect{X: dx, Y: dy, W: float32(w), H: float32(h)}, ui.FillBox) })
			}
			for _, rr := range redraw {
				cp.Clip(rr.ui(), 0, func() { draw(&rr) })
			}
		})
		if !full {
			c.canvas, c.spare = c.spare, c.canvas
		}
		c.valid, c.gen, c.zoom, c.ox, c.oy, c.drawnAt = true, gen, zoom, ox, oy, p.Now()
		c.remember(d, laid)
	}
	p.Image(c.canvas.Bitmap(), ui.Rect{X: r.X, Y: r.Y, W: float32(w) / scale, H: float32(h) / scale}, ui.FillBox)
}

// changed is where, in document space, laid paints differently from the
// layout last drawn: where the layers it laid out anew paint now and the ones
// it replaced painted. ok is false when the layers changed order, which a
// partial paint cannot follow.
func (c *sceneCache) changed(d *ble.Document, laid *ble.LaidOut) (r ble.Rect, ok bool) {
	was := make(map[*ble.Expanded]int, len(c.roots))
	for i, e := range c.roots {
		was[e] = i
	}
	add := func(b ble.Rect) {
		if r == (ble.Rect{}) {
			r = b
		} else {
			r = r.Union(b)
		}
	}
	last := -1
	for _, e := range laid.Roots {
		i, kept := was[e]
		if !kept {
			if b, ok := c.extents.Bounds(d, laid.Boxes, e); ok {
				add(b)
			}
			continue
		}
		if i < last {
			return ble.Rect{}, false
		}
		last = i
		delete(was, e)
	}
	for e := range was {
		if b, ok := c.bounds[e]; ok {
			add(b)
		}
	}
	return r, true
}

// remember notes the layers just drawn and where they paint, which the next
// paint compares its layout with.
func (c *sceneCache) remember(d *ble.Document, laid *ble.LaidOut) {
	c.roots = laid.Roots
	c.bounds = make(map[*ble.Expanded]ble.Rect, len(laid.Roots))
	for _, e := range laid.Roots {
		if b, ok := c.extents.Bounds(d, laid.Boxes, e); ok {
			c.bounds[e] = b
		}
	}
}
