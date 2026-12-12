package editor

// find_canvas.go: where find's matches are on the canvas, the panning that
// shows one, and their highlights.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"math"
	"slices"

	"github.com/auron-labs/mygo/ui"
)

// tintAlpha is the strength of the highlight of a match other than the one
// shown, which is solid.
const tintAlpha = 0.35

// matchRects are where match i is drawn, in its layer's layout frame.
func (cv *canvas) matchRects(i int) []ble.Rect {
	m := cv.find.matches[i]
	if m.text.rects == nil {
		box, ok := cv.layout().Boxes[m.layer]
		if !ok {
			return nil
		}
		m.text.rects = render.TextRects(cv.Doc, m.layer, box, m.text.ranges)
	}
	return m.text.rects[m.nth]
}

// screenBounds is the box, in the view, around a rect of e's layout frame as
// e is drawn.
func (cv *canvas) screenBounds(e *ble.Expanded, r ble.Rect) ble.Rect {
	quad := cv.xchainOf(e).quad(r)
	lo, hi := cv.toScreen(quad[0]), cv.toScreen(quad[0])
	for _, corner := range quad[1:] {
		p := cv.toScreen(corner)
		lo, hi = P{min(lo.X, p.X), min(lo.Y, p.Y)}, P{max(hi.X, p.X), max(hi.Y, p.Y)}
	}
	return ble.Rect{X: lo.X, Y: lo.Y, W: hi.X - lo.X, H: hi.Y - lo.Y}
}

// firstMatchInView is the first match whose layer is in the view, or the
// first of all.
func (cv *canvas) firstMatchInView(matches []findMatch) int {
	view := ble.Rect{W: cv.viewW, H: cv.viewH}
	return max(0, slices.IndexFunc(matches, func(m findMatch) bool {
		box, ok := cv.layout().Boxes[m.layer]
		return ok && overlaps(cv.screenBounds(m.layer, box), view)
	}))
}

// showMatch makes match i the one shown and pans to it if need be.
func (cv *canvas) showMatch(i int) {
	matches := cv.findMatches()
	if i < 0 || i >= len(matches) {
		return
	}
	cv.find.current = i
	layer := matches[i].layer
	var target ble.Rect
	for n, r := range cv.matchRects(i) {
		b := cv.screenBounds(layer, r)
		if n > 0 {
			b = target.Union(b)
		}
		target = b
	}
	if target == (ble.Rect{}) || cv.viewW <= 0 || cv.viewH <= 0 {
		return
	}
	dx, dy := revealPan(target, ble.Rect{W: cv.viewW, H: cv.viewH}, cv.findCover())
	cv.panX += dx
	cv.panY += dy
}

// findCover is the part of the view the find bar and its list are over.
func (cv *canvas) findCover() ble.Rect {
	width := math.Min(findWidth, cv.viewW-2*findInset) + findInset
	height := float64(findInset + findBarHeight)
	if cv.find.listed && len(cv.find.matches) > 0 {
		height += float64(findListHeight(cv.findRows()) + findFooterHeight)
	}
	return ble.Rect{X: cv.viewW - width, Y: 0, W: width, H: math.Min(height, cv.viewH)}
}

func overlaps(a, b ble.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// revealPan is how far to move the content so that target shows in view clear
// of covered, which lies along the view's top right: nothing when it already
// does, else what centres it in the room there is.
func revealPan(target, view, covered ble.Rect) (dx, dy float64) {
	within := target.X >= view.X && target.Y >= view.Y && target.X+target.W <= view.X+view.W && target.Y+target.H <= view.Y+view.H
	if within && !overlaps(target, covered) {
		return 0, 0
	}
	x, y := view.X+view.W/2, view.Y+view.H/2
	// A cover reaching down past the middle leaves the room beside it.
	if covered.Y+covered.H > y-target.H/2 && covered.X-view.X >= target.W {
		x = (view.X + covered.X) / 2
	}
	return x - (target.X + target.W/2), y - (target.Y + target.H/2)
}

// drawFindMatches highlights the matches in view: each tinted, the one shown
// solid under its text.
func (cv *canvas) drawFindMatches(p *ui.Painter, view ui.Rect) {
	matches := cv.findMatches()
	if len(matches) == 0 {
		return
	}
	color := appPalette().warning
	inView := ble.Rect{W: float64(view.W), H: float64(view.H)}
	laid := cv.layout()
	// A layer's matches follow one another: what they share is found once.
	var layer *ble.Expanded
	var shown bool
	var chain xchain
	var clip ui.Rect
	for i, m := range matches {
		if m.layer != layer {
			layer = m.layer
			box, ok := laid.Boxes[layer]
			if shown = ok && overlaps(cv.screenBounds(layer, box), inView); shown {
				if chain = cv.xchainOf(layer); chain.identity() {
					clip = cv.clipRect(layer, view)
				}
			}
		}
		if !shown {
			continue
		}
		current := i == cv.find.current
		for _, r := range cv.matchRects(i) {
			if !chain.identity() {
				// Turned text keeps its ink: it cannot be drawn again in place.
				alpha := float32(tintAlpha)
				if current {
					alpha = 2 * tintAlpha
				}
				var path ui.Path
				for n, corner := range chain.quad(r) {
					at := cv.toScreen(corner)
					if n == 0 {
						path.MoveTo(float32(at.X), float32(at.Y))
						continue
					}
					path.LineTo(float32(at.X), float32(at.Y))
				}
				p.FillPath(path.Close(), color.Alpha(alpha))
				continue
			}
			mark := cv.scrRect(r)
			// A point either side lets the letters breathe.
			x0, y0 := max(mark.X, clip.X)-1, max(mark.Y, clip.Y)
			x1, y1 := min(mark.X+mark.W, clip.X+clip.W)+1, min(mark.Y+mark.H, clip.Y+clip.H)
			mark = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
			if mark.W <= 2 || mark.H <= 0 {
				continue
			}
			if !current {
				p.Fill(mark, color.Alpha(tintAlpha), 2)
				continue
			}
			p.Clip(mark, 2, func() {
				p.Fill(mark, color, 0)
				cv.drawLayer(p, m.layer)
			})
		}
	}
}

// clipRect is view less what the frames holding e clip away.
func (cv *canvas) clipRect(e *ble.Expanded, view ui.Rect) ui.Rect {
	x0, y0, x1, y1 := view.X, view.Y, view.X+view.W, view.Y+view.H
	for parent := e.Parent; parent != nil; parent = parent.Parent {
		clips, _ := cv.Doc.EvalBool(parent.Node, "clip", cv.Doc.ThemeAt(parent))
		box, ok := cv.layout().Boxes[parent]
		if !clips || !ok {
			continue
		}
		c := cv.scrRect(box)
		x0, y0, x1, y1 = max(x0, c.X), max(y0, c.Y), min(x1, c.X+c.W), min(y1, c.Y+c.H)
	}
	return ui.Rect{X: x0, Y: y0, W: max(0, x1-x0), H: max(0, y1-y0)}
}

// drawLayer paints one layer as the scene has it.
func (cv *canvas) drawLayer(p *ui.Painter, e *ble.Expanded) {
	// The scene is placed on whole pixels.
	scale := float64(p.Scale())
	x, y := float32(math.Round(cv.panX*scale)/scale), float32(math.Round(cv.panY*scale)/scale)
	p.Transform(ui.Translation(x, y).Around(0, 0), func() {
		render.DrawCached(cv.Doc, p, cv.layout().Boxes, []*ble.Expanded{e}, render.Measurer{Painter: p}, cv.Images(), cv.zoom, nil, true, nil)
	})
}
