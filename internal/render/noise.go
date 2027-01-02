package render

// noise.go paints noise effects, the grain of film, felt or paper, and with the
// fibers pattern the short curled fibres of felt or fur (fibers.go). Grains are
// cells of the effect's size laid out from the layer's box origin in its own
// coordinates, each painted or not by a value of a fixed tile of random bytes:
// a shader fetches it, so that the GPU and the CPU interpreter, which round
// float arithmetic differently, agree on the pattern. Box layers and single
// filled outlines clip the shader; other shaped layers mask it with the alpha
// of what they paint offscreen. The rectangle the shader fills follows from
// the layer alone, never from what shows: its positions, and so the cell each
// pixel falls in, round the same in every repaint. That holds for upright
// layers; under a turn, pixels on a cell's edge can differ between repaints.

import (
	"blueline/internal/ble"
	"image"
	"math"
	"math/rand/v2"
	"sync"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/shader"
)

// noiseTileSide is the side of the tile of random bytes, in cells, after which
// the grain repeats.
const noiseTileSide = 256

// noiseTile holds a random byte a cell in its alpha.
var noiseTile = sync.OnceValue(func() *ui.Bitmap {
	var levels [noiseTileSide * noiseTileSide]byte
	_, _ = rand.NewChaCha8([32]byte{}).Read(levels[:]) // never fails
	img := image.NewRGBA(image.Rect(0, 0, noiseTileSide, noiseTileSide))
	for i, v := range levels {
		img.Pix[4*i+3] = v
	}
	return ui.NewBitmap(img)
})

// noisePass colours the cells of image 0, of noiseTileSide a side, whose byte
// is under Threshold. Sharp fades from that grain to its average, Average.
// With Masked 1 the alpha of image 1 multiplies it, taking the pixel at the
// position, and with Masked 2 blending those around it, for a mask that does
// not lie on the target's pixels. Nothing shows outside image 1. With Fibers 1,
// image 0 holds how much fibre covers each cell, Tile cells a side inside a border
// of one that repeats the far side, and is read between its cells.
var noisePass = shader.MustCompile(`package main

var Color vec4
var Start vec2
var Cell float
var Shift vec2
var Threshold float
var Sharp float
var Average float
var Masked int
var MaskStart vec2
var MaskDensity float
var Fibers int
var Tile float

func Fragment(dst vec4, pos vec2) vec4 {
	a := Average
	if Sharp > 0.0 && Fibers == 1 {
		q := mod((pos+Start)/Cell+Shift, vec2(Tile))
		a = mix(Average, image0Sample(q+vec2(1)).a, Sharp)
	}
	if Sharp > 0.0 && Fibers == 0 {
		cell := floor((pos+Start)/Cell) + Shift
		level := floor(image0At(mod(cell, vec2(256))+vec2(0.5)).a*255.0 + 0.5)
		on := 0.0
		if level < Threshold {
			on = 1.0
		}
		a = mix(Average, on, Sharp)
	}
	if Masked == 1 {
		a *= image1At((pos + MaskStart) * MaskDensity).a
	}
	if Masked == 2 {
		q := (pos + MaskStart) * MaskDensity
		in := step(vec2(0), q) - step(image1Size(), q)
		a *= image1Sample(q).a * in.x * in.y
	}
	return Color * a
}
`)

// maskEffect stands for the effect number of the source that masks a layer's
// grain, which all its noise effects share. maskStage is that source's stage,
// below every shadow's.
const (
	maskEffect = -1
	maskStage  = math.MinInt32
)

// grain is a noise effect as it is painted: size in document units, density
// the share of cells painted.
type grain struct {
	size, density float64
	colour        s.Color
	// fibers paints fibres size thick rather than square grains.
	fibers bool
	// index is the effect's number among the layer's, which offsets its
	// pattern from the others'.
	index int
}

func (st *drawState) grain(m map[string]any, t ble.Theme, index int) grain {
	g := grain{size: 1, density: 0.5, colour: st.effectColor(m, t), index: index}
	if v, ok := m["size"]; ok {
		if size := st.effectNum(v, t); size > 0 {
			g.size = size
		}
	}
	if v, ok := m["density"]; ok {
		if density, ok := st.effectNumber(v, t); ok {
			g.density = min(max(density, 0), 1)
		}
	}
	pattern, _ := st.d.Eval(m["pattern"], t)
	g.fibers = pattern == ble.NoiseFibers
	return g
}

// noise paints the grain g over the layer e: over its box r, rounded as its
// fill is, radius being its corner radius, for a box layer, and held to what it
// paints for a shaped one.
func (st *drawState) noise(p *ui.Painter, e *ble.Expanded, box ble.Rect, style *nodeStyle, g grain, r ui.Rect, radius float32) {
	// Greeked text has no grain that would show.
	if st.greeked(e, style) {
		return
	}
	if !style.shaped {
		switch e.Node.Type {
		case "note":
			radius = st.px(NoteRadius)
		case "browser":
			radius = st.px(BrowserRadius)
		}
		p.Clip(r, radius, func() { st.drawGrain(p, box, g, st.scaleBox(box), nil) })
		return
	}

	if alpha, ok := outlineAlpha(e.Node, style); ok {
		if outline := st.shapePath(p, e, boxRect(st.scaleBox(box)), style); outline != nil {
			g.colour = WithAlpha(g.colour, alpha)
			b := outline.Bounds()
			area := ble.Rect{X: float64(b.X), Y: float64(b.Y), W: float64(b.W), H: float64(b.H)}
			p.ClipPath(outline, func() { st.drawGrain(p, box, g, area, nil) })
			return
		}
	}

	// Bands are painted at once and share no canvases: leave a mask to the
	// paint of the whole picture.
	if st.banded {
		st.whole = true
		return
	}
	grid, ok := st.shadowGrid(p, e, box, style, Shadow{})
	if !ok {
		return
	}
	mask, at := st.noiseMask(p, e, box, style, grid)
	st.drawGrain(p, box, g, st.scaleBox(grid.all), &grainMask{image: mask, at: st.scaleBox(at), width: grid.w})
}

// noiseMask is the picture of what e paints on the pixels of g, and where it
// goes.
func (st *drawState) noiseMask(p *ui.Painter, e *ble.Expanded, box ble.Rect, style *nodeStyle, g shadowGrid) (*ui.Bitmap, ble.Rect) {
	left, top := int(math.Round((g.area.X-box.X)*g.density)), int(math.Round((g.area.Y-box.Y)*g.density))
	key := castKey{e, maskEffect, g.density, g.shrink, image.Rect(left, top, left+g.w, top+g.h), s.Color{}}
	if done, ok := st.cast[key]; ok {
		return done.image, ble.Rect{X: box.X + done.at.X, Y: box.Y + done.at.Y, W: done.at.W, H: done.at.H}
	}
	source := st.gridCanvas(e, maskStage, g.whole, g.w, g.h)
	st.paintSource(p, source, e, box, style, maskStage, g)
	st.cast[key] = castShadow{image: source.Bitmap(), at: ble.Rect{X: g.area.X - box.X, Y: g.area.Y - box.Y, W: g.area.W, H: g.area.H}}
	return source.Bitmap(), g.area
}

// grainMask holds grain to the alpha of image, width pixels wide, which lies
// at at in the painter's units.
type grainMask struct {
	image *ui.Bitmap
	at    ble.Rect
	width int
}

// drawGrain runs the grain g of the layer with box over area, in the painter's
// units, held to mask unless it is nil.
func (st *drawState) drawGrain(p *ui.Painter, box ble.Rect, g grain, area ble.Rect, mask *grainMask) {
	scale := float64(p.Scale())
	// Edges on whole pixels, which the painter keeps: the shader's positions
	// then start exactly where Start and MaskStart are measured from. An edge
	// a rounding error off a pixel counts as on it.
	x0, y0 := math.Floor(area.X*scale+1e-6)/scale, math.Floor(area.Y*scale+1e-6)/scale
	x1, y1 := math.Ceil((area.X+area.W)*scale-1e-6)/scale, math.Ceil((area.Y+area.H)*scale-1e-6)/scale
	origin := st.scaleBox(box)
	alpha := float32(g.colour.A) / 255
	// A thousandth of a pixel keeps a pixel's centre on a cell's edge from
	// falling either way with the rounding of where the layer is.
	nudge := 1e-3 / scale
	// Cells under a pixel fade to their average, which they reach at half.
	sharp := min(max(2*g.size*st.zoom*scale-1, 0), 1)

	o := shader.Options{Images: [4]*ui.Bitmap{noiseTile()}, Uniforms: map[string]any{}}
	if mask != nil {
		o.Images[1] = mask.image
		o.Uniforms["Masked"] = 1
		if st.turned {
			o.Uniforms["Masked"] = 2
		}
		o.Uniforms["MaskStart"] = []float32{float32(x0 - mask.at.X), float32(y0 - mask.at.Y)}
		o.Uniforms["MaskDensity"] = float32(float64(mask.width) / mask.at.W)
	}
	o.Uniforms["Color"] = []float32{float32(g.colour.R) / 255 * alpha, float32(g.colour.G) / 255 * alpha, float32(g.colour.B) / 255 * alpha, alpha}
	o.Uniforms["Start"] = []float32{float32(x0 - origin.X + nudge), float32(y0 - origin.Y + nudge)}
	o.Uniforms["Cell"] = st.px(g.size)
	o.Uniforms["Shift"] = []float32{float32(g.index * 101 % noiseTileSide), float32(g.index * 57 % noiseTileSide)}
	o.Uniforms["Threshold"] = float32(g.density * 256)
	o.Uniforms["Sharp"] = float32(sharp)
	o.Uniforms["Average"] = float32(g.density)
	if g.fibers {
		tile := fiberTile(g.density)
		o.Images[0] = tile.image
		o.Uniforms["Fibers"], o.Uniforms["Tile"] = 1, float32(fiberTileSide)
		o.Uniforms["Cell"] = st.px(g.size / fiberCells)
		o.Uniforms["Average"] = float32(tile.average)
	}
	noisePass.Draw(p, ui.Rect{X: float32(x0), Y: float32(y0), W: float32(x1 - x0), H: float32(y1 - y0)}, o)
}
