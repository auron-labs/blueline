package editor

// find_canvas.go: where find's matches are on the canvas, the panning that
// shows one, and their highlights.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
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
		box, ok := cv.layout().Boxes.Get(m.layer)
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
	quad := drawnQuad(cv.chainOf(e), r)
	for i, corner := range quad {
		quad[i] = cv.toScreen(corner)
	}
	return ble.BoundsOf(quad[:]...)
}

// firstMatchInView is the first match whose layer is in the view, or the
// first of all.
func (cv *canvas) firstMatchInView(matches []findMatch) int {
	view := ble.Rect{W: cv.viewW, H: cv.viewH}
	return max(0, slices.IndexFunc(matches, func(m findMatch) bool {
		box, ok := cv.layout().Boxes.Get(m.layer)
		return ok && cv.screenBounds(m.layer, box).Intersects(view)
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
	var bounds []ble.Rect
	for _, r := range cv.matchRects(i) {
		bounds = append(bounds, cv.screenBounds(layer, r))
	}
	target, ok := ble.UnionAll(bounds...)
	if !ok || target == (ble.Rect{}) || cv.viewW <= 0 || cv.viewH <= 0 {
		return
	}
	dx, dy := revealPan(target, ble.Rect{W: cv.viewW, H: cv.viewH}, cv.findCover())
	cv.panX += dx
	cv.panY += dy
}

// findCover is the part of the view the find bar and its list are over.
func (cv *canvas) findCover() ble.Rect {
	width := min(findWidth, cv.viewW-2*findInset) + findInset
	height := float64(findInset + findBarHeight)
	if cv.find.listed && len(cv.find.matches) > 0 {
		height += float64(findListHeight(cv.findRows()) + findFooterHeight)
	}
	return ble.Rect{X: cv.viewW - width, Y: 0, W: width, H: min(height, cv.viewH)}
}

// revealPan is how far to move the content so that target shows in view clear
// of covered, which lies along the view's top right: nothing when it already
// does, else what centres it in the room there is.
func revealPan(target, view, covered ble.Rect) (dx, dy float64) {
	corners := target.Corners()
	if view.Contains(corners[0]) && view.Contains(corners[2]) && !target.Intersects(covered) {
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
	color := palette.warning
	inView := ble.Rect{W: float64(view.W), H: float64(view.H)}
	laid := cv.layout()
	// A layer's matches follow one another: what they share is found once.
	var layer *ble.Expanded
	var shown bool
	var chain ble.Chain
	var clip ui.Rect
	for i, m := range matches {
		if m.layer != layer {
			layer = m.layer
			box, ok := laid.Boxes.Get(layer)
			if shown = ok && cv.screenBounds(layer, box).Intersects(inView); shown {
				if chain = cv.chainOf(layer); chain.Identity() {
					clip = cv.clipRect(layer, view)
				}
			}
		}
		if !shown {
			continue
		}
		current := i == cv.find.current
		for _, r := range cv.matchRects(i) {
			if !chain.Identity() {
				// Turned text keeps its ink: it cannot be drawn again in place.
				alpha := float32(tintAlpha)
				if current {
					alpha = 2 * tintAlpha
				}
				var path ui.Path
				for n, corner := range drawnQuad(chain, r) {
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
			mark := cv.scrRect(r).Intersect(clip)
			if mark.Empty() {
				continue
			}
			// A point either side lets the letters breathe.
			mark.X, mark.W = mark.X-1, mark.W+2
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

// clipRect is view less what the frames holding e clip away and what masks
// around it hide.
func (cv *canvas) clipRect(e *ble.Expanded, view ui.Rect) ui.Rect {
	for layer := e; layer != nil; layer = layer.Parent {
		mask := cv.Doc.MaskOf(layer)
		if mask == nil {
			continue
		}
		if box, ok := render.MaskBounds(cv.Doc, cv.layout().Boxes, mask); ok {
			view = view.Intersect(cv.scrRect(box))
		}
	}
	for parent := e.Parent; parent != nil; parent = parent.Parent {
		clips, _ := cv.Doc.EvalBool(parent.Node, "clip", cv.Doc.ThemeAt(parent))
		if box, ok := cv.layout().Boxes.Get(parent); clips && ok {
			view = view.Intersect(cv.scrRect(box))
		}
	}
	return view
}

// drawLayer paints one layer as the scene has it.
func (cv *canvas) drawLayer(p *ui.Painter, e *ble.Expanded) {
	scale := p.Scale()
	x, y := float32(scenePixel(cv.panX, scale))/scale, float32(scenePixel(cv.panY, scale))/scale
	p.Transform(ui.Translation(x, y).Around(0, 0), func() {
		render.DrawCached(cv.Doc, p, cv.layout().Boxes, []*ble.Expanded{e}, render.Measurer{Painter: p}, cv.Images(), cv.zoom, nil, true, nil)
	})
}
