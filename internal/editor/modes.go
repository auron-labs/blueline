package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"math"
	"slices"

	"github.com/auron-labs/mygo/ui"
)

// mode is one way of editing the canvas that takes over keys and pointer
// input: drawing a pen path, editing a path's points, editing text, cropping
// an image fill, presenting, comparing a layer with its earlier state. A mode
// with state to leave behind reports it through active.
//
// The modes are independent. Each holds its own state, so more than one can be
// live at once (for example pen points placed while a path is still in point
// editing); keyModes and pressModes say which one a key or press reaches
// first.
type mode interface {
	active() bool
	// key handles a key that keyModes lists this mode for and reports whether
	// it consumed it.
	key(cv *canvas, ev ui.InputEvent) bool
	// press handles a left press and reports whether it consumed it.
	press(cv *canvas, dp ble.Point, ev ui.InputEvent) bool
	// drag and release continue and finish a gesture the mode started.
	drag(cv *canvas, g *gesture, dp ble.Point, ev ui.InputEvent)
	release(cv *canvas, g *gesture)
}

type noMode struct{}

func (noMode) press(*canvas, ble.Point, ui.InputEvent) bool     { return false }
func (noMode) drag(*canvas, *gesture, ble.Point, ui.InputEvent) {}
func (noMode) release(*canvas, *gesture)                        {}

// keyModes lists, in the order they get it, the modes that act on a key before
// the normal behaviour. Path editing and an in-progress pen path can both be
// live at once; Escape resolves them path first, Enter pen first.
func (cv *canvas) keyModes(key ui.Key) []mode {
	switch key { //nolint:exhaustive // every other key leaves the modes alone
	case ui.KeyEscape:
		return []mode{&cv.compare, &cv.crop, &cv.pathEdit, &cv.pen, &cv.textEdit}
	case ui.KeyEnter:
		return []mode{&cv.crop, &cv.pen, &cv.pathEdit}
	case ui.KeyDelete, ui.KeyBackspace, ui.KeyX:
		return []mode{&cv.pathEdit}
	}
	return nil
}

// pressModes lists, in the order they get it, the modes that see a press
// before it selects or draws. Presenting comes first, as it covers the canvas,
// then committing text; the pen takes the press whenever its tool is chosen.
func (cv *canvas) pressModes() []mode {
	return []mode{&cv.present, &cv.textEdit, &cv.pen, &cv.pathEdit}
}

type penMode struct {
	noMode
	pts    []penPoint
	closed bool
}

func (m *penMode) active() bool { return len(m.pts) > 0 }

// key commits the path on Escape and Enter and returns to the select tool.
func (m *penMode) key(cv *canvas, _ ui.InputEvent) bool {
	cv.commitPen()
	cv.Tool = session.ToolSelect
	return true
}

func (m *penMode) press(cv *canvas, dp ble.Point, _ ui.InputEvent) bool {
	if cv.Tool != session.ToolPen {
		return false
	}
	cv.penPress(dp)
	return true
}

func (m *penMode) drag(cv *canvas, _ *gesture, dp ble.Point, _ ui.InputEvent) { cv.penDragPull(dp) }

func (m *penMode) draw(a *editorApp, p *ui.Painter) {
	if m.active() {
		a.drawPenChrome(p, m.pts, m.closed, -1)
	}
}

type pathEditMode struct {
	path   string // expanded path being edited, "" none
	pts    []penPoint
	closed bool
	sel    int
}

func (m *pathEditMode) active() bool { return m.path != "" }

func (m *pathEditMode) key(cv *canvas, ev ui.InputEvent) bool {
	switch ev.Key { //nolint:exhaustive // every other key returns false below
	case ui.KeyEscape, ui.KeyEnter:
		cv.exitPathEdit()
	case ui.KeyDelete, ui.KeyBackspace:
		cv.deletePoint()
	case ui.KeyX:
		if ev.Mods&ui.Cmd != 0 {
			return false
		}
		cv.splitAtPoint()
	default:
		return false
	}
	return true
}

// press grabs a point or handle; a press elsewhere leaves the mode and carries
// on as an ordinary press.
func (m *pathEditMode) press(cv *canvas, dp ble.Point, ev ui.InputEvent) bool {
	if !m.active() {
		return false
	}
	if cv.pathEditPress(dp, mods{dbl: ev.Clicks >= 2, alt: ev.Mods&ui.Alt != 0}) {
		return true
	}
	cv.exitPathEdit()
	return false
}

func (m *pathEditMode) drag(cv *canvas, g *gesture, dp ble.Point, ev ui.InputEvent) {
	if g.kind == gestHandleMove {
		cv.hMove(g.handle, g.rotPos["which"].X, dp, ev.Mods&ui.Alt != 0)
		return
	}
	cv.ptMove(g.handle, dp)
}

func (m *pathEditMode) release(cv *canvas, _ *gesture) {
	cv.WS.EndGesture()
	cv.writeBackPoints("Edit path")
}

func (m *pathEditMode) draw(a *editorApp, p *ui.Painter) {
	if m.active() {
		a.drawPenChrome(p, m.pts, m.closed, m.sel)
	}
}

type textEditMode struct {
	noMode
	path string // expanded path being edited, "" none
	buf  string
	area *ui.TextAreaElement // the field on the canvas, nil until it shows
}

func (m *textEditMode) active() bool { return m.path != "" }

// selected is the text selected in the field, "" for none or a selection
// across lines.
func (m *textEditMode) selected() string {
	if !m.active() || m.area == nil {
		return ""
	}
	start, end := m.area.TextSelection()
	text := []rune(m.buf)
	if start > end {
		start, end = end, start
	}
	if start == end || end > len(text) || slices.Contains(text[start:end], '\n') {
		return ""
	}
	return string(text[start:end])
}

func (m *textEditMode) key(cv *canvas, _ ui.InputEvent) bool {
	cv.commitTextEdit()
	return true
}

// press commits the text; clicking away ends the edit and the press carries on.
func (m *textEditMode) press(cv *canvas, _ ble.Point, _ ui.InputEvent) bool {
	if m.active() {
		cv.commitTextEdit()
	}
	return false
}

// cropMode is the inspector's image crop: pointer drags move and scale the
// image fill (see fill_edit.go).
type cropMode struct {
	noMode
	on bool
}

func (m *cropMode) active() bool { return m.on }

func (m *cropMode) key(*canvas, ui.InputEvent) bool {
	m.on = false
	return true
}

type presentMode struct {
	noMode
	idx     int      // slide being presented, -1 when not presenting
	visited []string // ids of the slides shown before this one, the last latest
}

func (m *presentMode) active() bool { return m.idx >= 0 }

// key navigates the slides and swallows every other key.
func (m *presentMode) key(cv *canvas, ev ui.InputEvent) bool {
	switch ev.Key { //nolint:exhaustive // every other key is swallowed below
	case ui.KeyEscape:
		m.idx = -1
	case ui.KeyRight, ui.KeyDown, ui.KeySpace, ui.KeyEnter:
		cv.presentNav(1)
	case ui.KeyLeft, ui.KeyUp:
		cv.presentNav(-1)
	case ui.KeyBackspace:
		cv.presentBack()
	}
	return true
}

// press follows the link under the pointer. It consumes every press, as the
// editor's own layout lies behind the slide.
func (m *presentMode) press(cv *canvas, _ ble.Point, ev ui.InputEvent) bool {
	if !m.active() {
		return false
	}
	link, ok := cv.presentLinkAt(evPt(ev))
	switch {
	case ok && link.Back:
		cv.presentBack()
	case ok:
		cv.presentShow(cv.slideIndex(link.To))
	}
	return true
}

// startPresent enters presentation mode on the selected slide (or the
// first one).
func (cv *canvas) startPresent() {
	sl := cv.Slides()
	if len(sl) == 0 {
		cv.Status = "No top-level frames to present"
		return
	}
	cv.present = presentMode{}
	if len(cv.Sel) == 1 {
		for i, e := range sl {
			if e.Path() == cv.Sel[0] {
				cv.present.idx = i
				break
			}
		}
	}
}

// presentNav moves ±1 through slides; Esc exits (handled by caller).
func (cv *canvas) presentNav(d int) {
	sl := cv.Slides()
	if len(sl) == 0 {
		cv.present.idx = -1
		return
	}
	idx := max(cv.present.idx+d, 0)
	if idx >= len(sl) {
		cv.present.idx = -1 // past the end exits, like the reference
		return
	}
	cv.presentShow(idx)
}

// slideIndex is the place of the slide with id, or -1.
func (cv *canvas) slideIndex(id string) int {
	return slices.IndexFunc(cv.Slides(), func(e *ble.Expanded) bool { return e.Node.ID == id })
}

// presentShow goes to the slide at idx and remembers the one it leaves. A
// negative idx, for a frame that is gone, stays where it is.
func (cv *canvas) presentShow(idx int) {
	from := cv.presentSlide()
	if idx < 0 || idx == cv.present.idx {
		return
	}
	if from != nil {
		cv.present.visited = append(cv.present.visited, from.Node.ID)
	}
	cv.present.idx = idx
}

// presentBack returns to the slide shown before this one, passing over any
// deleted since.
func (cv *canvas) presentBack() {
	m := &cv.present
	for len(m.visited) > 0 {
		last := len(m.visited) - 1
		idx := cv.slideIndex(m.visited[last])
		m.visited = m.visited[:last]
		if idx >= 0 {
			m.idx = idx
			return
		}
	}
}

// presentFit is how a slide laid out at b is shown: its scale, and where its
// document's origin falls on the canvas.
func (cv *canvas) presentFit(b ble.Rect) (scale float64, origin ble.Point) {
	scale = math.Min(cv.viewW/b.W, cv.viewH/b.H) * 0.9
	return scale, ble.Point{X: (cv.viewW-b.W*scale)/2 - b.X*scale, Y: (cv.viewH-b.H*scale)/2 - b.Y*scale}
}

// presentLinkAt is the link of the innermost linked layer under a point of the
// canvas in the slide being presented.
func (cv *canvas) presentLinkAt(pt ble.Point) (ble.Link, bool) {
	slide := cv.presentSlide()
	if slide == nil {
		return ble.Link{}, false
	}
	b, ok := cv.layout().Boxes[slide]
	if !ok {
		return ble.Link{}, false
	}
	scale, origin := cv.presentFit(b)
	for e := cv.hitIn(slide, ble.Point{X: (pt.X - origin.X) / scale, Y: (pt.Y - origin.Y) / scale}, ""); e != nil; e = e.Parent {
		if link, ok := e.Node.Link(); ok {
			return link, true
		}
	}
	return ble.Link{}, false
}

func (cv *canvas) presentSlide() *ble.Expanded {
	sl := cv.Slides()
	if cv.present.idx < 0 || cv.present.idx >= len(sl) {
		return nil
	}
	return sl[cv.present.idx]
}
