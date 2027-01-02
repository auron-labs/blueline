package render

// effects.go paints a node's `effect` list: drop and inner shadows, noise
// (noise.go), background blur and layer blur. Blur radii are read as Skia and Figma do,
// the radius being twice the Gaussian's standard deviation.

import (
	"blueline/internal/ble"
	"cmp"
	"hash/maphash"
	"math"
	"unicode/utf8"

	"github.com/auron-labs/mygo/plugins/glass"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/shader"
)

// EffectEnabled reports whether the effect m applies; a flag that does not
// resolve to a boolean counts as enabled.
func EffectEnabled(d *ble.Document, m map[string]any, t ble.Theme) bool {
	v, err := d.Eval(m["enabled"], t)
	b, ok := v.(bool)
	return err != nil || !ok || b
}

func (st *drawState) effectNum(v any, t ble.Theme) float64 {
	f, _ := st.effectNumber(v, t)
	return f
}

// effectNumber is effectNum, reporting whether v resolves to a number.
func (st *drawState) effectNumber(v any, t ble.Theme) (float64, bool) {
	v, err := st.d.Eval(v, t)
	if err != nil {
		return 0, false
	}
	return ble.Number(v)
}

func (st *drawState) effectMaps(n *ble.Node, t ble.Theme) []map[string]any {
	var out []map[string]any
	for _, eff := range ble.EffectList(n.Value("effect")) {
		if m, ok := eff.(map[string]any); ok && EffectEnabled(st.d, m, t) {
			out = append(out, m)
		}
	}
	return out
}

// Shadow is a drop or inner shadow as it is painted, in document units.
type Shadow struct {
	Inner              bool
	X, Y, Blur, Spread float64
	Color              s.Color
}

func (st *drawState) shadow(m map[string]any, t ble.Theme) Shadow {
	sh := Shadow{
		Inner:  ble.EffectKind(m) == ble.EffectInnerShadow,
		Blur:   st.effectNum(m["blur"], t),
		Spread: st.effectNum(m["spread"], t),
	}
	if o, ok := m["offset"].(map[string]any); ok {
		sh.X, sh.Y = st.effectNum(o["x"], t), st.effectNum(o["y"], t)
	}
	sh.Color = st.effectColor(m, t)
	return sh
}

// effectColor is the colour of a shadow or noise effect.
func (st *drawState) effectColor(m map[string]any, t ble.Theme) s.Color {
	c, ok := EvalColor(st.d, cmp.Or(m["color"], ble.DefaultShadowColor), t)
	if !ok {
		return s.RGBA(0, 0, 0, 0.2510)
	}
	return c
}

func (st *drawState) shadows(n *ble.Node, t ble.Theme) []Shadow {
	var out []Shadow
	for _, m := range st.effectMaps(n, t) {
		if ble.IsShadowKind(ble.EffectKind(m)) {
			out = append(out, st.shadow(m, t))
		}
	}
	return out
}

// Shadows are n's enabled drop and inner shadows in theme t, in list order.
func Shadows(d *ble.Document, n *ble.Node, t ble.Theme) []Shadow {
	return (&drawState{d: d}).shadows(n, t)
}

// LayerBlurSigma is the standard deviation of n's layer blur, 0 without one.
func LayerBlurSigma(d *ble.Document, n *ble.Node, t ble.Theme) float64 {
	return (&drawState{d: d}).layerBlurSigma(n, t)
}

// effects paints the node's drop shadows and background blur, which sit under
// its fill (inner false), or its inner shadows and noise, which sit over it
// (inner true). box is the node's box in document units. Layer blur is applied to the
// whole node by blurredLayer.
func (st *drawState) effects(p *ui.Painter, e *ble.Expanded, box ble.Rect, style *nodeStyle, opacity float32, inner bool) {
	n, t := e.Node, style.theme
	r := boxRect(st.scaleBox(box))
	radius, corners, _ := st.d.CornerRadii(n, t)
	radius = float64(st.px(radius))
	for i := range corners {
		corners[i] = float64(st.px(corners[i]))
	}
	// grains counts the noise effects painted, which sets their patterns apart.
	grains := 0
	for i, m := range st.effectMaps(n, t) {
		switch kind := ble.EffectKind(m); kind {
		case ble.EffectDropShadow, ble.EffectInnerShadow:
			if (kind == ble.EffectInnerShadow) != inner {
				continue
			}
			sh := st.shadow(m, t)
			c := WithAlpha(sh.Color, opacity)
			switch {
			case style.shaped:
				st.shapedShadow(p, e, box, style, i, sh, c)
			case inner:
				p.InsetShadow(r, float32(radius), st.px(sh.X), st.px(sh.Y), st.px(sh.Blur), st.px(sh.Spread), c)
			default:
				p.Shadow(r, float32(radius), st.px(sh.X), st.px(sh.Y), st.px(sh.Blur), st.px(sh.Spread), c)
			}
		case ble.EffectBackgroundBlur:
			if !inner {
				st.backgroundBlur(p, n, r, corners, st.effectNum(m["radius"], t))
			}
		case ble.EffectNoise:
			if !inner {
				continue
			}
			g := st.grain(m, t, grains)
			g.colour = WithAlpha(g.colour, opacity)
			if g.colour.A > 0 && g.density > 0 {
				st.noise(p, e, box, style, g, r, float32(radius))
				grains++
			}
		case ble.EffectShader:
			if inner {
				p.StrokeDashed(r, s.RGBA(120, 90, 240, 0.4706), float32(radius), st.px(1))
			}
		}
	}
}

// backgroundBlur blurs what is painted beneath the node inside its shape. The
// painter blurs within a rounded rectangle, so an ellipse uses the radii that
// fit it and polygons and paths use their bounding box.
func (st *drawState) backgroundBlur(p *ui.Painter, n *ble.Node, r ui.Rect, corners [4]float64, radius float64) {
	if radius <= 0 {
		return
	}
	st.whole = true
	st.found.Beneath = true
	radii := [4]float32{float32(corners[0]), float32(corners[1]), float32(corners[2]), float32(corners[3])}
	if n.Type == "ellipse" {
		h := min(r.W, r.H) / 2
		radii = [4]float32{h, h, h, h}
	}
	// The painter's blur radius is in pixels of the screen, not of the transformed document.
	glass.Blur{Radius: float32(ble.BlurSigma(radius) * st.zoom)}.PaintMaterial(p, r, radii)
}

func (st *drawState) layerBlurSigma(n *ble.Node, t ble.Theme) float64 {
	sigma := 0.0
	for _, m := range st.effectMaps(n, t) {
		if ble.EffectKind(m) == ble.EffectLayerBlur {
			sigma += ble.BlurSigma(max(0, st.effectNum(m["radius"], t)))
		}
	}
	return sigma
}

// maxPassSigma is the widest blur, in pixels, one blur pass reads. Wider
// blurs render their layer at a lower resolution, which a blur does not miss.
const maxPassSigma = 4

const maxLayerSide = 4096

// maxPassReach is how many pixels to each side a pass of maxPassSigma reads:
// three deviations.
const maxPassReach = 3 * maxPassSigma

// blurPass is one direction of a separable Gaussian blur, run on the CPU
// interpreter or the GPU alike. Both passes read premultiplied pixels. The
// weights are worked out beforehand and a narrow blur reads only Reach pixels
// to each side: the interpreter runs this for every pixel of an export.
var blurPass = shader.MustCompile(`package main

var Dir vec2
var Reach int
var Weights [13]float

func Fragment(dst vec4, pos vec2) vec4 {
	sum := image0At(dst.xy) * Weights[0]
	for i := 1; i <= 12; i++ {
		if i > Reach {
			break
		}
		d := Dir * float(i)
		sum += (image0At(dst.xy+d) + image0At(dst.xy-d)) * Weights[i]
	}
	return sum
}
`)

// blurredLayer paints the node and its subtree to an offscreen layer, blurs
// the layer and draws it over p.
func (st *drawState) blurredLayer(p *ui.Painter, e *ble.Expanded, sigma float64, opacity float32) {
	bounds, ok := st.visualBounds(e)
	if !ok {
		return
	}
	// Only the visible part of the layer, and what blurs into it, is drawn.
	area := bounds.Intersect(st.visibleUnits(p).Inflate(3 * sigma))
	if area.Empty() {
		return
	}

	k := st.zoom * float64(p.Scale())
	if px := sigma * k; px > maxPassSigma {
		k *= maxPassSigma / px
	}
	w, h, k := layerSize(area, k)
	sigmaPx := float32(sigma * k)

	source, across, result := st.layerCanvas(e, 0, w, h), st.layerCanvas(e, 1, w, h), st.layerCanvas(e, 2, w, h)
	// Content just outside the visible region still blurs into it.
	nested := st.offscreen(e, 0, k)
	box := st.boxes.At(e)
	style := st.style(e)
	source.Draw(p, func(cp *ui.Painter) {
		cp.Transform(ui.Translation(-float32(area.X*k), -float32(area.Y*k)).Around(0, 0), func() {
			nested.content(cp, e, box, style, 1)
		})
	})
	blurInto(p, source, across, result, sigmaPx)
	var tint s.Color
	if opacity < 1 {
		tint = s.RGBA(255, 255, 255, opacity)
	}
	p.ImageRegion(result.Bitmap(), ui.Rect{}, ui.Rect{X: st.px(area.X), Y: st.px(area.Y), W: st.px(float64(w) / k), H: st.px(float64(h) / k)}, ui.ImageOptions{Tint: tint})
}

// blurInto draws source into result blurred by sigma pixels, one direction at
// a time through across. All three are one size.
func blurInto(p *ui.Painter, source, across, result *ui.Canvas, sigma float32) {
	w, h := source.Size()
	full := ui.Rect{W: float32(w), H: float32(h)}
	reach := min(max(int(math.Ceil(3*float64(sigma))), 1), maxPassReach)
	weights := make([]float32, maxPassReach+1)
	copy(weights, blurWeights(float64(sigma), reach))
	for _, pass := range []struct {
		from, to *ui.Canvas
		dir      []float32
	}{{source, across, []float32{1, 0}}, {across, result, []float32{0, 1}}} {
		pass.to.Draw(p, func(cp *ui.Painter) {
			blurPass.Draw(cp, full, shader.Options{Images: [4]*ui.Bitmap{pass.from.Bitmap()}, Uniforms: map[string]any{"Dir": pass.dir, "Reach": reach, "Weights": weights}})
		})
	}
}

// visibleUnits is the part of p that is shown, in the units the node boxes
// are in.
func (st *drawState) visibleUnits(p *ui.Painter) ble.Rect {
	vis := p.Visible()
	k := float64(st.px(1))
	return ble.Rect{X: float64(vis.X) / k, Y: float64(vis.Y) / k, W: float64(vis.W) / k, H: float64(vis.H) / k}
}

// layerSize is the pixel size of an offscreen layer covering area at k pixels
// a unit, and the density it gets once neither side passes maxLayerSide.
func layerSize(area ble.Rect, k float64) (w, h int, density float64) {
	k = min(k, maxLayerSide/area.W, maxLayerSide/area.H)
	return max(1, int(math.Ceil(area.W*k))), max(1, int(math.Ceil(area.H*k))), k
}

// layerCanvas returns the offscreen canvas for one stage of e's layers, kept
// between frames so a repaint does not allocate textures.
func (st *drawState) layerCanvas(e *ble.Expanded, stage, w, h int) *ui.Canvas {
	st.whole = true
	if st.images == nil || st.once {
		return ui.NewCanvas(w, h)
	}
	return st.images.layer(layerKey{e.Node, stage, st.within}, w, h)
}

var layerSeed = maphash.MakeSeed()

// offscreen is the state that paints into the layer of e's stage, at k pixels
// a document unit. A canvas shows only what was last drawn into it, so what is
// painted offscreen keys its own layers apart from those of the same nodes
// painted elsewhere in the frame.
func (st *drawState) offscreen(e *ble.Expanded, stage int, k float64) *drawState {
	nested := *st
	nested.zoom, nested.baked = k, true
	nested.visible = nil
	// What is painted offscreen is painted whole, as one thing.
	nested.part, nested.places, nested.stopped = nil, nil, false
	// A canvas is painted upright, whatever it is drawn under.
	nested.turned = false
	nested.depth++
	nested.within = maphash.Comparable(layerSeed, layerKey{e.Node, stage, st.within})
	return &nested
}

// visualBounds is where e paints, in its parent's frame: its box, its
// children, shadows and stroke, carried through its transform, and the reach
// of its layer blur.
func (st *drawState) visualBounds(e *ble.Expanded) (ble.Rect, bool) {
	_, dx, dy := st.boxes.Unshifted()
	b, ok := st.laidBounds(e)
	b.X += dx
	b.Y += dy
	return b, ok
}

// laidBounds is visualBounds where the layout put e, which stays the same
// whichever region a paint shows.
func (st *drawState) laidBounds(e *ble.Expanded) (ble.Rect, bool) {
	if x, ok := st.extents[e]; ok {
		return x.bounds, x.painted
	}
	b, ok := st.computeBounds(e)
	if st.extents == nil {
		st.extents = map[*ble.Expanded]extent{}
	}
	st.extents[e] = extent{b, ok}
	return b, ok
}

type extent struct {
	bounds  ble.Rect
	painted bool
}

func (st *drawState) computeBounds(e *ble.Expanded) (ble.Rect, bool) {
	boxes, _, _ := st.boxes.Unshifted()
	box, ok := boxes.Get(e)
	if !ok {
		return ble.Rect{}, false
	}
	t := st.themeAt(e)
	if en, ok := st.d.EvalBool(e.Node, "enabled", t); ok && !en {
		return ble.Rect{}, false
	}
	b := box.Inflate(st.overflow(e, t))
	for child, mask := range st.d.MaskedChildren(e) {
		cb, ok := st.laidBounds(child)
		if !ok {
			continue
		}
		if cb, ok = HeldBounds(st.d, boxes, cb, mask); ok {
			b = b.Union(cb)
		}
	}
	// A shaped layer's shadow follows all it paints, not only its box.
	if shadows := st.shadows(e.Node, t); len(shadows) > 0 && st.d.ShadowFollowsShape(e.Node, t) {
		b = withShadows(b, shadows)
	}
	if x := st.d.NodeTransform(e, box, st.themeAt(e)); !x.Identity() {
		b = x.Matrix().MapRect(b)
	}
	return b.Inflate(3 * st.layerBlurSigma(e.Node, t)), true
}

// textReach bounds how far text can run past its box, which does not clip it.
// No glyph advances more than 1.5em, so that plus letter spacing per character is enough
// whether the text is one long line or wraps into one-character lines.
func (st *drawState) textReach(n *ble.Node, t ble.Theme) float64 {
	content, _ := st.d.EvalStr(n, "content", t)
	size, _ := st.d.EvalNum(n, "fontSize", t)
	if size <= 0 {
		size = 16
	}
	spacing, _ := st.d.EvalNum(n, "letterSpacing", t)
	return float64(utf8.RuneCountInString(content)) * (size*1.5 + max(spacing, 0))
}

func (st *drawState) overflow(e *ble.Expanded, t ble.Theme) float64 {
	reach := st.d.StrokeWidth(e.Node, t)
	if e.Node.Type == "text" {
		reach = max(reach, st.textReach(e.Node, t))
	}
	shadows := st.shadows(e.Node, t)
	if len(shadows) == 0 || st.d.ShadowFollowsShape(e.Node, t) {
		return reach
	}
	for _, sh := range shadows {
		if !sh.Inner {
			reach = max(reach, math.Abs(sh.X)+math.Abs(sh.Y)+sh.Blur+max(sh.Spread, 0))
		}
	}
	return reach
}
