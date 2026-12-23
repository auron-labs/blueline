package editor

import (
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// panelSize bounds one resizable side panel, in DIPs.
type panelSize struct {
	def, min, max float32
}

var (
	sidebarSize   = panelSize{def: 352, min: 240, max: 560}
	inspectorSize = panelSize{def: 384, min: 280, max: 560}
)

// minCanvasWidth is the room the canvas keeps while a panel is dragged wider.
const minCanvasWidth = 320

// narrowCanvasWidth is the room the canvas keeps in a window too narrow for
// the panels' widths, which give way down to their least.
const narrowCanvasWidth = 240

// panelHandleWidth is the grab area over a panel's inner edge.
const panelHandleWidth = 6

// width returns the stored width, or the default when none is stored,
// kept within the panel's bounds.
func (s panelSize) width(stored float32) float32 {
	if stored <= 0 {
		return s.def
	}
	return min(max(stored, s.min), s.max)
}

// resizeHandle lets the person drag a panel's inner edge to change its width,
// and double-click it to restore the default. It goes inside the panel;
// right is the panel's right edge, which is the inner edge of the left
// sidebar. It stores the new width in *stored, and saves it in prefs when the drag ends.
// canvasWidth, when given, keeps the canvas its least width.
func resizeHandle(prefs *prefs, key, label string, size panelSize, stored *float32, right bool, canvasWidth *float32) {
	p := palette
	edge := style.Left(0)
	if right {
		edge = style.Right(0)
	}
	var startX, startWidth float32
	ui.Box().Key(key).Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Width(panelHandleWidth), edge, style.Cursor(style.CursorResizeEW), style.ZIndex(1),
		style.Hover(style.Background(p.accent)), style.Pressed(style.Background(p.accent))).Label(label).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Clicks == 2 {
					*stored = size.def
					prefs.save()
					changed()
					return
				}
				startX, startWidth = ev.Window.X, size.width(*stored)
			case ui.PointerMove:
				dx := ev.Window.X - startX
				if !right {
					dx = -dx
				}
				limit := size.max
				if canvasWidth != nil && *canvasWidth > 0 {
					limit = min(limit, startWidth+max(*canvasWidth-minCanvasWidth, 0))
				}
				*stored = min(max(startWidth+dx, size.min), max(limit, size.min))
				changed()
			case ui.PointerRelease, ui.PointerCancel:
				prefs.save()
			}
		})
}
