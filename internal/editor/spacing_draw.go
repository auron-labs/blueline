package editor

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

var (
	spacingPink = ui.RGB(240, 80, 120)
	measureRed  = ui.RGB(242, 72, 34)
)

// trackHover records the pointer and Alt state, and reports whether the
// canvas needs redrawing for the hover measurements.
func (s *session) trackHover(pt P, alt bool) bool {
	changed := alt != s.altHeld || (alt && pt != s.hoverPt)
	s.hoverPt, s.altHeld = pt, alt
	return s.updateHover() || changed
}

// updateHover recomputes what a click at the pointer would select and the
// cursor over it, and reports whether either changed.
func (s *session) updateHover() bool {
	hover, cursor := s.hoverTarget()
	sig := s.spacingSignature()
	changed := hover != s.hover || cursor != s.cursor || sig != s.spacingSig
	s.hover, s.cursor, s.spacingSig = hover, cursor, sig
	return changed
}

// handleCursors are the resize cursors of the eight handles, in handlePoints order.
var handleCursors = [8]ui.Cursor{
	ui.CursorResizeNWSE, ui.CursorResizeNS, ui.CursorResizeNESW, ui.CursorResizeEW,
	ui.CursorResizeNWSE, ui.CursorResizeNS, ui.CursorResizeNESW, ui.CursorResizeEW,
}

func (s *session) hoverTarget() (string, ui.Cursor) {
	if s.drag != nil {
		return "", s.cursor // a gesture keeps the cursor it started with
	}
	if s.textEdit != "" || s.pathEdit != "" || s.presenting() || s.pointerOff {
		return "", ui.CursorDefault
	}
	if s.zoomDown {
		return "", ui.CursorCrosshair
	}
	if s.spaceDown || s.tool == toolHand {
		return "", ui.CursorGrab
	}
	if s.tool != toolSelect && s.tool != toolScale {
		return "", ui.CursorCrosshair
	}
	switch h := s.handleAt(s.hoverPt); {
	case h >= 8:
		return "", ui.CursorGrab
	case h >= 0:
		return "", handleCursors[h]
	}
	if h, ok := s.spacingHandleAt(s.hoverPt); ok {
		return "", h.cursor()
	}
	dp := s.toDoc(s.hoverPt)
	e := s.hit(dp)
	if s.deepHeld {
		e = s.hitRaw(dp)
	}
	if e == nil || slices.Contains(s.sel, s.pathOf(e)) {
		return "", ui.CursorDefault
	}
	return s.pathOf(e), ui.CursorDefault
}

// hoverMeasureTarget is the layer under the pointer when Alt measurements
// apply: something is selected, and the pointer is over a layer outside it.
func (s *session) hoverMeasureTarget() (sel, target pen.Rect, ok bool) {
	if !s.altHeld || s.tool != toolSelect || s.textEdit != "" || s.pathEdit != "" {
		return
	}
	sel, ok = s.selBox()
	if !ok {
		return
	}
	e := s.hit(s.toDoc(s.hoverPt))
	if e == nil {
		return pen.Rect{}, pen.Rect{}, false
	}
	for cur := e; cur != nil; cur = cur.Parent {
		if slices.Contains(s.sel, s.pathOf(cur)) {
			return pen.Rect{}, pen.Rect{}, false
		}
	}
	target, ok = s.boxes[e]
	return sel, target, ok
}

// drawHoverDistances draws the Alt-hover measurements and outlines the
// hovered layer.
func (a *editorApp) drawHoverDistances(p *ui.Painter) {
	s := a.sess
	sel, target, ok := s.hoverMeasureTarget()
	if !ok {
		return
	}
	p.Stroke(s.scrRect(target), measureRed, 0, 1)
	for _, mk := range hoverDistances(sel, target) {
		s.drawSpacingMark(p, mk, measureRed)
	}
}

// drawSpacingMark draws a gap as a capped line with its value in a pill.
func (s *session) drawSpacingMark(p *ui.Painter, mk spacingMark, col ui.Color) {
	from, to, at := float32(mk.From*s.zoom), float32(mk.To*s.zoom), float32(mk.At*s.zoom)
	var x0, y0, x1, y1, cx, cy float32
	if mk.Horizontal {
		x0, x1, y0, y1 = from+float32(s.panX), to+float32(s.panX), at+float32(s.panY), at+float32(s.panY)
		p.Line(x0, y0-4, x0, y0+4, 1, col)
		p.Line(x1, y1-4, x1, y1+4, 1, col)
	} else {
		x0, x1, y0, y1 = at+float32(s.panX), at+float32(s.panX), from+float32(s.panY), to+float32(s.panY)
		p.Line(x0-4, y0, x0+4, y0, 1, col)
		p.Line(x1-4, y1, x1+4, y1, 1, col)
	}
	p.Line(x0, y0, x1, y1, 1, col)
	cx, cy = (x0+x1)/2, (y0+y1)/2
	label := formatDistance(mk.Value())
	w := float32(len(label))*6.5 + 10
	pill := ui.Rect{X: cx - w/2, Y: cy - 8, W: w, H: 16}
	if mk.Horizontal {
		pill.Y -= 12
	} else {
		pill.X += w/2 + 4
	}
	p.Fill(pill, col, 8)
	p.Text(pill.X+5, pill.Y+3, label, 11, ui.RGB(255, 255, 255))
}
