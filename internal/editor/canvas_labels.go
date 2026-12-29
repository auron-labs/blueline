package editor

// canvas_labels.go: the names the editor writes on the canvas. Which are shown
// depends on the zoom, and none covers one placed before it.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/textfmt"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// Below screenNamesZoom only sections are titled. From allNamesZoom every screen
// and component is named; between the two a screen is named only where its
// whole name fits, and components are counted rather than named.
const (
	screenNamesZoom = 0.15
	allNamesZoom    = 0.40
)

const (
	// From the top of a name down to its layer; a component's sits closer.
	nameRise          = 20
	componentNameRise = 15
	nameHeight        = 14
	// pointedNameWidth is the least width the name of the hovered or a selected
	// layer is cut to, so that it can be read over a layer drawn tiny.
	pointedNameWidth = 160
)

type labelLook uint8

const (
	lookName labelLook = iota
	lookSectionTitle
)

func (l labelLook) span(text string, color style.Color) ui.Span {
	size, weight := float32(11), 400
	if l == lookSectionTitle {
		size, weight = 12, 500
	}
	return ui.Span{Text: text, Style: style.Of(style.FontSize(size), style.FontWeight(weight), style.Font("Inter"), style.TextColor(color))}
}

// canvasLabel is one name on the canvas, in screen space.
type canvasLabel struct {
	text  string
	look  labelLook
	color style.Color
	at    ui.Rect     // what it covers, which later labels keep clear of
	x, y  float32     // where its text starts, as far from at's right as from its left
	fill  style.Color // behind the text, unset for none
	// section is the section a title names, nil for other labels.
	section *ble.Node
}

// labelSet is the labels of one frame.
type labelSet []canvasLabel

// add places l unless it would overlap a label already placed.
func (s *labelSet) add(l canvasLabel) {
	for i := range *s {
		if !l.at.Intersect((*s)[i].at).Empty() {
			return
		}
	}
	*s = append(*s, l)
}

// labelledIn reports whether the labels of a board at box can show in a canvas
// of size view.
func labelledIn(view, box ui.Rect) bool {
	const above = 25 // the furthest a label stands off its board
	return box.X < view.W && box.X+max(box.W, pointedNameWidth) > 0 && box.Y-above < view.H && box.Y+box.H > 0
}

// drawLabels paints the canvas's names in screen space, over a canvas of size
// view.
func (cv *canvas) drawLabels(p *ui.Painter, view ui.Rect, ink canvasInk) {
	cv.labels.atScale(p.Scale())
	for _, l := range cv.canvasLabels(view, ink) {
		if l.fill != (style.Color{}) {
			p.Fill(l.at, l.fill, 4)
		}
		render.RichText(p, l.x, l.y, l.at.W-2*(l.x-l.at.X)+1, l.look.span(l.text, l.color))
	}
}

// sectionTitles places the titles of the sections in view, the selected one
// first and always.
func (cv *canvas) sectionTitles(view ui.Rect) labelSet {
	var titles labelSet
	selected := cv.SelectedSection()
	if selected != nil && selected.ID != cv.titleEdit {
		title := cv.sectionLabel(selected)
		title.color = palette.accentText
		titles = append(titles, title)
	}
	for _, n := range slices.Backward(cv.Doc.Sections()) {
		if n != selected && n.ID != cv.titleEdit && labelledIn(view, cv.scrRect(n.SectionBox())) {
			titles.add(cv.sectionLabel(n))
		}
	}
	return titles
}

// titleAt is the section whose title, as drawn, is at the screen point pt; nil
// for none. A title left out for want of room takes no presses.
func (cv *canvas) titleAt(pt ble.Point) *ble.Node {
	for _, l := range cv.sectionTitles(ui.Rect{W: float32(cv.viewW), H: float32(cv.viewH)}) {
		if bleRect(l.at).Inflate(2).Contains(pt) {
			return l.section
		}
	}
	return nil
}

// canvasLabels places the sections' titles, then the screens' names and the
// components'. The hovered layer and a lone selected one are always named, over
// a title if need be; the names of several selected layers go before the others
// but make way like them.
func (cv *canvas) canvasLabels(view ui.Rect, ink canvasInk) []canvasLabel {
	laid := cv.layout()
	accent := selectionBlue
	labels := cv.sectionTitles(view)
	outlined := cv.outlinedScreens()
	// nameRoom is the width left to a screen's name beside the word "Changed".
	nameRoom := func(e *ble.Expanded, box ui.Rect) float32 {
		if slices.Contains(outlined, e) {
			return box.W - cv.changedWordRoom(box.W)
		}
		return box.W
	}

	hovered := cv.hoveredLayer()
	pointed := cv.SelectionNodes()
	several := len(pointed) > 1
	if hovered != nil {
		// First, so that no other selected layer's name takes its place.
		pointed = slices.DeleteFunc(pointed, func(e *ble.Expanded) bool { return e == hovered })
		pointed = slices.Insert(pointed, 0, hovered)
	}
	// A screen shown at all its sizes is named by the size of each copy.
	inCopies := func(e *ble.Expanded) bool { return e.Parent == nil && laid.Copies(e.Node.ID) != nil }
	if cv.zoom >= screenNamesZoom {
		cv.addCopyLabels(&labels, view, ink)
	}
	pointed = slices.DeleteFunc(pointed, inCopies)
	for _, e := range pointed {
		b, ok := laid.Boxes.Get(e)
		if !ok {
			continue
		}
		bounds := cv.screenBounds(e, b)
		box := ui.Rect{X: float32(bounds.X), Y: float32(bounds.Y), W: float32(bounds.W), H: float32(bounds.H)}
		if !labelledIn(view, box) {
			continue
		}
		width := max(nameRoom(e, box), pointedNameWidth)
		// A name the design writes itself stays readable under the canvas's.
		if e.Screen() {
			if title, ok := cv.titleText(e); ok {
				box.Y = min(box.Y, cv.scrRect(title).Y)
			}
		}
		color := accent
		switch {
		case e == hovered:
		case e.Screen():
			color = ink.label
		case e.Node.Reusable() || e.Node.Type == "ref":
			color = ink.component
		}
		name := cv.nameLabel(e, box, width, color)
		// Backed, to read over a title or the design.
		name.at.X, name.at.W, name.fill = name.at.X-4, name.at.W+8, palette.canvas
		if several && e != hovered {
			labels.add(name)
		} else {
			labels = append(labels, name)
		}
	}

	for _, e := range outlined {
		box := cv.scrRect(laid.Boxes.At(e))
		if room := cv.changedWordRoom(box.W); room > 0 && labelledIn(view, box) {
			at := ui.Rect{X: box.X + box.W - room + 8, Y: box.Y - nameRise, W: room - 8, H: nameHeight}
			labels.add(canvasLabel{text: changedWord, color: palette.accentText, at: at, x: at.X, y: at.Y})
		}
	}
	if cv.zoom < screenNamesZoom {
		return labels
	}

	for _, e := range laid.Roots {
		b, ok := laid.Boxes.Get(e)
		if !ok {
			continue
		}
		box := cv.scrRect(b)
		if !labelledIn(view, box) || cv.labelFor(e) != labelAlways || slices.Contains(pointed, e) || inCopies(e) {
			continue
		}
		width := nameRoom(e, box)
		if cv.zoom >= allNamesZoom {
			width = max(width, frameLabelMinWidth)
		} else if _, w := cv.labels.natural(cv.layerName(e), lookName); w > width {
			continue
		}
		labels.add(cv.nameLabel(e, box, width, ink.label))
	}

	if cv.zoom < allNamesZoom {
		cv.addComponentCounts(&labels, view, ink)
		return labels
	}
	for _, e := range cv.Components() {
		b, ok := laid.Boxes.Get(e)
		if !ok {
			continue
		}
		box := cv.scrRect(b)
		if labelledIn(view, box) && !slices.Contains(pointed, e) {
			labels.add(cv.nameLabel(e, box, max(box.W, frameLabelMinWidth), ink.component))
		}
	}
	return labels
}

// addCopyLabels names each copy of the screens shown at all their sizes by its
// size, accenting the one being edited. The desktop copy carries the screen's
// name too, unless the design titles the screen.
func (cv *canvas) addCopyLabels(labels *labelSet, view ui.Rect, ink canvasInk) {
	laid := cv.layout()
	for _, root := range laid.Roots {
		copies := laid.Copies(root.Node.ID)
		if copies == nil {
			continue
		}
		breakpoints := cv.Doc.Breakpoints(root.Node.ID)
		for _, e := range copies {
			b, ok := laid.Boxes.Get(e)
			if !ok {
				continue
			}
			bounds := cv.screenBounds(e, b)
			box := uiRect(bounds)
			name := "Desktop"
			if i := slices.IndexFunc(breakpoints, func(bp ble.Breakpoint) bool { return bp.ID == e.CopyBreakpoint() }); i >= 0 {
				name = breakpointLabel(breakpoints[i])
			} else if title, titled := cv.titleText(e); titled {
				box.Y = min(box.Y, cv.scrRect(title).Y)
			} else if e.Screen() {
				name = cv.layerName(e) + " · Desktop"
			}
			if !labelledIn(view, box) {
				continue
			}
			color := ink.label
			if !laid.Beside(e) {
				color = palette.accentText
			}
			text, w := cv.labels.fit(name, lookName, max(box.W, frameLabelMinWidth))
			at := ui.Rect{X: box.X, Y: box.Y - nameRise, W: w, H: nameHeight}
			labels.add(canvasLabel{text: text, color: color, at: at, x: at.X, y: at.Y})
		}
	}
}

// nameLabel is e's name above box, cut to width.
func (cv *canvas) nameLabel(e *ble.Expanded, box ui.Rect, width float32, color style.Color) canvasLabel {
	text, w := cv.labels.fit(cv.layerName(e), lookName, width)
	rise := float32(nameRise)
	if e.Node.Reusable() {
		rise = componentNameRise
	}
	at := ui.Rect{X: box.X, Y: box.Y - rise, W: w, H: nameHeight}
	return canvasLabel{text: text, color: color, at: at, x: at.X, y: at.Y}
}

// sectionLabel is a section's title: set into the top edge of its outline while
// zoomed far out, else above it.
func (cv *canvas) sectionLabel(n *ble.Node) canvasLabel {
	box := cv.scrRect(n.SectionBox())
	l := canvasLabel{look: lookSectionTitle, color: palette.muted, section: n}
	if cv.zoom < screenNamesZoom {
		text, w := cv.labels.fit(n.Name(), l.look, max(frameLabelMinWidth, box.W-24))
		l.text, l.fill = text, palette.canvas
		l.at = ui.Rect{X: box.X + 10, Y: box.Y - 9, W: w + 12, H: 18}
		l.x, l.y = l.at.X+6, l.at.Y+2
		return l
	}
	text, w := cv.labels.fit(n.Name(), l.look, max(frameLabelMinWidth, box.W))
	l.text, l.at = text, ui.Rect{X: box.X, Y: box.Y - 22, W: w, H: 16}
	l.x, l.y = l.at.X, l.at.Y
	return l
}

// addComponentCounts labels each section's components, and those in no
// section, with how many there are, above the topmost.
func (cv *canvas) addComponentCounts(labels *labelSet, view ui.Rect, ink canvasInk) {
	type group struct {
		section *ble.Node
		count   int
		first   ble.Rect
	}
	var groups []group
	for _, e := range cv.Components() {
		box, ok := cv.layout().Boxes.Get(e)
		if !ok {
			continue
		}
		section := cv.sectionOf(e)
		i := slices.IndexFunc(groups, func(g group) bool { return g.section == section })
		if i < 0 {
			i, groups = len(groups), append(groups, group{section: section, first: box})
		}
		g := &groups[i]
		g.count++
		if box.Y < g.first.Y || box.Y == g.first.Y && box.X < g.first.X {
			g.first = box
		}
	}
	for _, g := range groups {
		box := cv.scrRect(g.first)
		if !labelledIn(view, box) {
			continue
		}
		text, w := cv.labels.natural("◆ "+textfmt.Count(g.count, "component", "components"), lookName)
		at := ui.Rect{X: box.X, Y: box.Y - 20, W: w + 12, H: 16}
		labels.add(canvasLabel{text: text, color: ink.component, at: at, x: at.X + 6, y: at.Y + 1, fill: ink.component.Alpha(.15)})
	}
}

// layerName is what the canvas calls e: its name less its section's, marked
// for a component.
func (cv *canvas) layerName(e *ble.Expanded) string {
	name := e.Node.Name()
	if section := cv.sectionOf(e); section != nil {
		name = trimSectionPrefix(name, section.Name())
	}
	if e.Node.Reusable() {
		name = "◆ " + name
	}
	return name
}

// trimSectionPrefix is name without a leading "section /".
func trimSectionPrefix(name, section string) string {
	rest, ok := strings.CutPrefix(name, section)
	if !ok {
		return name
	}
	rest, ok = strings.CutPrefix(strings.TrimLeft(rest, " "), "/")
	if rest = strings.TrimSpace(rest); !ok || rest == "" {
		return name
	}
	return rest
}

// memberSections is the section holding each top-level layer, for one layout
// generation.
type memberSections struct {
	gen uint64
	of  map[string]*ble.Node
}

// sectionOf is the section holding e, or the top-level layer e is in; nil for
// none.
func (cv *canvas) sectionOf(e *ble.Expanded) *ble.Node {
	cv.layout()
	if cv.members.of == nil || cv.members.gen != cv.LayoutGen() {
		of := map[string]*ble.Node{}
		for _, s := range cv.Doc.Sections() {
			for _, id := range s.SectionMembers() {
				of[id] = s
			}
		}
		cv.members = memberSections{gen: cv.LayoutGen(), of: of}
	}
	for e.Parent != nil {
		e = e.Parent
	}
	return cv.members.of[e.Path()]
}
