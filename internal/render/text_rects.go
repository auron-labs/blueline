package render

// text_rects.go: where parts of a text layer's content are drawn.

import (
	"blueline/internal/ble"
	"strings"
	"unicode/utf8"

	"github.com/auron-labs/mygo/ui"
)

// TextRects returns, for each [start, end) range of runes of the content of the
// text layer e laid out in box, the rects it is drawn in, one for each line it
// is on, in the layer's layout frame and document units.
func TextRects(d *ble.Document, e *ble.Expanded, box ble.Rect, ranges [][2]int) [][]ble.Rect {
	st := &drawState{d: d}
	s := st.style(e)
	st.textStyle(e, s)
	pl := st.placeText(e.Node, box, s.theme, s.span)

	// A piece is text shaped on its own: the whole content, or one of its
	// lines when the layer sets a line height.
	type piece struct {
		span         ui.Span
		wrap         float32
		start, count int
		y            float64
	}
	pieces := []piece{{span: s.span, wrap: pl.wrap, count: utf8.RuneCountInString(s.content), y: pl.y}}
	if pl.lines != nil {
		pieces = pieces[:0]
		at := 0
		for _, line := range pl.lines {
			i := strings.Index(s.content[at:], line.text)
			if i < 0 {
				continue
			}
			span := s.span
			span.Text = line.text
			pieces = append(pieces, piece{span: span, start: utf8.RuneCountInString(s.content[:at+i]), count: utf8.RuneCountInString(line.text), y: pl.y + float64(line.y)})
			at += i + len(line.text)
		}
	}

	out := make([][]ble.Rect, len(ranges))
	for _, p := range pieces {
		layout := ui.ShapeRichText([]ui.Span{p.span}, p.span.Style, p.wrap)
		for i, r := range ranges {
			start, end := max(r[0]-p.start, 0), min(r[1]-p.start, p.count)
			if start >= end {
				continue
			}
			for _, part := range layout.Selection(start, end) {
				out[i] = append(out[i], ble.Rect{X: pl.x + float64(part.X), Y: p.y + float64(part.Y), W: float64(part.W), H: float64(part.H)})
			}
		}
	}
	return out
}
