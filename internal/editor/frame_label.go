package editor

import (
	"blueline/internal/render"
	"strings"

	"github.com/egoist/mygo/ui"
)

// frameLabelMinWidth keeps a label readable over a board too small to hold it.
const frameLabelMinWidth = 48

// drawFrameLabel paints a board's name on one line above it, in color, ending
// in an ellipsis where it would run past the board's on-screen width.
func drawFrameLabel(p *ui.Painter, x, y, boardW float32, name string, color ui.Color) {
	span := ui.Span{Size: 11, Font: "Inter", Color: color}
	width := max(boardW, frameLabelMinWidth)
	span.Text = ellipsize(name, width, func(s string) float32 {
		span.Text = s
		var w float32
		render.OnSpanMetrics(p, span, func() { w, _ = p.MeasureText(0, span) })
		return w
	})
	render.RichText(p, x, y, width+1, span)
}

// ellipsize shortens text so that measure(result) fits within width, cutting
// at a rune boundary and appending an ellipsis. Text that already fits, and
// text of which not even the ellipsis fits, are returned as they are or
// reduced to the ellipsis alone.
func ellipsize(text string, width float32, measure func(string) float32) string {
	text = strings.Join(strings.Fields(text), " ")
	if measure(text) <= width {
		return text
	}
	runes := []rune(text)
	lo, hi := 0, len(runes) // longest prefix length that fits
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if measure(strings.TrimRight(string(runes[:mid]), " ")+"…") <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return strings.TrimRight(string(runes[:lo]), " ") + "…"
}
