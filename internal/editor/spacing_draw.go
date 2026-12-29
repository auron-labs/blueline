package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"slices"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

var (
	spacingPink = style.RGB(240, 80, 120)
	measureRed  = style.RGB(242, 72, 34)
)

// trackHover records the pointer and Alt state, and reports whether the
// canvas needs redrawing for the hover measurements.
func (cv *canvas) trackHover(pt ble.Point, alt bool) bool {
	changed := alt != cv.altHeld || (alt && pt != cv.hoverPt)
	cv.hoverPt, cv.altHeld = pt, alt
	return cv.updateHover() || changed
}

// updateHover recomputes what a click at the pointer would select and the
// cursor over it, and reports whether either changed.
func (cv *canvas) updateHover() bool {
	hover, hoverCopy, cursor := cv.hoverTarget()
	sig := cv.spacingSignature()
	pointed := cv.pointedScreen()
	changed := hover != cv.hover || hoverCopy != cv.hoverCopy || cursor != cv.cursor || sig != cv.spacingSig || pointed != cv.pointed
	cv.hover, cv.hoverCopy, cv.cursor, cv.spacingSig, cv.pointed = hover, hoverCopy, cursor, sig, pointed
	return changed
}

var handleCursors = [8]style.CursorShape{
	style.CursorResizeNWSE, style.CursorResizeNS, style.CursorResizeNESW, style.CursorResizeEW,
	style.CursorResizeNWSE, style.CursorResizeNS, style.CursorResizeNESW, style.CursorResizeEW,
}

func (cv *canvas) hoverTarget() (path, breakpoint string, cursor style.CursorShape) {
	if cv.drag != nil {
		return "", "", cv.cursor // a gesture keeps the cursor it started with
	}
	if cv.present.active() && !cv.pointerOff {
		if _, ok := cv.presentLinkAt(cv.hoverPt); ok {
			return "", "", style.CursorPointer
		}
		return "", "", style.CursorDefault
	}
	if cv.textEdit.active() || cv.pathEdit.active() || cv.pointerOff {
		return "", "", style.CursorDefault
	}
	if cv.zoomDown {
		return "", "", style.CursorCrosshair
	}
	if cv.spaceDown || cv.Tool == session.ToolHand {
		return "", "", style.CursorGrab
	}
	if cv.Tool != session.ToolSelect && cv.Tool != session.ToolScale {
		return "", "", style.CursorCrosshair
	}
	if _, _, ok := cv.switcherAt(cv.hoverPt); ok {
		return "", "", style.CursorPointer
	}
	switch h := cv.handleAt(cv.hoverPt); {
	case h >= 8:
		return "", "", style.CursorGrab
	case h >= 0:
		return "", "", handleCursors[h]
	}
	if h, ok := cv.spacingHandleAt(cv.hoverPt); ok {
		return "", "", h.cursor()
	}
	if cv.Tool == session.ToolSelect && cv.Enter == "" && cv.titleAt(cv.hoverPt) != nil {
		return "", "", style.CursorDefault
	}
	dp := cv.toDoc(cv.hoverPt)
	e := cv.hit(dp)
	if cv.deepHeld {
		e = cv.hitRaw(dp)
	}
	// A selected layer still shows as hovered in a copy it is not selected in.
	if e == nil || slices.Contains(cv.Sel, e.Path()) && !cv.layout().Beside(e) {
		return "", "", style.CursorDefault
	}
	return e.Path(), e.CopyBreakpoint(), style.CursorDefault
}

// hoverMeasureTarget is the layer under the pointer when Alt measurements
// apply: something is selected, and the pointer is over a layer outside it.
func (cv *canvas) hoverMeasureTarget() (sel, target ble.Rect, ok bool) {
	if !cv.altHeld || cv.Tool != session.ToolSelect || cv.textEdit.active() || cv.pathEdit.active() {
		return
	}
	sel, ok = cv.SelBox()
	if !ok {
		return
	}
	e := cv.hit(cv.toDoc(cv.hoverPt))
	// Distances are measured within one copy of a screen.
	if e == nil || cv.layout().Beside(e) {
		return ble.Rect{}, ble.Rect{}, false
	}
	if slices.ContainsFunc(cv.Sel, func(id string) bool { return within(e, id) }) {
		return ble.Rect{}, ble.Rect{}, false
	}
	target, ok = cv.layout().Boxes.Get(e)
	return sel, target, ok
}

// drawHoverDistances draws the Alt-hover measurements and outlines the
// hovered layer.
func (a *editorApp) drawHoverDistances(p *ui.Painter) {
	s := a.cv
	sel, target, ok := s.hoverMeasureTarget()
	if !ok {
		return
	}
	p.Border(s.scrRect(target), measureRed, 1, 0)
	for _, mk := range hoverDistances(sel, target) {
		s.drawSpacingMark(p, mk, measureRed)
	}
}

func (cv *canvas) drawSpacingMark(p *ui.Painter, mk spacingMark, col style.Color) {
	from, to, at := float32(mk.From*cv.zoom), float32(mk.To*cv.zoom), float32(mk.At*cv.zoom)
	var x0, y0, x1, y1, cx, cy float32
	if mk.Horizontal {
		x0, x1, y0, y1 = from+float32(cv.panX), to+float32(cv.panX), at+float32(cv.panY), at+float32(cv.panY)
		p.Line(x0, y0-4, x0, y0+4, 1, col)
		p.Line(x1, y1-4, x1, y1+4, 1, col)
	} else {
		x0, x1, y0, y1 = at+float32(cv.panX), at+float32(cv.panX), from+float32(cv.panY), to+float32(cv.panY)
		p.Line(x0-4, y0, x0+4, y0, 1, col)
		p.Line(x1-4, y1, x1+4, y1, 1, col)
	}
	p.Line(x0, y0, x1, y1, 1, col)
	cx, cy = (x0+x1)/2, (y0+y1)/2
	drawMeasurePill(p, mk.Value(), col, func(w float32) ui.Rect {
		if mk.Horizontal {
			return ui.Rect{X: cx - w/2, Y: cy - 20, W: w, H: 16}
		}
		return ui.Rect{X: cx + 4, Y: cy - 8, W: w, H: 16}
	})
}

// drawMeasurePill labels a distance in a pill of col that place positions,
// given the width the label needs.
func drawMeasurePill(p *ui.Painter, value float64, col style.Color, place func(w float32) ui.Rect) {
	label := formatNumber(value)
	pill := place(float32(len(label))*6.5 + 10)
	p.Fill(pill, col, 8)
	p.Text(p.ShapeText(label, style.FontSize(11), 0), pill.X+5, pill.Y+3, style.RGB(255, 255, 255))
}
