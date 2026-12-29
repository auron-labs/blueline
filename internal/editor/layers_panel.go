package editor

// layers_panel.go: the Layers tab: its rows, search, renaming and the drops
// that reorder layers.

import (
	"blueline/internal/ble"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

type layerEntry struct {
	e     *ble.Expanded
	id    string
	depth int
	i     int
	// section is set on a section's row, which has no e.
	section *ble.Node
	// flat marks a search result, which has no disclosure.
	flat bool
}

// layerEntries flattens the expanded tree into the rows the panel shows,
// bottom layer last, skipping the children of collapsed layers.
func (cv *canvas) layerEntries(list []*ble.Expanded) []layerEntry {
	var out []layerEntry
	var walk func(list []*ble.Expanded, depth int)
	walk = func(list []*ble.Expanded, depth int) {
		for i, e := range slices.Backward(list) {
			id := e.Path()
			out = append(out, layerEntry{e: e, id: id, depth: depth, i: i})
			if len(e.Children) > 0 && !cv.collapsed[id] {
				walk(e.Children, depth+1)
			}
		}
	}
	walk(list, 0)
	return out
}

// layerSearchCache holds the matches for one query, document revision and
// scope, so frames where none changed skip the tree walk.
type layerSearchCache struct {
	query   string
	gen     uint64
	scope   string
	entries []layerEntry
	valid   bool
}

// searchLayerEntries returns every layer under list, collapsed or not,
// whose label contains the query, in panel order.
func (cv *canvas) searchLayerEntries(list []*ble.Expanded, query string) []layerEntry {
	var out []layerEntry
	var walk func(list []*ble.Expanded)
	walk = func(list []*ble.Expanded) {
		for i, e := range slices.Backward(list) {
			if matchesQuery(e.Node.Name(), query) {
				out = append(out, layerEntry{e: e, id: e.Path(), i: i, flat: true})
			}
			walk(e.Children)
		}
	}
	walk(list)
	return out
}

// layersFrame is what the Layers tab is built around: the container entered,
// or none, and whether there is nothing to list. A change of it remounts the
// tab.
type layersFrame struct {
	enter, enterLabel string
	empty             bool
}

func (a *editorApp) layerFrame() layersFrame {
	s := a.cv
	var f layersFrame
	list := s.layerRoot()
	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil {
			f.enter, f.enterLabel = s.Enter, e.Node.Name()
		}
	}
	f.empty = len(list) == 0 && (s.Enter != "" || len(s.Doc.Sections()) == 0)
	return f
}

// layerRoot is the layers the panel lists: the children of the container
// entered, or the document's roots.
func (cv *canvas) layerRoot() []*ble.Expanded {
	if cv.Enter != "" {
		if e := cv.FindPath(cv.Enter); e != nil {
			return e.Children
		}
		return nil
	}
	return cv.layout().Roots
}

// layerRows is the rows the Layers panel shows now: the layers, sections
// included, or the matches of the search.
func (a *editorApp) layerRows() []layerEntry {
	s := a.cv
	list := s.layerRoot()
	if a.layerQuery == "" {
		return s.withSections(s.layerEntries(list))
	}
	cache := &a.layerSearch
	if !cache.valid || cache.query != a.layerQuery || cache.gen != s.LayoutGen() || cache.scope != s.Enter {
		cache.query, cache.gen, cache.scope, cache.valid = a.layerQuery, s.LayoutGen(), s.Enter, true
		cache.entries = append(s.searchSectionEntries(a.layerQuery), s.searchLayerEntries(list, a.layerQuery)...)
	}
	return cache.entries
}

func (a *editorApp) layers() {
	s := a.cv
	components.Text("Layers").Style(style.FontSize(12), style.TextColor(palette.tertiary))
	ui.DynamicOn(live(a.layerFrame), func(f layersFrame) {
		if f.enter != "" {
			components.Button("← "+f.enterLabel, components.ButtonSecondary).OnClick(s.exitEnter)
		}
		if f.empty {
			components.Text("Draw on the canvas to add your first layer.").Style(style.TextColor(palette.muted))
			return
		}
		a.layerSearchBox()
		rows := ui.NewMemoFunc(live(a.layerRows), slices.Equal[[]layerEntry])
		ui.Show(live(func() bool { return a.layerQuery != "" && len(rows.Get()) == 0 }), func() {
			components.Text("No layers match.").Style(style.TextColor(palette.muted))
		}, func() {
			// Only the rows in view are built; a large document has thousands.
			list := ui.List(rows, func(en layerEntry) string { return en.id }, func(en layerEntry, _ ui.ListRow) {
				if en.section != nil {
					a.sectionRow(en.section)
					return
				}
				a.layerRow(en.e, en.id, en.depth, en.flat)
			}).Label("Layers").Style(style.Grow(1), style.Width(style.Fill), style.Gap(2))
			a.revealLayer(list, rows)
		})
	})
}

// layerSearchBox is the search field above the layers. Escape clears it.
func (a *editorApp) layerSearchBox() {
	s := a.cv
	p := palette
	query := bound(func() string { return a.layerQuery }, func(v string) { a.layerQuery = v })
	components.TextBox(query, components.TextBoxOptions{LeadingIcon: lucide.Search()}).Placeholder("Search layers…").Label("Search layers").
		Style(style.Background(p.raised), style.BorderWidth(1), style.BorderColor(p.raised), style.FocusWithin(style.BorderColor(p.accent)), style.Height(30), style.FontSize(14)).
		OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key != ui.KeyEscape {
				return false
			}
			query.Set("")
			return true
		})
	// Clearing the search returns to the selection in the full tree.
	ui.Watch(query.Get, func(q, prev string) {
		if prev != "" && q == "" && len(s.Sel) > 0 {
			s.reveal = s.Sel[len(s.Sel)-1]
		}
	})
}

// revealLayer scrolls the list to the layer s.reveal names, opening the
// layers around it first.
func (a *editorApp) revealLayer(list *ui.ListElement[layerEntry, string], rows *ui.Memo[[]layerEntry]) {
	s := a.cv
	ui.Watch(live(func() string { return s.reveal }), func(id, _ string) {
		if id == "" {
			return
		}
		s.reveal = ""
		for cur := s.FindPath(id); cur != nil && cur.Parent != nil; cur = cur.Parent {
			delete(s.collapsed, cur.Parent.Path())
		}
		changed()
		ui.Flush()
		if row := slices.IndexFunc(rows.Peek(), func(en layerEntry) bool { return en.id == id }); row >= 0 {
			list.ScrollTo(row, 0)
		}
	})
}

func layerIcon(n *ble.Node) *ui.SVG {
	if n.Reusable() {
		return lucide.Component()
	}
	switch n.Type {
	case "frame":
		return lucide.Frame()
	case "group":
		return lucide.Group()
	case "rectangle":
		return lucide.Square()
	case "ellipse":
		return lucide.Circle()
	case "polygon":
		return lucide.Pentagon()
	case "path":
		return lucide.Spline()
	case "text":
		return lucide.Type()
	case "note":
		return lucide.StickyNote()
	case "icon":
		return lucide.Star()
	case "ref":
		return lucide.Diamond()
	case "script":
		return lucide.Code()
	case "browser":
		return lucide.Globe()
	case ble.SectionType:
		return lucide.SquareDashed()
	}
	return lucide.Square()
}

// rowLook is the fill of a Layers row: raised under the pointer, subtle while
// the layer is selected and accent while it is the container entered.
func rowLook(selected, entered bool) style.Attr {
	p := palette
	switch {
	case entered:
		fill := p.accent.Alpha(.32)
		return style.Of(style.Background(fill), style.Hover(style.Background(fill)))
	case selected:
		return style.Of(style.Background(p.subtle), style.Hover(style.Background(p.subtle)))
	}
	return style.Hover(style.Background(p.raised))
}

// renameField is the text field that renames the layer or section id; commit
// runs on Enter.
func (cv *canvas) renameField(id string, commit func()) {
	text := bound(func() string { return cv.renameBuf }, func(v string) { cv.renameBuf = v })
	ui.TextInput(text).OnSubmit(commit).Style(style.Grow(1)).Key("rename-" + id).AutoFocus()
}

// layerRow renders one Layers-tree row: disclosure, icon, name,
// visibility toggle, selection, inline rename, drag reorder/reparent
// and a context menu.
func (a *editorApp) layerRow(e *ble.Expanded, id string, depth int, flat bool) {
	s := a.cv
	p := palette
	hidden := func() bool { return !e.Node.BoolOr("enabled", true) }
	selected := func() bool { return slices.Contains(s.Sel, id) }
	row := ui.Row().Key("layer-"+id).Group().Style(style.MinHeight(26), style.Gap(8), style.Align(style.Center), style.Width(style.Fill), style.Padding(0, 8, 0, float32(4+depth*12)), style.Radius(6),
		style.Dynamic(live(func() style.Attr { return rowLook(selected(), id == s.Enter) })),
		style.Opacity(live(func() float32 {
			if hidden() {
				return 0.45
			}
			return 1
		})))
	row.OnHover(func(in bool) {
		if in {
			s.layerHover = id
		} else if s.layerHover == id {
			s.layerHover = ""
		}
		changed()
	})
	row.Children(func() {
		switch {
		case flat:
			// Search results are a flat list: no disclosure.
		case len(e.Children) > 0:
			ui.DynamicOn(live(func() bool { return s.collapsed[id] }), func(collapsed bool) {
				arrow, label := lucide.ChevronDown(), "Collapse "+e.Node.Name()
				if collapsed {
					arrow, label = lucide.ChevronRight(), "Expand "+e.Node.Name()
				}
				components.IconButton(arrow, label, components.IconButtonCompact).OnClick(func() { s.collapsed[id] = !collapsed })
			})
		default:
			ui.Box().Style(style.Width(20))
		}
		ui.Show(live(func() bool { return s.renaming == id }), func() {
			s.renameField(id, func() { s.renameTo(e) })
		}, func() {
			iconColor := live(func() style.Color {
				if selected() {
					return p.accent
				}
				return p.muted
			})
			textColor := live(func() style.Color {
				if selected() {
					return p.accent
				}
				return p.text
			})
			lbl := components.Button("", components.ButtonGhost).Label(live(func() string { return "Select layer " + e.Node.Name() })).Style(style.Grow(1), style.MinWidth(0), style.Padding(0), style.Height(24))
			lbl.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Icon(layerIcon(e.Node)).Style(style.Width(14), style.Height(14), style.TextColor(iconColor))
					ui.Text(live(e.Node.Name)).Style(style.FontSize(14), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(textColor))
					if flat && e.Parent != nil {
						components.Text(e.Parent.Node.Name()).Style(style.FontSize(12), style.TextColor(p.muted), style.MinWidth(0), style.SingleLine(true))
					}
				})
			})
			lbl.OnClick(func() { s.Sel = []string{id} })
			lbl.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
					s.renaming = id
					s.renameBuf = e.Node.Name()
					changed()
				}
			})
		})
		ui.DynamicOn(live(hidden), func(hidden bool) {
			eye, label := lucide.Eye(), "Hide layer "+e.Node.Name()
			if hidden {
				eye, label = lucide.EyeOff(), "Show layer "+e.Node.Name()
			}
			eb := components.IconButton(eye, label, components.IconButtonCompact).OnClick(func() {
				a.cv.showError(s.editProps("Set visible", func() { s.setProp(e, "enabled", hidden) }))
			})
			// The toggle of a visible layer shows with the row.
			if !hidden {
				eb.Style(style.Opacity(0), style.GroupHover(style.Opacity(1)), style.FocusVisible(style.Opacity(1)))
			}
		})
	})
	row.Drag(id)
	row.OnDrop(func(from string, _ ui.Point) { s.dropOnLayer(e, from, false) })
	row.ContextMenu(func(m *ui.Menu) {
		rename := menuEntry{label: "Rename", run: func() {
			s.renaming = id
			s.renameBuf = e.Node.Name()
		}}
		entries := a.layerMenuEntries(e, func() { s.Sel = []string{id} })
		renderMenu(m, append([]menuEntry{rename}, entries...))
	})
}

func hiddenText(hidden bool) string {
	if hidden {
		return "Show"
	}
	return "Hide"
}

func (cv *canvas) renameTo(e *ble.Expanded) {
	name := strings.TrimSpace(cv.renameBuf)
	cv.renaming = ""
	if name == "" {
		return
	}
	if err := cv.editProps("Rename", func() { cv.setProp(e, "name", name) }); err != nil {
		cv.Status = err.Error()
	}
}

// dropOnLayer reparents the dragged row onto/into the drop target:
// containers take it as their last child, other nodes as a sibling
// after them.
func (cv *canvas) dropOnLayer(target *ble.Expanded, fromPath string, after bool) {
	from := cv.FindPath(fromPath)
	if from == nil || from == target {
		return
	}
	fn := cv.DocNode(from)
	tn := cv.DocNode(target)
	if fn == nil || tn == nil {
		return
	}
	// don't drop into own descendant
	for p := tn; p != nil; p = p.Parent() {
		if p == fn {
			return
		}
	}
	var parent *ble.Node
	var idx int
	if (tn.Type == "frame" || tn.Type == "group") && !after {
		parent, idx = tn, len(tn.Children())
	} else {
		parent, idx = tn.Parent(), tn.Index()+1
	}
	was := fn.Parent()
	if bp, ok := cv.breakpointOf(from); ok && was != nil && parent == was {
		ids := shownChildIDs(from.Parent)
		at, to := slices.Index(ids, from.Node.ID), len(ids)
		if tn != parent {
			to = slices.Index(ids, target.Node.ID) + 1
		}
		if to > at {
			to--
		}
		cv.showError(cv.editProps("Move layer", func() {
			cv.orderAtBreakpoint(from.Parent, bp, moveChild(ids, at, to))
		}))
		return
	}
	if parent == was && idx > fn.Index() {
		idx--
	}
	if err := cv.WS.MoveNode(fn, parent, idx, "Move layer"); err != nil {
		cv.Status = err.Error()
		return
	}
	cv.sharedAcrossSizes("Moved at every size", was, parent)
}
