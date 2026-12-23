package render

// text_fill.go paints text whose fills are not a single colour: the
// fills are painted over the text's box on one offscreen layer, the glyphs
// on another, and a shader keeps the fills where the glyphs are.

import (
	"blueline/internal/ble"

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
	area := box.Union(ble.Rect{X: pl.x, Y: pl.y, W: pl.w, H: pl.h}).Inflate(float64(s.Resolve(span.Style).FontSize()) * 0.3)
	area = area.Intersect(st.visibleUnits(p))
	if area.Empty() {
		return
	}
	w, h, k := layerSize(area, st.zoom*float64(p.Scale()))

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
