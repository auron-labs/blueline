package render

// effects.go paints a node's `effect` list: drop and inner shadows,
// background blur and layer blur. Blur radii are read as Skia and Figma do,
// the radius being twice the Gaussian's standard deviation.

import (
	"blueline/internal/ble"
	"cmp"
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
	v, err := st.d.Eval(v, t)
	if err != nil {
		return 0
	}
	f, ok := ble.Number(v)
	if !ok {
		return 0
	}
	return f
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

// effects paints the node's shadows and background blur: those that sit under
// the fill (inner false) or over it (inner true). Layer blur is applied to the
// whole node by blurredLayer.
func (st *drawState) effects(p *ui.Painter, e *ble.Expanded, r ui.Rect, t ble.Theme, opacity float32, inner bool) {
	n := e.Node
	radius, corners, _ := st.d.CornerRadii(n, t)
	radius = float64(st.px(radius))
	for i := range corners {
		corners[i] = float64(st.px(corners[i]))
	}
	for _, m := range st.effectMaps(n, t) {
		switch kind := ble.EffectKind(m); kind {
		case ble.EffectDropShadow, ble.EffectInnerShadow:
			if (kind == ble.EffectInnerShadow) != inner {
				continue
			}
			var ox, oy float64
			if o, ok := m["offset"].(map[string]any); ok {
				ox, oy = st.effectNum(o["x"], t), st.effectNum(o["y"], t)
			}
			ox, oy = float64(st.px(ox)), float64(st.px(oy))
			blur := float64(st.px(st.effectNum(m["blur"], t)))
			c, ok := EvalColor(st.d, cmp.Or(m["color"], ble.DefaultShadowColor), t)
			if !ok {
				c = s.RGBA(0, 0, 0, 0.2510)
			}
			if inner {
				st.innerShadow(p, r, float32(radius), float32(ox), float32(oy), float32(blur), WithAlpha(c, opacity))
			} else {
				spread := st.px(st.effectNum(m["spread"], t))
				p.Shadow(r, float32(radius), float32(ox), float32(oy), float32(blur), spread, WithAlpha(c, opacity))
			}
		case ble.EffectBackgroundBlur:
			if !inner {
				st.backgroundBlur(p, n, r, corners, st.effectNum(m["radius"], t))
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
	radii := [4]float32{float32(corners[0]), float32(corners[1]), float32(corners[2]), float32(corners[3])}
	if n.Type == "ellipse" {
		h := min(r.W, r.H) / 2
		radii = [4]float32{h, h, h, h}
	}
	// The painter's blur radius is in pixels of the screen, not of the transformed document.
	glass.Blur{Radius: float32(ble.BlurSigma(radius) * st.zoom)}.PaintMaterial(p, r, radii)
}

func (st *drawState) layerBlurSigma(e *ble.Expanded, t ble.Theme) float64 {
	sigma := 0.0
	for _, m := range st.effectMaps(e.Node, t) {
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

// blurPass is one direction of a separable Gaussian blur, run on the CPU
// interpreter or the GPU alike. Both passes read premultiplied pixels.
var blurPass = shader.MustCompile(`package main

var Dir vec2
var Sigma float

func Fragment(dst vec4, pos vec2) vec4 {
	sum := vec4(0)
	total := 0.0
	for i := -12; i <= 12; i++ {
		w := exp(-float(i*i) / (2 * Sigma * Sigma))
		sum += image0At(dst.xy+Dir*float(i)) * w
		total += w
	}
	return sum / total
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
	nested := *st
	nested.zoom, nested.baked = k, true
	// Content just outside the visible region still blurs into it.
	nested.visible = nil
	box := st.boxes.At(e)
	style := st.style(e)
	source.Draw(p, func(cp *ui.Painter) {
		cp.Transform(ui.Translation(-float32(area.X*k), -float32(area.Y*k)).Around(0, 0), func() {
			nested.content(cp, e, box, style, 1)
		})
	})
	full := ui.Rect{W: float32(w), H: float32(h)}
	across.Draw(p, func(cp *ui.Painter) {
		blurPass.Draw(cp, full, shader.Options{Images: [4]*ui.Bitmap{source.Bitmap()}, Uniforms: map[string]any{"Dir": []float32{1, 0}, "Sigma": sigmaPx}})
	})
	result.Draw(p, func(cp *ui.Painter) {
		blurPass.Draw(cp, full, shader.Options{Images: [4]*ui.Bitmap{across.Bitmap()}, Uniforms: map[string]any{"Dir": []float32{0, 1}, "Sigma": sigmaPx}})
	})
	var tint s.Color
	if opacity < 1 {
		tint = s.RGBA(255, 255, 255, opacity)
	}
	p.ImageRegion(result.Bitmap(), ui.Rect{}, ui.Rect{X: st.px(area.X), Y: st.px(area.Y), W: st.px(float64(w) / k), H: st.px(float64(h) / k)}, ui.ImageOptions{Tint: tint})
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

// layerCanvas returns the offscreen canvas for one stage of e's blur, kept
// between frames so a repaint does not allocate textures.
func (st *drawState) layerCanvas(e *ble.Expanded, stage, w, h int) *ui.Canvas {
	st.whole = true
	if st.images == nil {
		return ui.NewCanvas(w, h)
	}
	return st.images.layer(layerKey{e.Node, stage}, w, h)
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
	for _, child := range e.Children {
		if cb, ok := st.laidBounds(child); ok {
			b = b.Union(cb)
		}
	}
	if x := st.d.NodeTransform(e, box, st.themeAt(e)); !x.Identity() {
		b = x.Matrix().MapRect(b)
	}
	return b.Inflate(3 * st.layerBlurSigma(e, t)), true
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
	for _, m := range st.effectMaps(e.Node, t) {
		if ble.EffectKind(m) != ble.EffectDropShadow {
			continue
		}
		var ox, oy float64
		if o, ok := m["offset"].(map[string]any); ok {
			ox, oy = st.effectNum(o["x"], t), st.effectNum(o["y"], t)
		}
		reach = max(reach, math.Abs(ox)+math.Abs(oy)+st.effectNum(m["blur"], t)+max(st.effectNum(m["spread"], t), 0))
	}
	return reach
}
