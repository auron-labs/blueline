package editor

import (
	"maquette/internal/mqt"
	"maquette/internal/render"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// sceneKey is everything the painted document depends on besides the document
// itself, whose changes all pass through Session.InvalidateLayout.
type sceneKey struct {
	gen              uint64
	zoom, panX, panY float64
}

// sceneCache keeps a painted document in a bitmap the size of the area showing it.
// Hover, selection and the panels redraw the window constantly; a document of
// thousands of layers is painted again only when it or the viewport changes.
type sceneCache struct {
	canvas  *ui.Canvas
	key     sceneKey
	drawnAt time.Time
}

func (cv *canvas) paintScene(p *ui.Painter, r ui.Rect) {
	cv.scene.paint(p, r, cv.Doc, cv.layout, cv.Images(), cv.LayoutGen(), cv.zoom, cv.panX, cv.panY)
}

// paint shows d in r at zoom, with the document origin at (panX, panY) from
// r's corner. It paints the bitmap again only when the layout generation gen,
// the zoom, the pan or r's size changed; layout is asked for only then.
func (c *sceneCache) paint(p *ui.Painter, r ui.Rect, d *mqt.Document, layout func() *mqt.LaidOut, images *render.ImageCache, gen uint64, zoom, panX, panY float64) {
	scale := p.Scale()
	w, h := int(math.Ceil(float64(r.W*scale))), int(math.Ceil(float64(r.H*scale)))
	key := sceneKey{gen, zoom, panX, panY}
	// A frame whose glyph atlas fills is painted again with its glyphs moved;
	// what this frame already drew must be drawn again too, or text corrupts.
	stale := c.key != key || p.Now().Equal(c.drawnAt)
	if c.canvas == nil {
		c.canvas, stale = ui.NewCanvas(w, h), true
	} else if cw, ch := c.canvas.Size(); cw != w || ch != h {
		c.canvas, stale = ui.NewCanvas(w, h), true
	}
	if stale {
		c.key, c.drawnAt = key, p.Now()
		c.canvas.Draw(p, func(cp *ui.Painter) {
			view := mqt.Rect{X: -panX / zoom, Y: -panY / zoom, W: float64(r.W) / zoom, H: float64(r.H) / zoom}
			laid := layout()
			// Zoom is baked into the geometry: a scaling transform would turn
			// every clip into a mask the GPU rasterises on the CPU.
			// Whole pixels only: the painter has already rounded every edge to
			// the pixel grid, and a fractional shift would smear them across two.
			cp.Transform(ui.Translation(float32(math.Round(float64(float32(panX)*scale))), float32(math.Round(float64(float32(panY)*scale)))), 0, 0, func() {
				render.DrawScaled(d, cp, laid.Boxes, laid.Roots, render.Measurer{Painter: cp}, images, zoom*float64(scale), &view, true)
			})
		})
	}
	p.Image(c.canvas.Bitmap(), ui.Rect{X: r.X, Y: r.Y, W: float32(w) / scale, H: float32(h) / scale}, ui.FillBox)
}
