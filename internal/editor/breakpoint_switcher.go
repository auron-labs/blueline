package editor

// The switcher above a screen with breakpoints, showing which size it is
// previewed at, or that all of them are side by side. It shows while the screen
// is pointed at or holds the selection.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"cmp"
	"slices"

	"github.com/auron-labs/mygo/ui"
)

const (
	switcherHeight = 24
	// switcherRise is from the top of the switcher down to its screen, leaving
	// room for the screen's name.
	switcherRise = nameRise + switcherHeight + 4
)

// breakpointSwitcher is one screen's switcher, in screen space.
type breakpointSwitcher struct {
	screen   string
	box      ui.Rect
	segments []switcherSegment
	// reach is the switcher and the way down to its screen, where the pointer
	// still counts as pointing at the screen.
	reach ble.Rect
}

type switcherSegment struct {
	breakpoint string // "" for the desktop design
	all        bool   // every size side by side
	label      string
	width      float32 // of the label
	at         ui.Rect
	active     bool
}

// breakpointLabel is what the editor calls a breakpoint.
func breakpointLabel(b ble.Breakpoint) string {
	return cmp.Or(b.Name, textfmt.Capitalise(b.ID))
}

// switcher is the switcher of the screen e, a top-level layer with breakpoints.
func (cv *canvas) switcher(e *ble.Expanded) (breakpointSwitcher, bool) {
	id := e.Node.ID
	breakpoints := cv.Doc.Breakpoints(id)
	// It stands above the screen itself, whichever copy is edited.
	copies := cv.layout().Copies(id)
	if copies != nil {
		e = copies[0]
	}
	b, ok := cv.layout().Boxes.Get(e)
	if len(breakpoints) == 0 || !ok {
		return breakpointSwitcher{}, false
	}
	bounds := cv.screenBounds(e, b)
	top := float32(bounds.Y)
	if title, ok := cv.titleText(e); ok {
		top = min(top, cv.scrRect(title).Y)
	}
	s := breakpointSwitcher{screen: id}
	active, _ := cv.Doc.ActiveBreakpoint(id)
	all := copies != nil
	s.segments = append(s.segments, switcherSegment{label: "Desktop", active: !all && active.ID == ""})
	for _, bp := range breakpoints {
		s.segments = append(s.segments, switcherSegment{breakpoint: bp.ID, label: breakpointLabel(bp), active: !all && active.ID == bp.ID})
	}
	s.segments = append(s.segments, switcherSegment{all: true, label: "All", active: all})
	x, y := float32(bounds.X)+1, top-switcherRise
	for i := range s.segments {
		seg := &s.segments[i]
		seg.label, seg.width = cv.labels.natural(seg.label, lookName)
		seg.at = ui.Rect{X: x, Y: y + 1, W: seg.width + 18, H: switcherHeight - 2}
		x += seg.at.W
	}
	s.box = ui.Rect{X: float32(bounds.X), Y: y, W: x + 1 - float32(bounds.X), H: switcherHeight}
	s.reach = ble.Rect{X: bounds.X, Y: float64(y), W: float64(s.box.W), H: float64(top - y)}
	// Over the names of the copies on the way to it, too.
	for _, c := range copies {
		at := cv.screenRect(cv.layout().Boxes.At(c))
		s.reach.W = max(s.reach.W, at.X+at.W-s.reach.X)
	}
	return s, true
}

// switchers are the switchers on show: the pointed screen's and those of the
// screens holding the selection.
func (cv *canvas) switchers() []breakpointSwitcher {
	if cv.Tool != session.ToolSelect && cv.Tool != session.ToolScale || cv.zoom < screenNamesZoom || cv.present.active() {
		return nil
	}
	var screens []*ble.Expanded
	for _, e := range cv.SelectionNodes() {
		if top := screenOf(e); !slices.Contains(screens, top) {
			screens = append(screens, top)
		}
	}
	if e := cv.FindPath(cv.pointed); e != nil && !slices.Contains(screens, e) {
		screens = append(screens, e)
	}
	var out []breakpointSwitcher
	for _, e := range screens {
		if s, ok := cv.switcher(e); ok {
			out = append(out, s)
		}
	}
	return out
}

// switcherAt is the screen and segment of a switcher at the screen point pt.
func (cv *canvas) switcherAt(pt ble.Point) (screen string, segment switcherSegment, ok bool) {
	for _, s := range slices.Backward(cv.switchers()) {
		for _, seg := range s.segments {
			if bleRect(seg.at).Contains(pt) {
				return s.screen, seg, true
			}
		}
	}
	return "", switcherSegment{}, false
}

// pointedScreen is the top-level layer under the pointer, or whose switcher or
// the way to it is; "" for none.
func (cv *canvas) pointedScreen() string {
	switch {
	case cv.pointerOff:
		return ""
	case cv.drag != nil:
		return cv.pointed
	}
	if e := cv.FindPath(cv.pointed); e != nil {
		if s, ok := cv.switcher(e); ok && s.reach.Contains(cv.hoverPt) {
			return cv.pointed
		}
	}
	if e := cv.hitRaw(cv.toDoc(cv.hoverPt)); e != nil {
		return screenOf(e).Path()
	}
	return ""
}

func (cv *canvas) drawSwitchers(p *ui.Painter) {
	for _, s := range cv.switchers() {
		p.Fill(s.box, palette.panel, 6)
		p.Border(s.box, palette.border, 1, 6)
		for _, seg := range s.segments {
			color := palette.muted
			if seg.active {
				p.Fill(seg.at, palette.raised, 5)
				color = palette.text
			}
			render.RichText(p, seg.at.X+(seg.at.W-seg.width)/2, seg.at.Y+4, seg.width+1, lookName.span(seg.label, color))
		}
	}
}
