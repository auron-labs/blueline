package editor

import (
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
// sidebar. It stores the new width in *stored and reports whether it changed.
func (a *editorApp) resizeHandle(c *ui.Context, key, label string, size panelSize, stored *float32, right bool) bool {
	p := appPalette(c)
	h := ui.Box(c.Key(key)).Absolute().Top(0).Bottom(0).Width(panelHandleWidth).Cursor(ui.CursorResizeEW).Label(label).ZIndex(1)
	if right {
		h.Right(0)
	} else {
		h.Left(0)
	}
	dx, _, held := h.Dragged()
	if h.Hovered() || held {
		h.Background(p.accent)
	}
	width := size.width(*stored)
	next := width
	switch {
	case h.DoubleClicked():
		next = size.def
	case dx != 0:
		if !right {
			dx = -dx
		}
		limit := size.max
		if a.canvasWidth > 0 {
			limit = min(limit, width+max(a.canvasWidth-minCanvasWidth, 0))
		}
		next = min(max(width+dx, size.min), max(limit, size.min))
	}
	if next == *stored || (*stored <= 0 && next == size.def) {
		return false
	}
	*stored = next
	return true
}
