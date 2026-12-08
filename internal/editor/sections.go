package editor

// sections.go: sections on the canvas and in the panels. Layout leaves them
// out (see ble.SectionType), so they are drawn, hit, selected and listed here.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// chooseTool picks a canvas tool. The section tool groups the selected
// top-level layers at once; without any it draws an empty section.
func (cv *canvas) chooseTool(kind session.Tool) {
	if kind == session.ToolSection {
		if ids := cv.topLevelSelection(); len(ids) > 0 {
			cv.addSection(map[string]any{"name": "Section"}, ids)
			kind = session.ToolSelect
		}
	}
	cv.Tool = kind
}

// topLevelSelection is the ids of the selected layers that a section can hold.
func (cv *canvas) topLevelSelection() []string {
	var ids []string
	for _, e := range cv.SelectionNodes() {
		if e.Parent == nil {
			ids = append(ids, e.Path())
		}
	}
	return ids
}

// addSection adds a section holding members as one undo step and selects it.
func (cv *canvas) addSection(props map[string]any, members []string) {
	var id string
	err := cv.WS.Edit("Add section", func(d *ble.Document) error {
		n := ble.NewNode(d.NewID(ble.SectionType), ble.SectionType, props)
		d.AddChild(nil, n)
		for _, member := range members {
			d.SetLayerSection(member, n)
		}
		id = n.ID
		return nil
	})
	if err != nil {
		cv.Status = err.Error()
		return
	}
	cv.Enter = ""
	cv.Sel = []string{id}
	cv.reveal = id
}

// drawSection adds the empty section the section tool dragged out, or one of
// the default size at a click.
func (cv *canvas) drawSection(at P, r ble.Rect, clicked bool) {
	if clicked {
		r = ble.Rect{X: at.X, Y: at.Y, W: ble.SectionDefaultWidth, H: ble.SectionDefaultHeight}
	}
	cv.Tool = session.ToolSelect
	cv.addSection(map[string]any{
		"name": "Section",
		"x":    math.Round(r.X), "y": math.Round(r.Y),
		"width": math.Round(r.W), "height": math.Round(r.H),
	}, nil)
}

// sectionTitle is where a section's title is drawn, in screen space: inside
// its top-left corner while the room left for it there also clears the names
// of the screens below, else above its outline.
func (cv *canvas) sectionTitle(n *ble.Node) ui.Rect {
	box := cv.scrRect(n.SectionBox())
	// The room above the members, in pixels; their names take 20 of it.
	room := float32((ble.SectionPadding + ble.SectionTitleHeight) * cv.zoom)
	var left, top float32 = 12, 10
	if room < 46 {
		left, top = 0, min(-18, room-38)
	}
	// The title is not measured outside painting; this is near enough to hit.
	width := float32(utf8.RuneCountInString(n.Label())*7 + 8)
	width = max(frameLabelMinWidth, min(width, box.W-left))
	return ui.Rect{X: box.X + left, Y: box.Y + top, W: width, H: 16}
}

// sectionEdge is how far, in pixels, from a section's outline a press still
// takes it.
const sectionEdge = 5

// sectionAt is the topmost section whose title or outline is at the screen
// point pt, and whether it is the title. Its interior is bare canvas, so that
// a marquee can start there.
func (cv *canvas) sectionAt(pt P) (n *ble.Node, title bool) {
	x, y := float32(pt.X), float32(pt.Y)
	inside := func(r ui.Rect, grow float32) bool {
		return x >= r.X-grow && x <= r.X+r.W+grow && y >= r.Y-grow && y <= r.Y+r.H+grow
	}
	for _, s := range slices.Backward(cv.Doc.Sections()) {
		if inside(cv.sectionTitle(s), 2) {
			return s, true
		}
		box := cv.scrRect(s.SectionBox())
		if inside(box, sectionEdge) && !inside(box, -sectionEdge) {
			return s, false
		}
	}
	return nil, false
}

// pressSection selects the section at pt and readies a drag of it with its
// members, or edits its title on a double click. It reports false when no
// section is there.
func (cv *canvas) pressSection(pt, dp P, ev ui.InputEvent) bool {
	n, title := cv.sectionAt(pt)
	if n == nil {
		return false
	}
	cv.Sel = []string{n.ID}
	cv.reveal = n.ID
	if title && ev.Clicks >= 2 {
		cv.titleEdit, cv.titleBuf = n.ID, n.Label()
		return true
	}
	box := n.SectionBox()
	g := &gesture{
		kind: gestPress, start: dp, section: n.ID,
		basePos: map[string]P{n.ID: {box.X, box.Y}}, baseBox: map[string]ble.Rect{},
	}
	laid := cv.layout()
	for _, id := range n.SectionMembers() {
		if e := laid.ByPath(id); e != nil {
			b := laid.Boxes[e]
			g.basePos[id], g.baseBox[id] = P{b.X, b.Y}, b
		}
	}
	cv.drag = g
	return true
}

// moveSection moves the section a drag holds, for callers inside an edit.
func (cv *canvas) moveSection(g *gesture, dx, dy float64) {
	n := cv.Doc.Section(g.section)
	if n == nil {
		return
	}
	base := g.basePos[g.section]
	round := roundHalf
	if appPrefs.SnapPixel {
		round = math.Round
	}
	n.Set("x", round(base.X+dx))
	n.Set("y", round(base.Y+dy))
}

// rejoinSections puts each top-level layer a move dropped into the section
// holding its centre, or takes it out of every section. The sections' boxes
// are still as the move found them: they are fitted when the gesture ends.
func (cv *canvas) rejoinSections(g *gesture) {
	sections := cv.Doc.Sections()
	if g.section != "" || len(sections) == 0 {
		return
	}
	laid := cv.layout()
	join := map[string]*ble.Node{}
	var ids []string
	for _, e := range cv.SelectionNodes() {
		id := e.Path()
		if _, moved := g.basePos[id]; !moved || e.Parent != nil {
			continue
		}
		b := laid.Boxes[e]
		cx, cy := b.X+b.W/2, b.Y+b.H/2
		var target *ble.Node
		for _, s := range sections {
			box := s.SectionBox()
			if cx < box.X || cx > box.X+box.W || cy < box.Y || cy > box.Y+box.H {
				continue
			}
			target = s
			// Where sections overlap, a member stays where it is.
			if slices.Contains(s.SectionMembers(), id) {
				break
			}
		}
		join[id] = target
		ids = append(ids, id)
	}
	if err := cv.WS.Edit("Move", func(d *ble.Document) error {
		for _, id := range ids {
			d.SetLayerSection(id, join[id])
		}
		return nil
	}); err != nil {
		cv.Status = err.Error()
	}
}

// dropSectionSelection deselects a selected section before layers are added to
// the selection: a section is selected alone.
func (cv *canvas) dropSectionSelection() {
	if cv.SelectedSection() != nil {
		cv.Sel = nil
	}
}

func (cv *canvas) renameSection(n *ble.Node, name string) {
	name = strings.TrimSpace(name)
	if name == "" || name == n.Label() {
		return
	}
	if err := cv.WS.EditSimple("Rename", func(*ble.Document) { n.Set("name", name) }); err != nil {
		cv.Status = err.Error()
	}
}

// commitSectionTitle ends the title edit on the canvas, keeping what was typed.
func (cv *canvas) commitSectionTitle() {
	n := cv.Doc.Section(cv.titleEdit)
	cv.titleEdit = ""
	if n != nil {
		cv.renameSection(n, cv.titleBuf)
	}
}

// drawSections outlines the sections and writes their titles, in screen space
// within a canvas of size view. They are painted before the screens.
func (cv *canvas) drawSections(p *ui.Painter, view ui.Rect, ink canvasInk) {
	selected := cv.SelectedSection()
	for _, n := range cv.Doc.Sections() {
		box, title := cv.scrRect(n.SectionBox()), cv.sectionTitle(n)
		if box.X > view.W || box.Y-title.H*2 > view.H || box.X+max(box.W, title.W) < 0 || box.Y+box.H < 0 {
			continue
		}
		outline, text, width := ink.section, ink.label, float32(1)
		if n == selected {
			accent := style.Hex("#087CFA")
			outline, text, width = accent, accent, 1.5
		}
		p.Border(box, outline, width, 8)
		if n.ID != cv.titleEdit {
			drawFrameLabel(p, title.X, title.Y, box.W-(title.X-box.X), n.Label(), text, &cv.labels)
		}
	}
}

// sectionTitleOverlay floats a text field over the title of section id while it
// is edited.
func (a *editorApp) sectionTitleOverlay(canvasEl ui.Element, id string) {
	s := a.cv
	at := func() ui.Rect {
		if n := s.Doc.Section(id); n != nil {
			return s.sectionTitle(n)
		}
		return ui.Rect{}
	}
	text := bound(func() string { return s.titleBuf }, func(v string) { s.titleBuf = v })
	ui.Overlay(func() {
		ui.TextInput(text).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					s.titleEdit = ""
					changed()
					return true
				}
				return false
			}).
			OnSubmit(func() {
				s.commitSectionTitle()
				changed()
			}).Key("section-title-"+id).
			Style(style.Position(style.Absolute),
				style.Left(live(func() float32 { return canvasEl.Bounds().X + at().X - 6 })),
				style.Top(live(func() float32 { return canvasEl.Bounds().Y + at().Y - 6 })),
				style.Width(220)).
			Label("Section title").AutoFocus()
	})
}

// sectionInspector is the Properties of a selected section.
func (a *editorApp) sectionInspector(n *ble.Node) {
	s := a.cv
	p := appPalette()
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		components.Icon(layerIcon(n)).Style(style.Width(16), style.Height(16), style.TextColor(p.muted))
		name := bound(func() string { return n.Str("name") }, func(v string) {
			s.WS.Coalesce("prop:name:" + n.ID)
			a.showError(s.WS.EditSimple("Set Name", func(*ble.Document) { n.Set("name", v) }))
		})
		ui.TextInputBase(name).Placeholder(n.Label()).Key("section-name-"+n.ID).Style(style.Grow(1), style.MinWidth(0), style.FontSize(14), style.FontWeight(500)).Label("Name")
		components.Text("Section").Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
	})
	count := "Drag screens into this section to add them."
	switch members := len(n.SectionMembers()); {
	case members == 1:
		count = "1 layer"
	case members > 1:
		count = fmt.Sprintf("%d layers", members)
	}
	components.Text(count).Style(style.TextColor(p.muted))
}

// sectionRow is a section's row in the Layers panel.
func (a *editorApp) sectionRow(n *ble.Node) {
	s := a.cv
	p := appPalette()
	id := n.ID
	sel := func() bool { return s.SelectedSection() == n }
	row := ui.Row().Key("layer-"+id).Style(style.MinHeight(26), style.Gap(8), style.Align(style.Center), style.Width(style.Fill), style.Padding(0, 8, 0, 4), style.Radius(6),
		style.Dynamic(live(func() style.Attr { return rowLook(sel(), false) })))
	rename := func() {
		s.renaming, s.renameBuf = id, n.Label()
		changed()
	}
	row.Children(func() {
		ui.Box().Style(style.Width(20))
		ui.Show(live(func() bool { return s.renaming == id }), func() {
			s.renameField(id, func() {
				s.renaming = ""
				s.renameSection(n, s.renameBuf)
			})
		}, func() {
			iconColor := live(func() style.Color {
				if sel() {
					return p.accent
				}
				return p.muted
			})
			textColor := live(func() style.Color {
				if sel() {
					return p.accent
				}
				return p.text
			})
			button := components.Button("", components.ButtonGhost).Label("Select layer "+n.Label()).Style(style.Grow(1), style.MinWidth(0), style.Padding(0), style.Height(24))
			button.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Icon(lucide.SquareDashed()).Style(style.Width(14), style.Height(14), style.TextColor(iconColor))
					ui.Text(live(n.Label)).Style(style.FontSize(14), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(textColor))
				})
			})
			button.OnClick(func() { s.Sel = []string{id} })
			button.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
					rename()
				}
			})
		})
	})
	row.ContextMenu(func(m *ui.Menu) {
		renderMenu(m, []menuEntry{
			{label: "Rename", run: rename},
			{label: "Delete", run: func() { s.Sel = []string{id}; s.deleteSelection() }},
		})
	})
}

// withSections adds each section's row among the top-level layers' rows, where
// it sits in the document. Inside an entered container there are none.
func (cv *canvas) withSections(entries []layerEntry) []layerEntry {
	sections := cv.Doc.Sections()
	if cv.Enter != "" || len(sections) == 0 {
		return entries
	}
	index := make(map[*ble.Node]int, len(cv.Doc.Children))
	for i, n := range cv.Doc.Children {
		index[n] = i
	}
	layers := cv.layout().Layers()
	out := make([]layerEntry, 0, len(entries)+len(sections))
	next := 0
	// Rows run from the last layer to the first.
	for _, s := range slices.Backward(sections) {
		for next < len(entries) && (entries[next].depth > 0 || index[layers[entries[next].i]] > index[s]) {
			out = append(out, entries[next])
			next++
		}
		out = append(out, layerEntry{id: s.ID, section: s})
	}
	return append(out, entries[next:]...)
}

// searchSectionEntries is the rows of the sections whose titles contain query.
func (cv *canvas) searchSectionEntries(query string) []layerEntry {
	if cv.Enter != "" {
		return nil
	}
	query = strings.ToLower(query)
	var out []layerEntry
	for _, s := range slices.Backward(cv.Doc.Sections()) {
		if strings.Contains(strings.ToLower(s.Label()), query) {
			out = append(out, layerEntry{id: s.ID, section: s})
		}
	}
	return out
}
