package render

// text_fill.go paints text whose fills are not a single colour: the
// fills are painted over the text's box on one offscreen layer, the glyphs
// on another, and a shader keeps the fills where the glyphs are.

import (
	"blueline/internal/ble"
	"math"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/shader"
)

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
func (st *drawState) paintedText(p *ui.Painter, e *ble.Expanded, box ble.Rect, t ble.Theme, opacity float32, span ui.Span, pl textPlacement) {
	// Fills fill the box; glyphs can run past it, and italics past their lines.
	area := inflate(box.Union(ble.Rect{X: pl.x, Y: pl.y, W: pl.w, H: pl.h}), float64(s.Resolve(span.Style).FontSize())*0.3)
	vis := p.Visible()
	if kk := float64(st.px(1)); kk != 1 {
		vis = ui.Rect{X: float32(float64(vis.X) / kk), Y: float32(float64(vis.Y) / kk), W: float32(float64(vis.W) / kk), H: float32(float64(vis.H) / kk)}
	}
	area = intersect(area, ble.Rect{X: float64(vis.X), Y: float64(vis.Y), W: float64(vis.W), H: float64(vis.H)})
	if area.W <= 0 || area.H <= 0 {
		return
	}
	k := st.zoom * float64(p.Scale())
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
		cp.Transform(shift.Around(0, 0), func() {
			r := boxRect(nested.scaleBox(box))
			var buf [4]ble.Paint
			nested.paintFills(cp, e, r, nil, 0, ble.ResolvePaints(buf[:0], nested.d, e.Node.Value("fill"), t), t, opacity)
		})
	})
	ink := span
	ink.Style = s.Of(span.Style, s.TextColor(s.RGB(255, 255, 255)))
	mask.Draw(p, func(cp *ui.Painter) {
		cp.Transform(shift.Around(0, 0), func() { nested.drawSpan(cp, ink, pl) })
	})
	result.Draw(p, func(cp *ui.Painter) {
		glyphMaskPass.Draw(cp, ui.Rect{W: float32(w), H: float32(h)}, shader.Options{Images: [4]*ui.Bitmap{fills.Bitmap(), mask.Bitmap()}})
	})
	p.ImageRegion(result.Bitmap(), ui.Rect{}, ui.Rect{X: st.px(area.X), Y: st.px(area.Y), W: st.px(float64(w) / k), H: st.px(float64(h) / k)}, ui.ImageOptions{})
}
