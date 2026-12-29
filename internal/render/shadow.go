package render

// shadow.go paints the drop and inner shadows of layers whose shadows follow
// their shape (ble.ShadowFollowsShape): the layer is painted offscreen without
// its effects, its alpha is blurred, and a shader colours the result. A layer
// that is one filled outline needs less: its crisp shadows are paths, and its
// outline clips its inner ones. It also measures what shadows and layer blurs
// reach.

import (
	"blueline/internal/ble"
	"math"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/shader"
)

// shadowBlurPass is one direction of a Gaussian blur of alpha alone, coloured
// by Color; with Invert 1 it colours what the blur leaves clear instead. The
// CPU interpreter runs shaders a pixel at a time, so it reads few pixels:
// shadows are blurred at a low enough resolution (maxShadowSigma), with weights
// worked out beforehand (blurWeights).
var shadowBlurPass = shader.MustCompile(`package main

var Dir vec2
var Color vec4
var Invert float
var Weights [4]float

func Fragment(dst vec4, pos vec2) vec4 {
	a := image0At(dst.xy).a * Weights[0]
	for i := 1; i <= 3; i++ {
		d := Dir * float(i)
		a += (image0At(dst.xy+d).a + image0At(dst.xy-d).a) * Weights[i]
	}
	return Color * mix(a, 1.0-a, Invert)
}
`)

// maxShadowSigma is the widest shadow blur, in pixels, shadowBlurPass reads.
const maxShadowSigma = 1

// maxShadowPassPixels is the most pixels a shadow shader runs over, about a quarter
// a second a pass on the CPU interpreter. The shadows of larger layers are
// worked out at a lower resolution and scaled up, which softens their edges.
const maxShadowPassPixels = 256 << 10

// blurWeights are shadowBlurPass's weights for a blur of sigma pixels: that of
// the pixel itself and of the pixels each further step to both sides.
func blurWeights(sigma float64) []float32 {
	weights := make([]float32, 4)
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
// so that its canvases keep their size as the view moves. A larger one covers
// only what shows.
const maxWholeShadowPixels = 4 << 20

// Stages of a node's shadow layers, below zero: those of its blur, text fills
// and blends are from zero up. Each effect has its own.
const (
	shadowSource = iota + 1
	shadowAcross
	shadowBlurred
	shadowShape
	shadowColoured
	shadowStages
)

// castKey names a drop shadow worked out during a paint: effect number i of a
// layer in one colour, at density pixels a unit.
type castKey struct {
	e       *ble.Expanded
	i       int
	density float64
	colour  s.Color
}

// castShadow is the image of a worked-out drop shadow: at is where it goes
// relative to the layer's box, and tint what it is drawn with.
type castShadow struct {
	image *ui.Bitmap
	at    ble.Rect
	tint  s.Color
}

// draw puts the image over at, in document units.
func (c castShadow) draw(st *drawState, p *ui.Painter, at ble.Rect) {
	p.ImageRegion(c.image, ui.Rect{}, st.paintRect(at), ui.ImageOptions{Tint: c.tint})
}

// shapedShadow paints effect number i of e, the shadow sh in colour c, from
// what e paints.
func (st *drawState) shapedShadow(p *ui.Painter, e *ble.Expanded, box ble.Rect, style *nodeStyle, i int, sh Shadow, c s.Color) {
	// Greeked text casts nothing that would show.
	greeked := e.Node.Type == "text" && st.visible != nil && style.fontSize*st.zoom < greekFontPixels
	if c.A == 0 || greeked || sh.Inner && sh.X == 0 && sh.Y == 0 && sh.Blur <= 0 {
		return
	}
	sigma := max(sh.Blur, 0) / 2

	// An outline is as opaque as its fill, and so are its shadows.
	var outline *ui.Path
	fillAlpha, isOutline := outlineAlpha(e.Node, style)
	if isOutline {
		outline = st.shapePath(e, boxRect(st.scaleBox(box)), style.theme)
	}
	if outline != nil && sigma == 0 && st.crispShadow(p, e, box, style, outline, sh, WithAlpha(c, fillAlpha)) {
		return
	}

	// A shadow reads around its pixels, and bands are painted at once: leave
	// it to the paint of the whole picture.
	if st.banded {
		st.whole = true
		return
	}
	k := st.zoom * float64(p.Scale())
	area := st.inkBounds(e, box, style).Inflate(3*sigma + 1/k)
	if sh.Inner {
		// What lies the offset away shades the layer.
		area = area.Union(ble.Rect{X: area.X - sh.X, Y: area.Y - sh.Y, W: area.W, H: area.H})
	}
	whole := area.W*area.H*k*k <= maxWholeShadowPixels
	if !whole {
		area = area.Intersect(st.visibleUnits(p).Inflate(math.Abs(sh.X) + math.Abs(sh.Y) + 3*sigma))
	}
	if area.Empty() {
		return
	}
	// On the pixel grid, the offscreen shape lines up with the one shown.
	x, y := math.Floor(area.X*k)/k, math.Floor(area.Y*k)/k
	area = ble.Rect{X: x, Y: y, W: area.X + area.W - x, H: area.Y + area.H - y}

	// What shaders read and write stays within their budget.
	budget := math.Sqrt(maxShadowPassPixels / (area.W * area.H))
	// A crisp black drop shadow is the layer itself, tinted: the painter does
	// that without a shader.
	tinted := sigma == 0 && !sh.Inner && c.R == 0 && c.G == 0 && c.B == 0
	density := k
	switch {
	case tinted:
	case sigma == 0:
		density = min(k, budget)
	default:
		density = min(k, budget, maxShadowSigma/sigma)
	}
	sw, rows, density := layerSize(area, density)

	// An outline clips its inner shadow: the blur colours what is outside the
	// shifted shape, and no full-resolution mask is needed.
	clipped := sh.Inner && outline != nil && sigma > 0
	if clipped {
		c = WithAlpha(c, fillAlpha)
	}

	// Only drop shadows are asked for more than once: inner ones are left out
	// of the pictures other shadows are cast from.
	key := castKey{e, i, density, c}
	keep := !sh.Inner && whole
	if found, ok := st.cast[key]; ok && keep {
		found.draw(st, p, ble.Rect{X: box.X + found.at.X, Y: box.Y + found.at.Y, W: found.at.W, H: found.at.H})
		return
	}
	// Made here so that the offscreen paints below share it.
	if st.cast == nil {
		st.cast = map[castKey]castShadow{}
	}

	// Layer stages count down from -1.
	stage := func(n int) int { return -(i*shadowStages + n) }
	// The boxes move to the canvas rather than the painter: it rasterises a
	// path under a transform in tiles, whose seams show.
	paintShape := func(n, w, h int, density float64) *ui.Canvas {
		cv := st.layerCanvas(e, stage(n), w, h)
		nested := st.offscreen(e, stage(n), density)
		nested.bare = e
		nested.alphaOnly = true
		nested.boxes = st.boxes.Shifted(-area.X, -area.Y)
		moved := ble.Rect{X: box.X - area.X, Y: box.Y - area.Y, W: box.W, H: box.H}
		cv.Draw(p, func(cp *ui.Painter) { nested.body(cp, e, moved, style, 1) })
		return cv
	}
	// covered is where an image of w by h pixels at density lies.
	covered := func(w, h int, density float64) ble.Rect {
		return ble.Rect{X: area.X, Y: area.Y, W: float64(w) / density, H: float64(h) / density}
	}
	offset := func(b ble.Rect) ble.Rect { return ble.Rect{X: b.X + sh.X, Y: b.Y + sh.Y, W: b.W, H: b.H} }
	// show draws the finished image over at, and keeps a drop shadow's.
	show := func(cv *ui.Canvas, at ble.Rect, tint s.Color) {
		done := castShadow{image: cv.Bitmap(), at: ble.Rect{X: at.X - box.X, Y: at.Y - box.Y, W: at.W, H: at.H}, tint: tint}
		done.draw(st, p, at)
		if keep {
			st.cast[key] = done
		}
	}

	source := paintShape(shadowSource, sw, rows, density)
	if tinted {
		show(source, offset(covered(sw, rows, density)), c)
		return
	}
	alpha := float32(c.A) / 255
	colour := []float32{float32(c.R) / 255 * alpha, float32(c.G) / 255 * alpha, float32(c.B) / 255 * alpha, alpha}
	blurred := source
	if sigma > 0 {
		tint, invert := []float32{0, 0, 0, 1}, float32(0)
		switch {
		case clipped:
			tint, invert = colour, 1
		case !sh.Inner:
			tint = colour
		}
		blurred = st.layerCanvas(e, stage(shadowBlurred), sw, rows)
		blurShadow(p, source, st.layerCanvas(e, stage(shadowAcross), sw, rows), blurred, sigma*density, tint, invert)
	}
	switch {
	case clipped:
		p.ClipPath(outline, func() { show(blurred, offset(covered(sw, rows, density)), s.Color{}) })
		return
	case sigma > 0 && !sh.Inner:
		show(blurred, offset(covered(sw, rows, density)), s.Color{})
		return
	}

	// The shape that holds an inner shadow stays as sharp as the budget
	// allows however wide the blur is.
	w, h, full := layerSize(area, min(k, budget))
	images := [4]*ui.Bitmap{blurred.Bitmap()}
	shift, inner := []float32{0, 0}, 0
	at := covered(w, h, full)
	if sh.Inner {
		shape := blurred
		if sigma > 0 {
			shape = paintShape(shadowShape, w, h, full)
		}
		images[1] = shape.Bitmap()
		shift, inner = []float32{float32(sh.X), float32(sh.Y)}, 1
	}
	uniforms := map[string]any{
		"Color": colour, "Extent": []float32{float32(at.W), float32(at.H)}, "Offset": shift,
		"Density": float32(density), "ShapeDensity": float32(full), "Inner": inner,
	}
	options := shader.Options{Images: images, Uniforms: uniforms}
	if !sh.Inner {
		at = offset(at)
	}
	// Drawn straight onto p the shader runs on every core, which it does not
	// into a canvas. The canvas is for a shadow worked out below full
	// resolution, and for a layer with children, whose drop shadow is kept.
	if full == k && (sh.Inner || len(e.Children) == 0) {
		shadowPass.Draw(p, st.paintRect(at), options)
		return
	}
	coloured := st.layerCanvas(e, stage(shadowColoured), w, h)
	coloured.Draw(p, func(cp *ui.Painter) {
		shadowPass.Draw(cp, ui.Rect{W: float32(w), H: float32(h)}, options)
	})
	show(coloured, at, s.Color{})
}

// blurShadow draws the alpha of source into result, blurred by sigma pixels
// one direction at a time through across and coloured as shadowBlurPass
// does. All three are one size.
func blurShadow(p *ui.Painter, source, across, result *ui.Canvas, sigma float64, colour []float32, invert float32) {
	w, h := source.Size()
	full := ui.Rect{W: float32(w), H: float32(h)}
	weights := blurWeights(sigma)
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

// outlineAlpha reports whether n paints one outline filled with plain colours
// and nothing else, and how opaque that fill is.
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
	if sh.Inner && e.Node.Type == "path" && !EvenOdd(st.d, e.Node, style.theme) {
		return false
	}
	moved := ble.Rect{X: box.X + sh.X, Y: box.Y + sh.Y, W: box.W, H: box.H}
	shifted := st.shapePath(e, boxRect(st.scaleBox(moved)), style.theme)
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
