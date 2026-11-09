package editor

// render_effects.go paints a node's `effect` list: drop and inner shadows,
// background blur and layer blur. Blur radii are read as Skia and Figma do,
// the radius being twice the Gaussian's standard deviation.

import (
	"math"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"penpoc/internal/pen"
)

// blurSigma is the standard deviation of the Gaussian for a blur radius.
func blurSigma(radius float64) float64 { return radius / 2 }

// effectEnabled reports whether the effect applies; an unresolvable flag counts as enabled.
func (st *drawState) effectEnabled(m map[string]any, t pen.Theme) bool {
	v, err := st.d.Eval(m["enabled"], t)
	b, ok := v.(bool)
	return err != nil || !ok || b
}

// effectNum resolves a numeric effect field, which may be bound to a variable.
func (st *drawState) effectNum(v any, t pen.Theme, def float64) float64 {
	v, err := st.d.Eval(v, t)
	if err != nil {
		return def
	}
	f, ok := pen.Number(v)
	if !ok {
		return def
	}
	return f
}

// effectMaps lists the node's effects that apply, in order.
func (st *drawState) effectMaps(n *pen.Node, t pen.Theme) []map[string]any {
	var out []map[string]any
	for _, eff := range pen.EffectList(n.Props["effect"]) {
		if m, ok := eff.(map[string]any); ok && st.effectEnabled(m, t) {
			out = append(out, m)
		}
	}
	return out
}

// effects paints the node's shadows and background blur: those that sit under
// the fill (inner false) or over it (inner true). Layer blur is applied to the
// whole node by blurredLayer.
func (st *drawState) effects(p *ui.Painter, e *pen.Expanded, r ui.Rect, t pen.Theme, opacity float32, inner bool) {
	n := e.Node
	radius, corners, _ := st.radii(n, t)
	radius = float64(st.px(radius))
	for i := range corners {
		corners[i] = float64(st.px(corners[i]))
	}
	for _, m := range st.effectMaps(n, t) {
		switch kind := pen.EffectKind(m); kind {
		case pen.EffectDropShadow, pen.EffectInnerShadow:
			if (kind == pen.EffectInnerShadow) != inner {
				continue
			}
			var ox, oy float64
			if o, ok := m["offset"].(map[string]any); ok {
				ox, oy = st.effectNum(o["x"], t, 0), st.effectNum(o["y"], t, 0)
			}
			ox, oy = float64(st.px(ox)), float64(st.px(oy))
			blur := float64(st.px(st.effectNum(m["blur"], t, 0)))
			c, ok := evalColor(st.d, firstNonNil(m["color"], "#00000040"), t)
			if !ok {
				c = ui.RGBA(0, 0, 0, 0.2510)
			}
			if inner {
				st.innerShadow(p, r, float32(radius), float32(ox), float32(oy), float32(blur), withAlpha(c, opacity))
			} else {
				p.Shadow(r, float32(radius), float32(ox), float32(oy), float32(blur), 0, withAlpha(c, opacity))
			}
		case pen.EffectBackgroundBlur:
			if !inner {
				st.backgroundBlur(p, n, r, corners, st.effectNum(m["radius"], t, 0))
			}
		case pen.EffectShader:
			if inner {
				p.StrokeDashed(r, ui.RGBA(120, 90, 240, 0.4706), float32(radius), st.px(1))
			}
		}
	}
}

// backgroundBlur blurs what is painted beneath the node inside its shape. The
// painter blurs within a rounded rectangle, so an ellipse uses the radii that
// fit it and polygons and paths use their bounding box.
func (st *drawState) backgroundBlur(p *ui.Painter, n *pen.Node, r ui.Rect, corners [4]float64, radius float64) {
	if radius <= 0 {
		return
	}
	radii := [4]float32{float32(corners[0]), float32(corners[1]), float32(corners[2]), float32(corners[3])}
	if n.Type == "ellipse" {
		h := min(r.W, r.H) / 2
		radii = [4]float32{h, h, h, h}
	}
	// The painter's blur radius is in pixels of the screen, not of the transformed document.
	glass.Blur{Radius: float32(blurSigma(radius) * st.zoom)}.PaintMaterial(p, r, radii)
}

// layerBlurSigma is the standard deviation of the node's layer blur, 0 for none.
func (st *drawState) layerBlurSigma(e *pen.Expanded, t pen.Theme) float64 {
	sigma := 0.0
	for _, m := range st.effectMaps(e.Node, t) {
		if pen.EffectKind(m) == pen.EffectLayerBlur {
			sigma += blurSigma(max(0, st.effectNum(m["radius"], t, 0)))
		}
	}
	return sigma
}

// maxPassSigma is the widest blur, in pixels, one blur pass reads. Wider
// blurs render their layer at a lower resolution, which a blur does not miss.
const maxPassSigma = 4

// maxLayerSide caps a blur layer's size in pixels.
const maxLayerSide = 4096

// blurTaps is how many pixels each side of a pixel a blur pass reads; at
// maxPassSigma it covers three standard deviations.
const blurTaps = 12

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
func (st *drawState) blurredLayer(p *ui.Painter, e *pen.Expanded, sigma float64, opacity float32) {
	bounds, ok := st.visualBounds(e)
	if !ok {
		return
	}
	// Only the visible part of the layer, and what blurs into it, is drawn.
	vis := p.Visible()
	if kk := float64(st.px(1)); kk != 1 {
		vis = ui.Rect{X: float32(float64(vis.X) / kk), Y: float32(float64(vis.Y) / kk), W: float32(float64(vis.W) / kk), H: float32(float64(vis.H) / kk)}
	}
	reach := 3 * sigma
	area := intersect(bounds, pen.Rect{X: float64(vis.X) - reach, Y: float64(vis.Y) - reach, W: float64(vis.W) + 2*reach, H: float64(vis.H) + 2*reach})
	if area.W <= 0 || area.H <= 0 {
		return
	}

	k := st.zoom * float64(p.Scale()) // layer pixels per document unit
	if px := sigma * k; px > maxPassSigma {
		k *= maxPassSigma / px
	}
	k = min(k, maxLayerSide/area.W, maxLayerSide/area.H)
	w, h := max(1, int(math.Ceil(area.W*k))), max(1, int(math.Ceil(area.H*k)))
	sigmaPx := float32(sigma * k)

	source, across, result := st.layerCanvas(e, 0, w, h), st.layerCanvas(e, 1, w, h), st.layerCanvas(e, 2, w, h)
	nested := *st
	nested.zoom, nested.baked = k, true
	// Content just outside the visible region still blurs into it.
	nested.visible = nil
	box := st.boxes[e]
	t := st.themeAt(e)
	source.Draw(p, func(cp *ui.Painter) {
		cp.Transform(ui.Translation(-float32(area.X*k), -float32(area.Y*k)), 0, 0, func() {
			nested.content(cp, e, box, t, 1)
		})
	})
	full := ui.Rect{W: float32(w), H: float32(h)}
	across.Draw(p, func(cp *ui.Painter) {
		blurPass.Draw(cp, full, shader.Options{Images: [4]*ui.Bitmap{source.Bitmap()}, Uniforms: map[string]any{"Dir": []float32{1, 0}, "Sigma": sigmaPx}})
	})
	result.Draw(p, func(cp *ui.Painter) {
		blurPass.Draw(cp, full, shader.Options{Images: [4]*ui.Bitmap{across.Bitmap()}, Uniforms: map[string]any{"Dir": []float32{0, 1}, "Sigma": sigmaPx}})
	})
	var tint ui.Color
	if opacity < 1 {
		tint = ui.RGBA(255, 255, 255, opacity)
	}
	p.ImageRegion(result.Bitmap(), ui.Rect{}, ui.Rect{X: st.px(area.X), Y: st.px(area.Y), W: st.px(float64(w) / k), H: st.px(float64(h) / k)}, ui.ImageOptions{Tint: tint})
}

// layerCanvas returns the offscreen canvas for one stage of e's blur, kept
// between frames so a repaint does not allocate textures.
func (st *drawState) layerCanvas(e *pen.Expanded, stage, w, h int) *ui.Canvas {
	if st.images == nil {
		return ui.NewCanvas(w, h)
	}
	return st.images.layer(layerKey{e.Node, stage}, w, h)
}

// visualBounds is where e paints, in its parent's frame: its box, its
// children, shadows and stroke, carried through its transform, and the reach
// of its layer blur.
func (st *drawState) visualBounds(e *pen.Expanded) (pen.Rect, bool) {
	if x, ok := st.extents[e]; ok {
		return x.bounds, x.painted
	}
	b, ok := st.computeVisualBounds(e)
	if st.extents == nil {
		st.extents = map[*pen.Expanded]extent{}
	}
	st.extents[e] = extent{b, ok}
	return b, ok
}

// extent is a memoised visualBounds result.
type extent struct {
	bounds  pen.Rect
	painted bool
}

func (st *drawState) computeVisualBounds(e *pen.Expanded) (pen.Rect, bool) {
	box, ok := st.boxes[e]
	if !ok {
		return pen.Rect{}, false
	}
	t := st.themeAt(e)
	if en, ok := st.d.EvalBool(e.Node, "enabled", t); ok && !en {
		return pen.Rect{}, false
	}
	b := inflate(box, st.overflow(e, t))
	for _, child := range e.Children {
		if cb, ok := st.visualBounds(child); ok {
			b = union(b, cb)
		}
	}
	if x := nodeXform(st.d, e, box, st.themeAt(e)); !x.identity() {
		b = quadBounds([4]P{
			x.apply(P{b.X, b.Y}), x.apply(P{b.X + b.W, b.Y}),
			x.apply(P{b.X + b.W, b.Y + b.H}), x.apply(P{b.X, b.Y + b.H}),
		})
	}
	return inflate(b, 3*st.layerBlurSigma(e, t)), true
}

// textReach bounds how far text can run past its box, which does not clip it.
// No glyph advances more than 1.5em, so that plus letter spacing per character is enough
// whether the text is one long line or wraps into one-character lines.
func (st *drawState) textReach(n *pen.Node, t pen.Theme) float64 {
	content, _ := st.d.EvalStr(n, "content", t)
	size, _ := st.d.EvalNum(n, "fontSize", t)
	if size <= 0 {
		size = 16
	}
	spacing, _ := st.d.EvalNum(n, "letterSpacing", t)
	return float64(utf8.RuneCountInString(content)) * (size*1.5 + max(spacing, 0))
}

// overflow is how far e's own shadows and stroke paint beyond its box.
func (st *drawState) overflow(e *pen.Expanded, t pen.Theme) float64 {
	reach, _ := st.d.EvalNum(e.Node, "strokeWidth", t)
	if _, perSide := e.Node.Props["strokeWidth"].(map[string]any); perSide {
		reach = strokeWidth(st.d, e.Node, t)
	}
	if e.Node.Type == "text" {
		reach = max(reach, st.textReach(e.Node, t))
	}
	for _, m := range st.effectMaps(e.Node, t) {
		if pen.EffectKind(m) != pen.EffectDropShadow {
			continue
		}
		var ox, oy float64
		if o, ok := m["offset"].(map[string]any); ok {
			ox, oy = st.effectNum(o["x"], t, 0), st.effectNum(o["y"], t, 0)
		}
		reach = max(reach, math.Abs(ox)+math.Abs(oy)+st.effectNum(m["blur"], t, 0))
	}
	return reach
}

func inflate(r pen.Rect, d float64) pen.Rect {
	return pen.Rect{X: r.X - d, Y: r.Y - d, W: r.W + 2*d, H: r.H + 2*d}
}

func intersect(a, b pen.Rect) pen.Rect {
	x0, y0 := max(a.X, b.X), max(a.Y, b.Y)
	x1, y1 := min(a.X+a.W, b.X+b.W), min(a.Y+a.H, b.Y+b.H)
	return pen.Rect{X: x0, Y: y0, W: max(0, x1-x0), H: max(0, y1-y0)}
}
