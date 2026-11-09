package editor

// render_text_fill.go paints text whose fills are not a single colour: the
// fills are painted over the text's box on one offscreen layer, the glyphs
// on another, and a shader keeps the fills where the glyphs are.

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"penpoc/internal/pen"
)

// Stages of a node's text layers, apart from the stages of its blur.
const (
	textFillStage = 3 + iota
	textMaskStage
	textResultStage
)

var glyphMaskPass = shader.MustCompile(`package main

func Fragment(dst vec4, pos vec2) vec4 {
	return image0At(dst.xy) * image1At(dst.xy).a
}
`)

// paintedText paints e's fills through the glyphs of span placed at pl. The
// layers are rendered at the pixel density they are shown at, so the glyph
// edges stay crisp at any zoom and export scale.
func (st *drawState) paintedText(p *ui.Painter, e *pen.Expanded, box pen.Rect, t pen.Theme, opacity float32, span ui.Span, pl textPlacement) {
	// Fills fill the box; glyphs can run past it, and italics past their lines.
	area := inflate(unionRect(box, pen.Rect{X: pl.x, Y: pl.y, W: pl.w, H: pl.h}), float64(span.Size)*0.3)
	vis := p.Visible()
	if kk := float64(st.px(1)); kk != 1 {
		vis = ui.Rect{X: float32(float64(vis.X) / kk), Y: float32(float64(vis.Y) / kk), W: float32(float64(vis.W) / kk), H: float32(float64(vis.H) / kk)}
	}
	area = intersect(area, pen.Rect{X: float64(vis.X), Y: float64(vis.Y), W: float64(vis.W), H: float64(vis.H)})
	if area.W <= 0 || area.H <= 0 {
		return
	}
	k := st.zoom * float64(p.Scale()) // layer pixels per document unit
	k = min(k, maxLayerSide/area.W, maxLayerSide/area.H)
	w, h := max(1, int(math.Ceil(area.W*k))), max(1, int(math.Ceil(area.H*k)))

	nested := *st
	nested.zoom, nested.baked = k, true
	nested.visible = nil
	shift := ui.Translation(-float32(area.X*k), -float32(area.Y*k))
	fills := st.layerCanvas(e, textFillStage, w, h)
	mask := st.layerCanvas(e, textMaskStage, w, h)
	result := st.layerCanvas(e, textResultStage, w, h)

	fills.Draw(p, func(cp *ui.Painter) {
		cp.Transform(shift, 0, 0, func() {
			r := boxRect(nested.scaleBox(box))
			for _, f := range pen.FillList(e.Node.Props["fill"]) {
				nested.fill(cp, e, r, nil, 0, f, t, opacity)
			}
		})
	})
	ink := span
	ink.Color = ui.RGB(255, 255, 255)
	mask.Draw(p, func(cp *ui.Painter) {
		cp.Transform(shift, 0, 0, func() { nested.drawSpan(cp, ink, pl) })
	})
	result.Draw(p, func(cp *ui.Painter) {
		glyphMaskPass.Draw(cp, ui.Rect{W: float32(w), H: float32(h)}, shader.Options{Images: [4]*ui.Bitmap{fills.Bitmap(), mask.Bitmap()}})
	})
	p.ImageRegion(result.Bitmap(), ui.Rect{}, ui.Rect{X: st.px(area.X), Y: st.px(area.Y), W: st.px(float64(w) / k), H: st.px(float64(h) / k)}, ui.ImageOptions{})
}

func unionRect(a, b pen.Rect) pen.Rect {
	x, y := min(a.X, b.X), min(a.Y, b.Y)
	return pen.Rect{X: x, Y: y, W: max(a.X+a.W, b.X+b.W) - x, H: max(a.Y+a.H, b.Y+b.H) - y}
}
