package render

// shadow.go paints the drop and inner shadows of layers whose shadows follow
// their shape (ble.ShadowFollowsShape): the layer is painted offscreen without
// its effects, its alpha is blurred, and a shader colours the result. It also
// measures what shadows and layer blurs reach.

import (
	"blueline/internal/ble"
	"math"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/shader"
)

// shadowBlurPass is one direction of a Gaussian blur of alpha alone, coloured
// by Color. The CPU interpreter runs shaders a pixel at a time, so it reads
// few pixels: shadows are blurred at a low enough resolution
// (maxShadowSigma), with weights worked out beforehand (blurWeights).
var shadowBlurPass = shader.MustCompile(`package main

var Dir vec2
var Color vec4
var Weights [7]float

func Fragment(dst vec4, pos vec2) vec4 {
	a := image0At(dst.xy).a * Weights[0]
	for i := 1; i <= 6; i++ {
		d := Dir * float(i)
		a += (image0At(dst.xy+d).a + image0At(dst.xy-d).a) * Weights[i]
	}
	return Color * a
}
`)

// maxShadowSigma is the widest shadow blur, in pixels, shadowBlurPass reads.
const maxShadowSigma = 2

// blurWeights are shadowBlurPass's weights for a blur of sigma pixels: that of
// the pixel itself and of the pixels each further step to both sides.
func blurWeights(sigma float64) []float32 {
	weights := make([]float32, 7)
	var total float64
	for i := range weights {
		w := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		weights[i] = float32(w)
		total += w
		if i > 0 {
			total += w
		}
	}
	for i := range weights {
		weights[i] /= float32(total)
	}
	return weights
}

// shadowPass colours a shadow at the resolution it is shown in, from the alpha
// of a shape in image 0: a drop shadow where that alpha is, an inner shadow
// where it is not, inside the shape in image 1. The images cover the drawn
// rectangle's top-left, each at its own density.
var shadowPass = shader.MustCompile(`package main

var Color vec4
var Extent vec2
var Offset vec2
var Density float
var ShapeDensity float
var Inner int

func Fragment(dst vec4, pos vec2) vec4 {
	at := pos / rectSize() * Extent
	a := image0Sample((at - Offset) * Density).a
	if Inner == 1 {
		a = (1.0 - a) * image1Sample(at * ShapeDensity).a
	}
	return Color * a
}
`)

// maxWholeShadowPixels is the largest layer a shadow is painted in whole, so
// that it is reused as the view moves. A larger one covers only what shows.
const maxWholeShadowPixels = 4 << 20

// Stages of a node's shadow layers, below zero: those of its blur, text fills
// and blends are from zero up. Each effect has its own.
const (
	shadowSource = iota + 1
	shadowAcross
	shadowBlurred
	shadowShape
	shadowStages
)

// shapedShadow paints effect number i of e, the shadow sh in colour c, from
// what e paints.
func (st *drawState) shapedShadow(p *ui.Painter, e *ble.Expanded, box ble.Rect, style *nodeStyle, i int, sh Shadow, c s.Color) {
	// Greeked text casts nothing that would show.
	greeked := e.Node.Type == "text" && st.visible != nil && style.fontSize*st.zoom < greekFontPixels
	if c.A == 0 || greeked || sh.Inner && sh.X == 0 && sh.Y == 0 && sh.Blur <= 0 {
		return
	}
	// A shadow reads around its pixels, and bands are painted at once: leave
	// it to the paint of the whole picture.
	if st.banded {
		st.whole = true
		return
	}
	sigma := max(sh.Blur, 0) / 2
	k := st.zoom * float64(p.Scale())
	area := st.inkBounds(e, box, style).Inflate(3*sigma + 1/k)
	if area.W*area.H*k*k > maxWholeShadowPixels {
		area = area.Intersect(st.visibleUnits(p).Inflate(math.Abs(sh.X) + math.Abs(sh.Y) + 3*sigma))
	}
	if area.Empty() {
		return
	}
	// On the pixel grid, the offscreen shape lines up with the one shown.
	x, y := math.Floor(area.X*k)/k, math.Floor(area.Y*k)/k
	area = ble.Rect{X: x, Y: y, W: area.X + area.W - x, H: area.Y + area.H - y}

	// Layer stages count down from -1.
	stage := func(n int) int { return -(i*shadowStages + n) }
	paintShape := func(n int, w, h int, density float64) *ui.Canvas {
		cv := st.layerCanvas(e, stage(n), w, h)
		nested := st.offscreen(e, stage(n), density)
		nested.bare = e
		cv.Draw(p, func(cp *ui.Painter) {
			cp.Transform(ui.Translation(-float32(area.X*density), -float32(area.Y*density)).Around(0, 0), func() {
				nested.body(cp, e, box, style, 1)
			})
		})
		return cv
	}

	blurK := k
	if px := sigma * k; px > maxShadowSigma {
		blurK *= maxShadowSigma / px
	}
	bw, bh, blurK := layerSize(area, blurK)
	alpha := float32(c.A) / 255
	colour := []float32{float32(c.R) / 255 * alpha, float32(c.G) / 255 * alpha, float32(c.B) / 255 * alpha, alpha}
	blurred := paintShape(shadowSource, bw, bh, blurK)
	if sigma > 0 {
		across := st.layerCanvas(e, stage(shadowAcross), bw, bh)
		result := st.layerCanvas(e, stage(shadowBlurred), bw, bh)
		tint := []float32{0, 0, 0, 1}
		if !sh.Inner {
			tint = colour
		}
		full := ui.Rect{W: float32(bw), H: float32(bh)}
		weights := blurWeights(sigma * blurK)
		for _, pass := range []struct {
			from, to    *ui.Canvas
			dir, colour []float32
		}{{blurred, across, []float32{1, 0}, []float32{0, 0, 0, 1}}, {across, result, []float32{0, 1}, tint}} {
			pass.to.Draw(p, func(cp *ui.Painter) {
				shadowBlurPass.Draw(cp, full, shader.Options{
					Images:   [4]*ui.Bitmap{pass.from.Bitmap()},
					Uniforms: map[string]any{"Dir": pass.dir, "Color": pass.colour, "Weights": weights},
				})
			})
		}
		blurred = result
	}

	// A drop shadow is the blurred shape, drawn offset.
	covered := ble.Rect{X: area.X + sh.X, Y: area.Y + sh.Y, W: float64(bw) / blurK, H: float64(bh) / blurK}
	if !sh.Inner && sigma > 0 {
		p.ImageRegion(blurred.Bitmap(), ui.Rect{}, st.paintRect(covered))
		return
	}
	images := [4]*ui.Bitmap{blurred.Bitmap()}
	offset := []float32{0, 0}
	inner, shapeK := 0, blurK
	if sh.Inner {
		// The shape that holds an inner shadow stays sharp however wide the
		// blur is.
		w, h, fullK := layerSize(area, k)
		shape := blurred
		if sigma > 0 || fullK != blurK {
			shape = paintShape(shadowShape, w, h, fullK)
		}
		images[1] = shape.Bitmap()
		covered = ble.Rect{X: area.X, Y: area.Y, W: float64(w) / fullK, H: float64(h) / fullK}
		offset = []float32{float32(sh.X), float32(sh.Y)}
		inner, shapeK = 1, fullK
	}
	shadowPass.Draw(p, st.paintRect(covered), shader.Options{
		Images: images,
		Uniforms: map[string]any{
			"Color": colour, "Extent": []float32{float32(covered.W), float32(covered.H)}, "Offset": offset,
			"Density": float32(blurK), "ShapeDensity": float32(shapeK), "Inner": inner,
		},
	})
}

// paintRect is b, in document units, in the painter's.
func (st *drawState) paintRect(b ble.Rect) ui.Rect {
	return ui.Rect{X: st.px(b.X), Y: st.px(b.Y), W: st.px(b.W), H: st.px(b.H)}
}

// inkBounds is where e and what it holds paint in e's own frame, without e's
// effects. Unlike the bounds culling uses, it follows where text is laid out.
func (st *drawState) inkBounds(e *ble.Expanded, box ble.Rect, style *nodeStyle) ble.Rect {
	n := e.Node
	all := box
	// Joins can reach past the stroke's width.
	var reach float64
	if style.stroked {
		reach = 2*style.strokeWidth + 1
		all = box.Inflate(reach)
	}
	switch n.Type {
	case "path":
		if path := st.shapePath(e, boxRect(box), style.theme); path != nil {
			b := path.Bounds()
			all = all.Union(ble.Rect{X: float64(b.X), Y: float64(b.Y), W: float64(b.W), H: float64(b.H)}.Inflate(reach))
		}
	case "text":
		st.textStyle(e, style)
		pl := st.placeText(n, box, style.theme, style.span)
		// Glyphs can run past their lines, italics the most.
		all = all.Union(ble.Rect{X: pl.x, Y: pl.y, W: pl.w, H: pl.h}.Inflate(style.fontSize * 0.3))
	}
	if style.clip {
		return all
	}
	for _, child := range e.Children {
		childBox, ok := st.boxes.Get(child)
		if !ok {
			continue
		}
		cs := st.style(child)
		if cs.hidden {
			continue
		}
		b := st.inkBounds(child, childBox, cs)
		if cs.effects {
			b = withShadows(b, st.shadows(child.Node, cs.theme)).Inflate(3 * cs.blur)
		}
		xf := ble.Transform{Box: childBox, Rot: cs.rot, FlipX: cs.flipX, FlipY: cs.flipY}
		if !xf.Identity() {
			b = xf.Matrix().MapRect(b)
		}
		all = all.Union(b)
	}
	return all
}

// withShadows is b with what the drop shadows of a layer painting b reach.
func withShadows(b ble.Rect, shadows []Shadow) ble.Rect {
	all := b
	for _, sh := range shadows {
		if !sh.Inner {
			cast := ble.Rect{X: b.X + sh.X, Y: b.Y + sh.Y, W: b.W, H: b.H}
			all = all.Union(cast.Inflate(1.5*max(sh.Blur, 0) + max(sh.Spread, 0)))
		}
	}
	return all
}

// EffectBounds is where e paints with what it holds, its drop shadows and its
// layer blur: local in e's own frame without the blur, and outer in the frame
// of e's parent, after e's rotation and flips.
func EffectBounds(d *ble.Document, boxes ble.Boxes, e *ble.Expanded) (local, outer ble.Rect) {
	st := &drawState{d: d, boxes: boxes, zoom: 1}
	box, ok := boxes.Get(e)
	style := st.style(e)
	if !ok || style.hidden {
		return ble.Rect{}, ble.Rect{}
	}
	local = withShadows(st.inkBounds(e, box, style), st.shadows(e.Node, style.theme))
	outer = local
	if x := d.NodeTransform(e, box, style.theme); !x.Identity() {
		outer = x.Matrix().MapRect(local)
	}
	return local, outer.Inflate(3 * style.blur)
}
