package editor

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// paintAtZoom paints the fixture at zoom either under a scaling transform or
// with the zoom baked into the geometry, panned by (-20, -10).
func paintAtZoom(t *testing.T, doc *pen.Document, zoom float64, baked bool) *image.RGBA {
	t.Helper()
	boxes, roots := doc.Layout(pen.TextMeasure)
	view := pen.Rect{X: 20 / zoom, Y: 10 / zoom, W: 600 / zoom, H: 500 / zoom}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Width(600).Height(500).Draw(func(p *ui.Painter, _ ui.Rect) {
			if baked {
				p.Transform(ui.Translation(-20, -10), 0, 0, func() {
					renderScaled(doc, p, boxes, roots, canvasMeasurer{p}, NewImageCache(), zoom, &view, true)
				})
				return
			}
			p.Transform(ui.Scaling(float32(zoom), float32(zoom)).Then(ui.Translation(-20, -10)), 0, 0, func() {
				renderVisible(doc, p, boxes, roots, canvasMeasurer{p}, NewImageCache(), zoom, &view)
			})
		})
	}, 600, 500)
	tt.Frame()
	return tt.Image()
}

// bakedZoomDoc has clipped rounded frames, strokes of each alignment, shadows,
// gradients, mesh gradients, shapes, a rotated child and a blurred layer: everything but text,
// whose glyph advances differ at each size.
const bakedZoomDoc = `{"version":"2.22","children":[
 {"id":"a","type":"frame","x":10,"y":10,"width":120,"height":90,"clip":true,"cornerRadius":16,"fill":"#E8EEF8",
  "stroke":"#336699","strokeWidth":3,"strokeAlignment":"inner",
  "effect":[{"type":"shadow","shadowType":"outer","offset":{"x":4,"y":6},"blur":10,"color":"#00000066"},{"type":"shadow","shadowType":"inner","offset":{"x":2,"y":3},"blur":6,"color":"#00000066"}],
  "children":[
   {"id":"b","type":"rectangle","x":-10,"y":30,"width":80,"height":40,"cornerRadius":[4,12,4,12],"rotation":20,"fill":{"type":"gradient","gradientType":"linear","rotation":45,"colors":[{"color":"#FF0000","position":0},{"color":"#0000FF","position":1}]}},
   {"id":"c","type":"ellipse","x":60,"y":10,"width":70,"height":50,"fill":{"type":"gradient","gradientType":"radial","colors":[{"color":"#FFFFFF","position":0},{"color":"#228822","position":1}]},"stroke":"#000000","strokeWidth":2}]},
 {"id":"d","type":"rectangle","x":150,"y":20,"width":90,"height":60,"cornerRadius":10,"fill":"#FFCC00","stroke":"#AA0000","strokeWidth":4,"strokeAlignment":"outer"},
 {"id":"e","type":"polygon","x":20,"y":130,"width":80,"height":80,"polygonCount":6,"fill":"#8844CC","stroke":"#000000","strokeWidth":2},
 {"id":"f","type":"frame","x":130,"y":120,"width":100,"height":80,"cornerRadius":8,"fill":"#CCEEDD","effect":[{"type":"blur","blurType":"layer","radius":6}],
  "children":[{"id":"g","type":"rectangle","x":10,"y":10,"width":50,"height":30,"fill":"#CC2244"}]},
 {"id":"h","type":"rectangle","x":250,"y":20,"width":90,"height":70,"cornerRadius":14,"fill":{"type":"mesh_gradient","columns":2,"rows":2,"colors":["#FF0000","#00FF00","#0000FF","#FFFF00"]}},
 {"id":"i","type":"polygon","x":250,"y":120,"width":80,"height":80,"polygonCount":5,"fill":{"type":"mesh_gradient","columns":2,"rows":2,"colors":["#FF0000","#00FF00","#0000FF","#FFFF00"]}}
]}`

// TestBakedZoomMatchesScaledPainter checks that putting the zoom in the
// geometry draws what a scaling painter transform does.
func TestBakedZoomMatchesScaledPainter(t *testing.T) {
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prev })
	doc, err := pen.Parse(strings.NewReader(bakedZoomDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, zoom := range []float64{0.5, 1, 2, 3.7} {
		a, b := paintAtZoom(t, doc, zoom, false), paintAtZoom(t, doc, zoom, true)
		var sum float64
		maxd := 0
		for i := range a.Pix {
			d := int(a.Pix[i]) - int(b.Pix[i])
			d = max(d, -d)
			maxd = max(maxd, d)
			sum += float64(d)
		}
		mean := sum / float64(len(a.Pix))
		t.Logf("zoom %v: max channel diff %d, mean %.4f", zoom, maxd, mean)
		// The scaled painter softens curved and diagonal edges above zoom 1,
		// which accounts for a mean of up to about 0.75.
		if mean > 1 {
			t.Errorf("zoom %v: baked paint differs from scaled paint, mean channel diff %.3f", zoom, mean)
		}
	}
}

// TestZoomedOutTextStaysInItsBox paints text at a size below the theme's font,
// where the painter's own line height would push it out of its box.
func TestZoomedOutTextStaysInItsBox(t *testing.T) {
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prev })
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[
	 {"id":"f","type":"frame","x":0,"y":0,"width":800,"height":400,"layout":"none","fill":"#FFFFFF","children":[
	  {"id":"t","type":"text","x":20,"y":100,"width":300,"height":20,"content":"Search","fontSize":14,"lineHeight":1.4,"textGrowth":"fixed-width-height","fill":"#000000"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const zoom = 0.4
	boxes, roots := doc.Layout(pen.TextMeasure)
	view := pen.Rect{W: 600 / zoom, H: 500 / zoom}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Width(600).Height(500).Draw(func(p *ui.Painter, _ ui.Rect) {
			renderScaled(doc, p, boxes, roots, canvasMeasurer{p}, NewImageCache(), zoom, &view, true)
		})
	}, 600, 500)
	tt.Frame()
	img := tt.Image()
	top, bottom := -1, -1
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
				if top < 0 {
					top = y
				}
				bottom = y
				break
			}
		}
	}
	if top < 0 {
		t.Fatal("no text painted")
	}
	// The box runs from 40 to 48 on screen.
	if top < 38 || bottom > 50 {
		t.Errorf("text ink spans y %d to %d, outside its box at 40 to 48", top, bottom)
	}
}
