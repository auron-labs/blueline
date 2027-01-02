package render

// shadow.go paints the drop and inner shadows of layers whose shadows follow
// their shape (ble.ShadowFollowsShape): the layer is painted offscreen without
// its effects, its alpha is blurred, and a shader colours the result. A layer
// that is one filled outline needs less: its crisp shadows are paths, and its
// outline clips its blurred inner ones. It also measures what shadows and layer blurs
// reach.

import (
	"blueline/internal/ble"
	"image"
	"math"
	"slices"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/shader"
)

// shadowBlurPass is one direction of a Gaussian blur of alpha alone, coloured
// by Color; with Invert 1 it colours what the blur leaves clear instead. The
// CPU interpreter runs shaders a pixel at a time, so it runs on a picture
// halved until the blur is narrow (maxShadowSigma), with weights worked out
// beforehand (blurWeights).
var shadowBlurPass = shader.MustCompile(`package main

var Dir vec2
var Color vec4
var Invert float
var Weights [7]float

func Fragment(dst vec4, pos vec2) vec4 {
	a := image0At(dst.xy).a * Weights[0]
	for i := 1; i <= 6; i++ {
		d := Dir * float(i)
		a += (image0At(dst.xy+d).a + image0At(dst.xy-d).a) * Weights[i]
	}
	return Color * mix(a, 1.0-a, Invert)
}
`)

// maxShadowSigma is the widest shadow blur, in pixels, shadowBlurPass reads.
const maxShadowSigma = 2

// maxShadowBlurPixels is the most pixels a blur pass runs over. Layers that
// would need more for their blur are blurred smaller, and so a little softer.
const maxShadowBlurPixels = 4 << 20

// shadowReach is how many pixels to each side shadowBlurPass reads.
const shadowReach = 6

// blurWeights are the weights of a pass that blurs by sigma pixels and reads
// reach pixels to each side: that of the pixel itself and of the pixels each
// further step to both sides.
func blurWeights(sigma float64, reach int) []float32 {
	weights := make([]float32, reach+1)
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

// shadowPass colours a shadow from the alpha of a shape in image 0: a drop
// shadow where that alpha is, an inner shadow where it is not, inside the shape
// in image 1. The images cover the drawn rectangle's top-left, each at its own
// density.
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

// maxWholeShadowPixels is the largest layer, in pixels, a shadow covers whole,
// so that its canvases keep their size as the view moves. A larger one, or one
// with a side past maxLayerSide, covers only what shows.
const maxWholeShadowPixels = 4 << 20

// maxShadowReach is how many source pixels beyond what shows a shadow of a
// larger layer may read; one that reaches further is painted smaller.
const maxShadowReach = 1024

// Stages of a node's shadow layers, below zero: those of its blur, text fills
// and blends are from zero up. Each effect has its own.
const (
	shadowSource = iota + 1
	shadowAcross
	shadowBlurred
	shadowColoured
	shadowHalved // and one more for each further halving
	shadowStages = shadowHalved + 32
)

// shadowGrid is the pixels a shadow is worked out on.
type shadowGrid struct {
	// area is what the source picture covers, in document units, density
	// its pixels a unit, and w and h its size in pixels.
	area    ble.Rect
	density float64
	w, h    int
	// shrink is how many source pixels a pixel of the blurred picture spans
	// each way, a power of two, and sigma the blur in those pixels.
	shrink int
	sigma  float64
	// whole says the area holds all of the layer's shadow, not only what
	// shows.
	whole bool
	// all is what the area would hold if it did, which follows from the
	// layer alone.
	all ble.Rect
}

// shadowGrid lays out the pixels of shadow sh of e, false when none of it
// shows. The source has the pixels e is painted with, and everything but the
// area's extent follows from the whole layer, so that a repaint of one part
// matches the parts painted before.
func (st *drawState) shadowGrid(p *ui.Painter, e *ble.Expanded, box ble.Rect, style *nodeStyle, sh Shadow) (shadowGrid, bool) {
	sigma := max(sh.Blur, 0) / 2
	k := st.zoom * float64(p.Scale())
	all := st.inkBounds(e, box, style).Inflate(3*sigma + 1/k)
	if sh.Inner {
		// What lies the offset away shades the layer.
		all = all.Union(ble.Rect{X: all.X - sh.X, Y: all.Y - sh.Y, W: all.W, H: all.H})
	}
	whole := all.W*all.H*k*k <= maxWholeShadowPixels && max(all.W, all.H)*k <= maxLayerSide
	g := shadowGrid{area: all, density: k, shrink: 1, whole: whole, all: all}
	reach := math.Abs(sh.X) + math.Abs(sh.Y) + 3*sigma
	for !g.whole && reach*g.density > maxShadowReach {
		g.density /= 2
	}
	if sigma > 0 {
		for sigma*g.density/float64(g.shrink) > maxShadowSigma ||
			all.W*all.H*math.Pow(g.density/float64(g.shrink), 2) > maxShadowBlurPixels {
			g.shrink *= 2
		}
		g.sigma = sigma * g.density / float64(g.shrink)
		if g.shrink > 1 {
			// Halving and scaling back up blur a little themselves.
			g.sigma = math.Sqrt(max(g.sigma*g.sigma-0.25, 1))
		}
	}
	if !g.whole {
		// A few blurred pixels more, for what the passes read.
		g.area = all.Intersect(st.visibleUnits(p).Inflate(reach + 8*float64(g.shrink)/g.density))
	}
	if g.area.Empty() {
		return g, false
	}
	// The source's pixels keep the phase the layer's box has on p, and halve
	// from the same places wherever the area starts.
	cell := float64(g.shrink)
	span := func(origin, from, size float64) (float64, int) {
		anchor := math.Floor(origin*g.density+1e-6) / g.density
		start := anchor + math.Floor((from-anchor)*g.density/cell+1e-6)*cell/g.density
		cells := math.Ceil((from+size-start)*g.density/cell - 1e-6)
		return start, max(1, int(cells)) * g.shrink
	}
	g.area.X, g.w = span(box.X, g.area.X, g.area.W)
	g.area.Y, g.h = span(box.Y, g.area.Y, g.area.H)
	g.area.W, g.area.H = float64(g.w)/g.density, float64(g.h)/g.density
	return g, true
}

// castKey names a shadow worked out during a paint: effect number i of a layer
// in one colour, over the pixels cells of a grid from the layer's box.
type castKey struct {
	e       *ble.Expanded
	i       int
	density float64
	shrink  int
	cells   image.Rectangle
	colour  s.Color
}

// castShadow is the image of a worked-out shadow or noise mask: at is where it goes relative
// to the layer's box, and tint what it is drawn with.
type castShadow struct {
	image *ui.Bitmap
	at    ble.Rect
	tint  s.Color
}

// shapedShadow paints effect number i of e, the shadow sh in colour c, from
// what e paints.
func (st *drawState) shapedShadow(p *ui.Painter, e *ble.Expanded, box ble.Rect, style *nodeStyle, i int, sh Shadow, c s.Color) {
	// Greeked text casts nothing that would show.
	if c.A == 0 || st.greeked(e, style) || sh.Inner && sh.X == 0 && sh.Y == 0 && sh.Blur <= 0 {
		return
	}

	// An outline is as opaque as its fill, and so are its shadows.
	var outline *ui.Path
	fillAlpha, isOutline := outlineAlpha(e.Node, style)
	if isOutline {
		outline = st.shapePath(p, e, boxRect(st.scaleBox(box)), style)
	}
	// A translucent fill also shows an inner shadow inside the shifted
	// outline, which paths do not give.
	if outline != nil && sh.Blur <= 0 && (!sh.Inner || fillAlpha == 1) && st.crispShadow(p, e, box, style, outline, sh, WithAlpha(c, fillAlpha)) {
		return
	}

	// A shadow reads around its pixels, and bands are painted at once: leave
	// it to the paint of the whole picture.
	if st.banded {
		st.whole = true
		return
	}
	g, ok := st.shadowGrid(p, e, box, style, sh)
	if !ok {
		return
	}
	// An outline clips its blurred inner shadow: the blur colours what is
	// outside the shifted shape, and no mask pass is needed.
	clipped := sh.Inner && outline != nil && g.sigma > 0
	if clipped {
		c = WithAlpha(c, fillAlpha)
	}
	offset := func(b ble.Rect) ble.Rect { return ble.Rect{X: b.X + sh.X, Y: b.Y + sh.Y, W: b.W, H: b.H} }
	draw := func(done castShadow) {
		at := ble.Rect{X: box.X + done.at.X, Y: box.Y + done.at.Y, W: done.at.W, H: done.at.H}
		image := func() {
			p.ImageRegion(done.image, ui.Rect{}, st.paintRect(at), ui.ImageOptions{Tint: done.tint})
		}
		if clipped {
			p.ClipPath(outline, image)
		} else {
			image()
		}
	}

	left, top := int(math.Round((g.area.X-box.X)*g.density)), int(math.Round((g.area.Y-box.Y)*g.density))
	key := castKey{e, i, g.density, g.shrink, image.Rect(left, top, left+g.w, top+g.h), c}
	if done, ok := st.cast[key]; ok {
		draw(done)
		return
	}
	// keep draws the finished image over at, and keeps it for the other
	// shadows that include this one.
	keep := func(cv *ui.Canvas, at ble.Rect, tint s.Color) {
		done := castShadow{image: cv.Bitmap(), at: ble.Rect{X: at.X - box.X, Y: at.Y - box.Y, W: at.W, H: at.H}, tint: tint}
		st.cast[key] = done
		draw(done)
	}

	// canvas returns the one for stage n of this effect. Layer stages count
	// down from -1.
	canvas := func(n, w, h int) *ui.Canvas {
		return st.gridCanvas(e, -(i*shadowStages + n), g.whole, w, h)
	}
	source := canvas(shadowSource, g.w, g.h)
	st.paintSource(p, source, e, box, style, -(i*shadowStages + shadowSource), g)

	// A crisp black drop shadow is the layer itself, tinted: the painter does
	// that without a shader.
	if g.sigma == 0 && !sh.Inner && c.R == 0 && c.G == 0 && c.B == 0 {
		keep(source, offset(g.area), c)
		return
	}
	alpha := float32(c.A) / 255
	colour := []float32{float32(c.R) / 255 * alpha, float32(c.G) / 255 * alpha, float32(c.B) / 255 * alpha, alpha}
	blurred, density := source, g.density/float64(g.shrink)
	if g.sigma > 0 {
		// Each halving averages squares of four pixels, so that nothing thin
		// is stepped over.
		small := source
		for level, n := 0, g.shrink; n > 1; level, n = level+1, n/2 {
			w, h := small.Size()
			half := canvas(shadowHalved+level, w/2, h/2)
			from := small.Bitmap()
			half.Draw(p, func(cp *ui.Painter) {
				cp.ImageRegion(from, ui.Rect{}, ui.Rect{W: float32(w / 2), H: float32(h / 2)})
			})
			small = half
		}
		tint, invert := []float32{0, 0, 0, 1}, float32(0)
		switch {
		case clipped:
			tint, invert = colour, 1
		case !sh.Inner:
			tint = colour
		}
		w, h := small.Size()
		blurred = canvas(shadowBlurred, w, h)
		blurShadow(p, small, canvas(shadowAcross, w, h), blurred, g.sigma, tint, invert)
		if clipped || !sh.Inner {
			keep(blurred, offset(g.area), s.Color{})
			return
		}
	}

	// What is left colours the alpha at full resolution: an inner shadow is
	// held by the source's shape, however wide its blur.
	images := [4]*ui.Bitmap{blurred.Bitmap()}
	shift, inner := []float32{0, 0}, 0
	if sh.Inner {
		images[1] = source.Bitmap()
		shift, inner = []float32{float32(sh.X), float32(sh.Y)}, 1
	}
	options := shader.Options{Images: images, Uniforms: map[string]any{
		"Color": colour, "Extent": []float32{float32(g.area.W), float32(g.area.H)}, "Offset": shift,
		"Density": float32(density), "ShapeDensity": float32(g.density), "Inner": inner,
	}}
	at := g.area
	if !sh.Inner {
		at = offset(at)
	}
	// Drawn straight onto p the shader runs on every core, which it does not
	// into a canvas. A shadow needs one as the source of another, which will
	// ask for it again, and below full resolution.
	if !st.inSource && g.density == st.zoom*float64(p.Scale()) {
		shadowPass.Draw(p, st.paintRect(at), options)
		return
	}
	coloured := canvas(shadowColoured, g.w, g.h)
	coloured.Draw(p, func(cp *ui.Painter) {
		shadowPass.Draw(cp, ui.Rect{W: float32(g.w), H: float32(g.h)}, options)
	})
	keep(coloured, at, s.Color{})
}

// gridCanvas returns the canvas of stage for e's effects. A canvas shows what
// was drawn into it last, so one that covers only what shows (not whole) is
// not kept: another part of the frame may paint another part of the layer.
func (st *drawState) gridCanvas(e *ble.Expanded, stage int, whole bool, w, h int) *ui.Canvas {
	if !whole {
		return ui.NewCanvas(w, h)
	}
	return st.layerCanvas(e, stage, w, h)
}

// paintSource draws into source, on the pixels of g, what e paints without its
// own effects. stage keys the layers painted inside it. It makes st.cast, which
// the paints inside share.
func (st *drawState) paintSource(p *ui.Painter, source *ui.Canvas, e *ble.Expanded, box ble.Rect, style *nodeStyle, stage int, g shadowGrid) {
	if st.cast == nil {
		st.cast = map[castKey]castShadow{}
	}
	// The boxes move to the canvas rather than the painter: it rasterises a
	// path under a transform in tiles, whose seams show.
	nested := st.offscreen(e, stage, g.density)
	nested.bare = e
	nested.inSource = true
	nested.once = st.once || !g.whole
	nested.boxes = st.boxes.Shifted(-g.area.X, -g.area.Y)
	moved := ble.Rect{X: box.X - g.area.X, Y: box.Y - g.area.Y, W: box.W, H: box.H}
	source.Draw(p, func(cp *ui.Painter) { nested.body(cp, e, moved, style, 1) })
}

// blurShadow draws the alpha of source into result, blurred by sigma pixels
// one direction at a time through across and coloured as shadowBlurPass
// does. All three are one size.
func blurShadow(p *ui.Painter, source, across, result *ui.Canvas, sigma float64, colour []float32, invert float32) {
	w, h := source.Size()
	full := ui.Rect{W: float32(w), H: float32(h)}
	weights := blurWeights(sigma, shadowReach)
	for _, pass := range []struct {
		from, to    *ui.Canvas
		dir, colour []float32
		invert      float32
	}{{source, across, []float32{1, 0}, []float32{0, 0, 0, 1}, 0}, {across, result, []float32{0, 1}, colour, invert}} {
		pass.to.Draw(p, func(cp *ui.Painter) {
			shadowBlurPass.Draw(cp, full, shader.Options{
				Images:   [4]*ui.Bitmap{pass.from.Bitmap()},
				Uniforms: map[string]any{"Dir": pass.dir, "Color": pass.colour, "Invert": pass.invert, "Weights": weights},
			})
		})
	}
}

// opaqueGradient reports whether the gradient f hides all beneath it.
func opaqueGradient(f *ble.Paint) bool {
	return f.Opacity >= 1 && f.Blend == ble.BlendModes[0] && len(f.Stops) > 0 &&
		!slices.ContainsFunc(f.Stops, func(s ble.GradientStop) bool { return s.Color.A < 255 })
}

// outlineAlpha reports whether n paints one outline filled with plain colours
// or opaque gradients and nothing else, and how opaque that fill is.
func outlineAlpha(n *ble.Node, style *nodeStyle) (float32, bool) {
	switch n.Type {
	case "ellipse", "polygon", "path":
	default:
		return 0, false
	}
	if style.stroked && style.strokeWidth > 0 && len(style.strokePaints) > 0 || len(style.fills) == 0 {
		return 0, false
	}
	uncovered := float32(1)
	for _, f := range style.fills {
		if f.Kind == ble.GradientPaint && opaqueGradient(&f) {
			uncovered = 0
			continue
		}
		if f.Kind != ble.SolidPaint || !f.HasColor || f.Blend != ble.BlendModes[0] {
			return 0, false
		}
		uncovered *= 1 - float32(UIColor(f.Color).A)/255
	}
	return 1 - uncovered, true
}

// crispShadow paints the unblurred shadow sh of a layer whose shape is outline
// with paths, and reports whether it could.
func (st *drawState) crispShadow(p *ui.Painter, e *ble.Expanded, box ble.Rect, style *nodeStyle, outline *ui.Path, sh Shadow, c s.Color) bool {
	// An inner shadow is what an even-odd fill of a surrounding rectangle and
	// the shifted outline covers, which holds for a path filled by that rule
	// and for the single loops of ellipses and polygons.
	if sh.Inner && e.Node.Type == "path" && !st.shape(e, style).evenOdd {
		return false
	}
	moved := ble.Rect{X: box.X + sh.X, Y: box.Y + sh.Y, W: box.W, H: box.H}
	// A path of its own, as an inner shadow adds to it.
	shifted := st.shape(e, style).path(boxRect(st.scaleBox(moved)))
	if !sh.Inner {
		p.FillPath(shifted, c)
		return true
	}
	a, b := outline.Bounds(), shifted.Bounds()
	x0, y0 := min(a.X, b.X)-1, min(a.Y, b.Y)-1
	x1, y1 := max(a.X+a.W, b.X+b.W)+1, max(a.Y+a.H, b.Y+b.H)+1
	shifted.MoveTo(x0, y0).LineTo(x1, y0).LineTo(x1, y1).LineTo(x0, y1).Close().FillRule(ui.EvenOdd)
	p.ClipPath(outline, func() { p.FillPath(shifted, c) })
	return true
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
		if b, ok := st.shape(e, style).bounds(boxRect(box)); ok {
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
	for child, mask := range st.d.MaskedChildren(e) {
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
		if b, ok = HeldBounds(st.d, st.boxes, b, mask); ok {
			all = all.Union(b)
		}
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
