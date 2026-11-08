package editor

// app.go: the editor window — toolbar, layers/components panel, canvas,
// inspector and status bar, built on mygo's native view tree.

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"penpoc/internal/errreport"
	"penpoc/internal/pen"
)

// documentHandle is the part of a mygo document the editor chrome reads, so
// the views can be built without a real document and window.
type documentHandle interface {
	Path() string
	State() mygo.DocumentState
	Close()
	Window() *mygo.Window
	OnStateChange(func(mygo.DocumentState)) func()
}

// editorApp binds a mygo document to an editing session.
type editorApp struct {
	doc               documentHandle
	sess              *session
	compSearch        string
	iconQuery         string
	newVarType        string
	win               *mygo.Window
	nav               editorNavigation
	agent             agentPanel
	sidebarTab        string
	inspectorSettings bool
	catalogue         catalogueState
	systemDialog      systemDocumentDialog
	systemError       string
	tokenExchange     tokenExchangeState
	versions          *versionBrowser
	browser           browserPane
	layerList         ui.ListState
}

// canvasMeasurer measures text through the live painter.
type canvasMeasurer struct{ p *ui.Painter }

func (m canvasMeasurer) MeasureText(n *pen.Node, d *pen.Document, t pen.Theme, content string, wrap float64, growth string) (w, h float64) {
	st := &drawState{d: d}
	span := st.textSpan(n, t, content)
	var wrapF float32
	if growth == "fixed-width" || growth == "fixed-width-height" {
		wrapF = float32(wrap)
	}
	mw, mh := m.p.MeasureText(wrapF, span)
	return float64(mw), float64(mh)
}

func (a *editorApp) view(c *ui.Context) {
	applyAppearance(c)
	ui.Column(c).Fill().Background(appPalette(c).bg).Children(func() {
		a.documentbar(c)
		isSystem := a.sess.doc.DesignSystem() != nil
		if isSystem {
			a.systemViewSwitch(c)
		}
		catalogue := isSystem && a.catalogue.view == 0
		if !catalogue {
			a.toolbar(c)
		}
		ui.Row(c).Grow(1).Children(func() {
			if catalogue {
				a.designSystemView(c)
				return
			}
			if a.sess.showLayers {
				a.sidebar(c)
			}
			a.canvas(c)
			if a.browser.open {
				a.browserPane(c)
			}
			if a.sess.showInspector {
				a.inspector(c)
			}
		})
		a.statusbar(c)
	})
	a.systemDialog.view(c, func() { a.systemDialog.create(a.win, a.openNavigationDocument) })
	a.tokenExchangeView(c)
	a.versionBrowserView(c)
}

// ---------- toolbar ----------

func (a *editorApp) toolbar(c *ui.Context) {
	s := a.sess
	p := appPalette(c)
	ui.Row(c).Height(48).FillWidth().Padding(0, 12).Gap(4).AlignItems(ui.Center).
		Background(p.panel).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		components.Text(c, "PEN").Bold().LetterSpacing(1.6).Width(50)
		ui.Column(c).Size(1, 20).Background(p.border)
		icons := []func() *ui.SVG{lucide.MousePointer2, lucide.Hand, lucide.Scaling, lucide.Frame, lucide.Square, lucide.Circle, lucide.Type, lucide.StickyNote, lucide.Minus, lucide.PenTool, lucide.Pentagon, lucide.Shapes}
		for i, t := range toolOrder {
			t := t
			ui.Row(c.Key("tool-" + t.label)).Children(func() {
				b := components.IconButton(c, icons[i](), t.label, components.IconButtonPlain).Size(36, 36)
				if s.tool == t.kind {
					b.Background(p.accent).TextColor(c.Theme().AccentText)
				}
				b.OnClick(func() { s.tool = t.kind })
			})
			if i == 2 {
				ui.Column(c).Size(1, 20).Background(p.border)
			}
		}
		ui.Spacer(c).Grow(1)
		components.IconButton(c, lucide.Undo2(), "Undo", components.IconButtonPlain).Disabled(s.ws.UndoLabel() == "").OnClick(func() { s.ws.Undo(); s.refresh() })
		components.IconButton(c, lucide.Redo2(), "Redo", components.IconButtonPlain).Disabled(s.ws.RedoLabel() == "").OnClick(func() { s.ws.Redo(); s.refresh() })
		ui.Column(c).Size(1, 20).Background(p.border)
		browserLabel, browserVariant := "Open browser", components.IconButtonPlain
		if a.browser.open {
			browserLabel = "Close browser"
		}
		browserButton := components.IconButton(c, lucide.Globe(), browserLabel, browserVariant).OnClick(a.toggleBrowser)
		if a.browser.open {
			browserButton.Background(p.accent).TextColor(c.Theme().AccentText)
		}
		components.Button(c, "Fit", components.ButtonGhost).Height(32).Padding(0, 10).OnClick(s.zoomFitAll)
		components.Button(c, "Snap", snapVariant(s.snapOn)).Height(32).Padding(0, 10).OnClick(func() { s.snapOn = !s.snapOn })
		components.Button(c, "Px", snapVariant(appPrefs.SnapPixel)).Height(32).Padding(0, 10).Label("Snap to pixel").OnClick(func() { appPrefs.SnapPixel = !appPrefs.SnapPixel; appPrefs.save() })
		components.IconButton(c, lucide.Settings2(), "View options", components.IconButtonPlain).PopoverMenuButton(func(m *ui.Menu) {
			if m.Item("Layers panel").Checked(s.showLayers).Chosen() {
				s.showLayers = !s.showLayers
			}
			if m.Item("Inspector panel").Checked(s.showInspector).Chosen() {
				s.showInspector = !s.showInspector
			}
			if m.Item("Pixel grid").Checked(appPrefs.PixelGrid).Chosen() {
				appPrefs.PixelGrid = !appPrefs.PixelGrid
				appPrefs.save()
			}
			m.Separator()
			if m.Item("Editor settings").Chosen() {
				s.showInspector = true
				a.inspectorSettings = true
			}
			if m.Item("Keyboard shortcuts").Chosen() {
				mygo.Dialog.Message(mygo.MessageOptions{Title: "Keyboard shortcuts", Message: "Penpoc shortcuts", Detail: shortcutReference})
			}
		})
	})
}

func snapVariant(on bool) components.ButtonVariant {
	if on {
		return components.ButtonPrimary
	}
	return components.ButtonSecondary
}

// ---------- left panel: layers + components ----------

func (a *editorApp) sidebar(c *ui.Context) {
	p := appPalette(c)
	ui.Column(c).Width(300).FillHeight().Background(p.panel).Border(1, p.border).BorderWidth(0, 1, 0, 0).Children(func() {
		ui.Column(c).FillWidth().Padding(16).Children(func() { a.projectNavigation(c) })
		ui.Row(c).Height(48).FillWidth().Padding(0, 12).Gap(4).AlignItems(ui.Center).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
			for _, tab := range []struct {
				name string
				icon func() *ui.SVG
			}{{"Layers", lucide.Layers}, {"Assets", lucide.Package}, {"Agent", lucide.Sparkles}} {
				tab := tab
				variant := components.ButtonGhost
				active := a.sidebarTab == tab.name || a.sidebarTab == "" && tab.name == "Layers"
				if active {
					variant = components.ButtonSecondary
				}
				components.Button(c, "", variant).Label(tab.name).Height(32).Padding(0, 8).OnClick(func() { a.sidebarTab = tab.name }).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() { components.Icon(c, tab.icon()).Size(14, 14); components.Text(c, tab.name) })
				})
			}
		})
		if a.sidebarTab == "Agent" {
			a.agentView(c)
			a.projectFooter(c)
			return
		}
		if a.sidebarTab == "Assets" {
			ui.Scroll(c.Key("sidebar-content")).Label("Assets and layers").Grow(1).FillWidth().Padding(16).Gap(10).Children(func() {
				a.assets(c)
				a.variables(c)
			})
		} else {
			ui.Column(c.Key("sidebar-layers")).Grow(1).FillWidth().Padding(16, 16, 0).Gap(10).Children(func() { a.layers(c) })
		}
		a.projectFooter(c)
	})
}

// layerEntry is one visible row of the Layers panel.
type layerEntry struct {
	e     *pen.Expanded
	id    string
	depth int
	i     int
}

// layerEntries flattens the expanded tree into the rows the panel shows,
// bottom layer last, skipping the children of collapsed layers.
func (s *session) layerEntries(list []*pen.Expanded) []layerEntry {
	var out []layerEntry
	var walk func(list []*pen.Expanded, depth int)
	walk = func(list []*pen.Expanded, depth int) {
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
			id := s.pathOf(e)
			out = append(out, layerEntry{e, id, depth, i})
			if len(e.Children) > 0 && !s.collapsed[id] {
				walk(e.Children, depth+1)
			}
		}
	}
	walk(list, 0)
	return out
}

func (a *editorApp) layers(c *ui.Context) {
	s := a.sess
	components.Text(c, "LAYERS").FontSize(11).TextColor(appPalette(c).muted).LetterSpacing(.8)
	var list []*pen.Expanded
	if s.enter != "" {
		if e := s.findPath(s.enter); e != nil {
			components.Button(c, "← "+e.Node.Label(), components.ButtonSecondary).OnClick(s.exitEnter)
			list = e.Children
		}
	}
	if list == nil && s.enter == "" {
		list = s.roots
	}
	if len(list) == 0 {
		components.Text(c, "Draw on the canvas to add your first layer.").Wrap().TextColor(appPalette(c).muted)
		return
	}
	// Only the rows in view are built; a large document has thousands.
	entries := s.layerEntries(list)
	a.layerList.Key = func(row int) any { return entries[row].id }
	ui.List(c, &a.layerList, len(entries), func(row int) {
		en := entries[row]
		a.layerRow(c, en.e, en.id, en.depth, en.i)
	}).Label("Layers").Grow(1).FillWidth().Gap(10)
}

func (a *editorApp) assets(c *ui.Context) {
	s := a.sess
	a.systemAssets(c)
	components.Text(c, "COMPONENTS").FontSize(11).LetterSpacing(.8).TextColor(appPalette(c).muted)
	ui.TextInput(c.Key("comp-search"), &a.compSearch).Placeholder("Search components…")
	for _, comp := range s.doc.Components() {
		comp := comp
		if a.compSearch != "" && !strings.Contains(
			strings.ToLower(comp.Label()), strings.ToLower(a.compSearch)) {
			continue
		}
		label := "◇ " + comp.Label()
		el := components.Button(c.Key("comp-"+comp.ID), label, components.ButtonSecondary)
		el.OnClick(func() {
			if sel := s.selectionNodes(); len(sel) == 1 {
				if _, _, ok := s.slotTarget(sel[0]); ok {
					s.insertIntoSlot(comp)
					return
				}
			}
			s.insertInstance(comp, P{100, 100})
		})
		// drag a component onto the canvas to place an instance
		el.Drag("component:" + comp.ID)
	}
	if len(s.doc.Components()) == 0 {
		components.Text(c, "Select layers and “Create component” to start a library.").Wrap()
	}
	components.Button(c, "＋ Starter kit", components.ButtonSecondary).OnClick(s.insertStarterKit)
	// imported libraries: browse + insert their components (LIB-01)
	for _, alias := range slices.Sorted(maps.Keys(s.doc.Imports)) {
		alias := alias
		lib := s.doc.Library(alias)
		if lib == nil {
			continue
		}
		components.Text(c, "Library · "+alias).Bold()
		for _, comp := range lib.Components() {
			comp := comp
			if a.compSearch != "" && !strings.Contains(
				strings.ToLower(comp.Label()), strings.ToLower(a.compSearch)) {
				continue
			}
			id := alias + ":" + comp.ID
			el := components.Button(c.Key("lcomp-"+id), "◇ "+comp.Label(), components.ButtonSecondary)
			el.OnClick(func() { s.insertInstanceID(id, P{100, 100}) })
			el.Drag("component:" + id)
		}
	}

}

func (a *editorApp) variables(c *ui.Context) {
	s := a.sess
	if a.newVarType == "" {
		a.newVarType = "color"
	}
	components.Text(c, "VARIABLES").FontSize(11).LetterSpacing(.8).TextColor(appPalette(c).muted)
	if missing := s.bindingErrors(); len(missing) > 0 {
		components.Text(c, strings.Join(missing, "\n")).Wrap()
	}
	for _, axis := range sortedKeys(s.doc.AvailableThemes()) {
		axis := axis
		values := s.doc.AvailableThemes()[axis]
		if len(values) == 0 {
			continue
		}
		selected := s.doc.DefaultTheme()[axis]
		if selected == "" {
			selected = values[0]
		}
		ui.Column(c.Key("asset-theme-" + axis)).FillWidth().Gap(4).Children(func() {
			components.Text(c, "Theme · "+axis)
			a.catalogueSelect(c, "Canvas theme "+axis, selected, values, func(value string) {
				if s.doc.ThemeOverride == nil {
					s.doc.ThemeOverride = pen.Theme{}
				}
				s.doc.ThemeOverride[axis] = value
				s.refresh()
			})
		})
	}
	for _, name := range slices.Sorted(maps.Keys(s.doc.Variables)) {
		name := name
		ui.Column(c.Key("asset-variable-"+name)).FillWidth().Gap(6).Padding(8).Border(1, appPalette(c).border).Radius(6).Children(func() {
			a.tokenNameField(c, name)
			theme := pen.Theme{}
			for axis, values := range s.doc.AvailableThemes() {
				if len(values) > 0 {
					theme[axis] = s.doc.DefaultTheme()[axis]
					if theme[axis] == "" {
						theme[axis] = values[0]
					}
				}
			}
			a.tokenValueField(c, name, theme, true)
			ui.Row(c).Gap(6).Children(func() {
				components.Button(c, "Duplicate", components.ButtonGhost).Label("Duplicate token " + name).OnClick(func() {
					s.ws.EditSimple("Duplicate variable", func(d *pen.Document) { d.DuplicateVariable(name) })
					s.refresh()
				})
				components.Button(c, "Delete", components.ButtonGhost).Label("Delete token " + name).OnClick(func() {
					s.ws.EditSimple("Delete variable", func(d *pen.Document) { d.DeleteVariable(name) })
					s.refresh()
				})
			})
		})
	}
	ui.Row(c.Key("add-variable")).Gap(6).Children(func() {
		a.catalogueSelect(c, "Variable type", a.newVarType, pen.VariableTypes, func(value string) { a.newVarType = value })
		components.Button(c, "+ Variable", components.ButtonSecondary).OnClick(func() {
			s.ws.EditSimple("Add variable", func(d *pen.Document) {
				d.AddVariable(a.newVarType, map[string]any{"color": "#5646E5", "number": 16., "string": "text", "boolean": true}[a.newVarType])
			})
			s.refresh()
		})
	})
}

func typeGlyph(t string) string {
	switch t {
	case "frame":
		return "▣"
	case "group":
		return "▤"
	case "rectangle":
		return "■"
	case "ellipse":
		return "●"
	case "polygon":
		return "▲"
	case "path":
		return "✎"
	case "text":
		return "T"
	case "note":
		return "✉"
	case "icon":
		return "★"
	case "ref":
		return "◇"
	case "script":
		return "ƒ"
	case "browser":
		return "🌐"
	}
	return "·"
}

// layerRow renders one Layers-tree row: disclosure, icon, name,
// visibility toggle, selection, inline rename, drag reorder/reparent
// and a context menu (EDIT-03).
func (a *editorApp) layerRow(c *ui.Context, e *pen.Expanded, id string, depth, i int) {
	s := a.sess
	sel := false
	for _, x := range s.sel {
		if x == id {
			sel = true
		}
	}
	hidden := !e.Node.BoolOr("enabled", true)
	row := ui.Row(c.Key("layer-"+id)).MinHeight(30).Gap(3).AlignItems(ui.Center).FillWidth().
		Padding(2, 4, 2, float32(4+depth*12)).Radius(4)
	if sel {
		row.Background(appPalette(c).selected)
	}
	if id == s.enter {
		row.Background(appPalette(c).accent.Alpha(.32))
	}
	if hidden {
		row.Opacity(0.45)
	}
	row.Children(func() {
		if len(e.Children) > 0 {
			arrow, label := lucide.ChevronDown(), "Collapse "+e.Node.Label()
			if s.collapsed[id] {
				arrow, label = lucide.ChevronRight(), "Expand "+e.Node.Label()
			}
			ar := components.IconButton(c, arrow, label, components.IconButtonCompact)
			if ar.Clicked() {
				s.collapsed[id] = !s.collapsed[id]
			}
		} else {
			ui.Box(c).Width(20)
		}
		if s.renaming == id {
			ti := ui.TextInput(c.Key("rename-"+id), &s.renameBuf).Grow(1)
			if ti.Submitted() {
				s.renameTo(e)
			}
		} else {
			glyph := typeGlyph(e.Node.Type)
			if e.Node.Reusable() {
				glyph = "◆"
			}
			name := glyph + " " + e.Node.Label()
			lbl := components.Button(c, "", components.ButtonGhost).Label("Select layer " + e.Node.Label()).Grow(1).Padding(0).Height(24)
			lbl.Children(func() {
				ui.Row(c).FillWidth().Children(func() { components.Text(c, name).SingleLine() })
			})
			if lbl.Clicked() {
				if sel && len(e.Children) > 0 {
					s.enterNode(e)
					return
				}
				s.sel = []string{id}
			}
			if lbl.DoubleClicked() {
				s.renaming = id
				s.renameBuf = e.Node.Label()
			}
		}
		eye, label := lucide.Eye(), "Hide layer "+e.Node.Label()
		if hidden {
			eye, label = lucide.EyeOff(), "Show layer "+e.Node.Label()
		}
		eb := components.IconButton(c, eye, label, components.IconButtonCompact)
		if eb.Clicked() {
			s.setProp(e, "enabled", hidden)
		}
	})
	row.Drag(id)
	if from, ok := ui.Drop[string](row); ok {
		s.dropOnLayer(e, from, false)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item("Rename").Chosen() {
			s.renaming = id
			s.renameBuf = e.Node.Label()
		}
		if len(e.Children) > 0 && m.Item("Enter").Chosen() {
			s.enterNode(e)
		}
		if m.Item("Duplicate").Chosen() {
			s.sel = []string{id}
			s.duplicate()
		}
		if m.Item(hiddenText(hidden)).Chosen() {
			s.setProp(e, "enabled", hidden)
		}
		m.Separator()
		if m.Item("Group").Chosen() {
			s.sel = []string{id}
			s.groupSelection()
		}
		if m.Item("Delete").Chosen() {
			s.sel = []string{id}
			s.deleteSelection()
		}
	})
}

func hiddenText(hidden bool) string {
	if hidden {
		return "Show"
	}
	return "Hide"
}

// renameTo commits an inline layer rename.
func (s *session) renameTo(e *pen.Expanded) {
	name := strings.TrimSpace(s.renameBuf)
	s.renaming = ""
	if name == "" {
		return
	}
	s.ws.EditSimple("Rename", func(d *pen.Document) {
		s.setProp(e, "name", name)
	})
}

// dropOnLayer reparents the dragged row onto/into the drop target:
// containers take it as their last child, other nodes as a sibling
// after them (EDIT-03 reordering and reparenting).
func (s *session) dropOnLayer(target *pen.Expanded, fromPath string, after bool) {
	from := s.findPath(fromPath)
	if from == nil || from == target {
		return
	}
	fn := s.docNode(from)
	tn := s.docNode(target)
	if fn == nil || tn == nil {
		return
	}
	// don't drop into own descendant
	for p := tn; p != nil; p = p.Parent() {
		if p == fn {
			return
		}
	}
	var parent *pen.Node
	idx := 0
	if (tn.Type == "frame" || tn.Type == "group") && !after {
		parent, idx = tn, len(tn.Children)
	} else {
		parent, idx = tn.Parent(), tn.Index()+1
	}
	if parent == fn.Parent() && idx > fn.Index() {
		idx--
	}
	if err := s.ws.MoveNode(fn, parent, idx, "Move layer"); err != nil {
		s.status = err.Error()
	}
}

func (a *editorApp) canvas(c *ui.Context) {
	ui.Column(c).Grow(1).FillHeight().Clip().Children(func() {
		el := ui.Column(c).Grow(1).FillHeight().Background(appPalette(c).canvas).Clip().
			Draw(func(p *ui.Painter, r ui.Rect) { a.drawCanvas(p, r) }).
			HandleInput(func(ev ui.InputEvent) bool { return a.canvasInput(c, ev) }).
			Focusable().
			Label("Design canvas")
		// dropping a dragged component inserts an instance at the point
		if v, ok := ui.Drop[string](el); ok && strings.HasPrefix(v, "component:") {
			id := strings.TrimPrefix(v, "component:")
			if a.sess.doc.Reusable(id) != nil {
				at := P{60, 60}
				if px, py, inside := el.PointerPosition(); inside {
					at = a.sess.toDoc(P{float64(px), float64(py)})
				}
				a.sess.insertInstanceID(id, at)
			}
		}
		p := appPalette(c)
		ui.Row(c).Absolute().Right(16).Bottom(16).Height(40).Padding(3).Gap(2).AlignItems(ui.Center).Background(p.panel).Border(1, p.border).Radius(10).Children(func() {
			components.IconButton(c, lucide.Minus(), "Zoom out", components.IconButtonPlain).OnClick(func() { a.sess.zoomAt(P{a.sess.viewW / 2, a.sess.viewH / 2}, 1/1.25) })
			components.Button(c, fmt.Sprintf("%.0f%%", a.sess.zoom*100), components.ButtonGhost).Width(58).Height(32).Padding(0).Label("Zoom level").PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("100%").Chosen() {
					a.sess.zoomAt(P{a.sess.viewW / 2, a.sess.viewH / 2}, 1/a.sess.zoom)
				}
				if m.Item("Fit all").Chosen() {
					a.sess.zoomFitAll()
				}
				if m.Item("Fit selection").Disabled(len(a.sess.sel) == 0).Chosen() {
					a.sess.zoomFitSel()
				}
			})
			components.IconButton(c, lucide.Plus(), "Zoom in", components.IconButtonPlain).OnClick(func() { a.sess.zoomAt(P{a.sess.viewW / 2, a.sess.viewH / 2}, 1.25) })
		})
		if a.sess.textEdit != "" {
			a.textEditOverlay(c, el)
		}
	})
}

// textEditOverlay floats a live text editor over the edited node
// (DRAW-02). Edits write through on every keystroke, coalesced.
func (a *editorApp) textEditOverlay(c *ui.Context, canvasEl ui.Element) {
	s := a.sess
	e := s.findPath(s.textEdit)
	if e == nil {
		s.commitTextEdit()
		return
	}
	box, ok := s.boxes[e]
	if !ok {
		return
	}
	cb := canvasEl.Bounds()
	sr := s.scrRect(box)
	fs := propNum(s, e, "fontSize") * s.zoom
	if fs <= 0 {
		fs = 16 * s.zoom
	}
	ui.Overlay(c, func() {
		ui.TextArea(c.Key("textedit-"+s.textEdit), &s.textBuf).
			Absolute().Left(cb.X + sr.X).Top(cb.Y + sr.Y).
			Width(maxf(80, sr.W+12)).Height(maxf(float32(fs)*1.6, sr.H+12)).
			Font(propStr(s, e, "fontFamily")).FontSize(float32(fs)).
			Focus().
			OnChange(s.liveTextEdit).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					s.commitTextEdit()
					return true
				}
				return false
			})
	})
}

func (a *editorApp) drawCanvas(p *ui.Painter, r ui.Rect) {
	s := a.sess
	pen.TextMeasure = canvasMeasurer{p}
	s.viewW, s.viewH = float64(r.W), float64(r.H)
	s.refreshForCanvas()

	p.Clip(r, 0, func() {
		// pixel grid at high zoom (⌘')
		if appPrefs.PixelGrid && s.zoom >= 4 {
			gx := mathMod(s.panX, s.zoom)
			gy := mathMod(s.panY, s.zoom)
			line := ui.RGBA(60, 64, 74, 0.14)
			for x := float32(gx); x < r.W; x += float32(s.zoom) {
				p.Line(r.X+x, r.Y, r.X+x, r.Y+r.H, 1, line)
			}
			for y := float32(gy); y < r.H; y += float32(s.zoom) {
				p.Line(r.X, r.Y+y, r.X+r.W, r.Y+y, 1, line)
			}
		}

		// SLIDE-01: presentation mode fits the current slide.
		if e := s.presentSlide(); e != nil {
			b, ok := s.boxes[e]
			if ok {
				scale := math.Min(float64(r.W)/b.W, float64(r.H)/b.H) * 0.9
				ox := float64(r.X) + (float64(r.W)-b.W*scale)/2 - b.X*scale
				oy := float64(r.Y) + (float64(r.H)-b.H*scale)/2 - b.Y*scale
				p.Fill(r, ui.RGBA(0, 0, 0, 1), 0)
				p.Transform(ui.Scaling(float32(scale), float32(scale)).Then(ui.Translation(float32(ox), float32(oy))), 0, 0, func() {
					renderDocument(s.doc, p, s.boxes, []*pen.Expanded{e}, canvasMeasurer{p}, s.images, scale)
				})
			}
			return
		}

		p.Transform(ui.Scaling(float32(s.zoom), float32(s.zoom)).Then(ui.Translation(r.X+float32(s.panX), r.Y+float32(s.panY))), 0, 0, func() {
			view := pen.Rect{X: -s.panX / s.zoom, Y: -s.panY / s.zoom, W: float64(r.W) / s.zoom, H: float64(r.H) / s.zoom}
			renderVisible(s.doc, p, s.boxes, s.roots, canvasMeasurer{p}, s.images, s.zoom, &view)
		})

		p.Transform(ui.Translation(r.X, r.Y), 0, 0, func() { a.drawChrome(p, ui.Rect{W: r.W, H: r.H}) })
	})
}

func mathMod(v, m float64) float64 {
	v = math.Mod(v, m)
	if v < 0 {
		v += m
	}
	return v
}

// drawChrome paints selection outlines, handles, marquee and guides in
// screen space.
func (a *editorApp) drawChrome(p *ui.Painter, r ui.Rect) {
	s := a.sess
	accent := ui.Hex("#087CFA")
	for _, e := range s.roots {
		if e.Node.Type == "frame" && !e.Node.Reusable() {
			if b, ok := s.boxes[e]; ok {
				r2 := s.scrRect(b)
				p.RichText(r2.X, r2.Y-20, maxf(r2.W, 80), ui.Span{Text: e.Node.Label(), Size: 11, Font: "Inter", Color: ui.Hex("#5F636B")})
			}
		}
	}

	if s.enter != "" {
		if e := s.findPath(s.enter); e != nil {
			if b, ok := s.boxes[e]; ok {
				p.Stroke(s.scrRect(b), ui.RGBA(8, 124, 250, 0.5490), 0, 2)
			}
		}
	}
	// component origins and instances get a violet identity (COMP-01)
	violet := ui.RGB(160, 80, 220)
	var markOrigin func(list []*pen.Expanded)
	markOrigin = func(list []*pen.Expanded) {
		for _, e := range list {
			if e.Node.Reusable() {
				if b, ok := s.boxes[e]; ok {
					r2 := s.scrRect(b)
					p.StrokeDashed(r2, ui.RGBA(160, 80, 220, 0.6275), 0, 1)
					p.RichText(r2.X, r2.Y-15, r2.W+60, ui.Span{Text: "◆ " + e.Node.Label(), Size: 11, Color: violet})
				}
			}
			markOrigin(e.Children)
		}
	}
	markOrigin(s.roots)
	// slot affordances: empty containers inside instances invite drops
	if s.pathEdit == "" {
		var slots func(list []*pen.Expanded)
		slots = func(list []*pen.Expanded) {
			for _, e := range list {
				if _, _, ok := s.slotTarget(e); ok {
					if b, ok2 := s.boxes[e]; ok2 {
						r2 := s.scrRect(b)
						p.StrokeDashed(r2, ui.RGBA(160, 80, 220, 0.5490), 0, 1)
						p.RichText(r2.X+r2.W/2-5, r2.Y+r2.H/2-9, 20, ui.Span{Text: "+", Size: 16, Color: ui.RGBA(160, 80, 220, 0.7843)})
					}
				}
				slots(e.Children)
			}
		}
		slots(s.roots)
	}
	for _, e := range s.selectionNodes() {
		if b, ok := s.boxes[e]; ok {
			col := accent
			if e.Node.Type == "ref" || e.Node.Reusable() {
				col = violet
			}
			if c := s.xchainOf(e); !c.identity() {
				// a rotated node is outlined where it is drawn
				q := c.quad(b)
				outline := make([][2]float32, 0, 5)
				for i := 0; i < 5; i++ {
					pt := s.toScreen(q[i%4])
					outline = append(outline, [2]float32{float32(pt.X), float32(pt.Y)})
				}
				p.StrokePolyline(outline, 1.5, col)
				continue
			}
			p.Stroke(s.scrRect(b), col, 0, 1.5)
		}
	}
	s.drawFillChrome(p)
	// handles on the union box, or on the drawn shape of a lone rotated node
	if handles, ok := s.handlePoints(); ok {
		for _, hx := range handles {
			p.Fill(ui.Rect{X: float32(hx.X) - 3.5, Y: float32(hx.Y) - 3.5, W: 7, H: 7}, ui.RGB(255, 255, 255), 1)
			p.Stroke(ui.Rect{X: float32(hx.X) - 3.5, Y: float32(hx.Y) - 3.5, W: 7, H: 7}, accent, 1, 1)
		}
	}
	if s.drag == nil {
		a.drawHoverDistances(p)
	}
	if g := s.drag; g != nil {
		for _, mk := range g.spacing {
			s.drawSpacingMark(p, mk, spacingPink)
		}
		for _, gd := range g.guides {
			if gd.vertical {
				x := gd.at*s.zoom + s.panX
				p.Line(r.X+float32(x), r.Y+float32(gd.from*s.zoom+s.panY), r.X+float32(x), r.Y+float32(gd.to*s.zoom+s.panY), 1, ui.RGB(240, 80, 120))
			} else {
				y := gd.at*s.zoom + s.panY
				p.Line(r.X+float32(gd.from*s.zoom+s.panX), r.Y+float32(y), r.X+float32(gd.to*s.zoom+s.panX), r.Y+float32(y), 1, ui.RGB(240, 80, 120))
			}
		}
		if g.kind == "marquee" {
			mr := pen.Rect{
				X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
				W: abs64(g.last.X - g.start.X), H: abs64(g.last.Y - g.start.Y),
			}
			mr2 := s.scrRect(mr)
			p.Fill(mr2, ui.RGBA(8, 124, 250, 0.1176), 0)
			p.Stroke(mr2, ui.RGBA(8, 124, 250, 0.6275), 0, 1)
		}
		if g.kind == "draw" && g.drawR.W > 0 {
			p.StrokeDashed(s.scrRect(g.drawR), accent, 0, 1)
		}
	}

	// pen-tool in-progress path
	if len(s.penPts) > 0 {
		a.drawPenChrome(p, s.penPts, s.penClosed, -1)
	}
	// node-edit mode: editable points + handles
	if s.pathEdit != "" {
		a.drawPenChrome(p, s.editPts, s.editClosed, s.editSel)
	}
}

// drawPenChrome strokes a pen-point path and draws its anchors and
// bezier handles (screen space).
func (a *editorApp) drawPenChrome(p *ui.Painter, pts []penPoint, closed bool, sel int) {
	s := a.sess
	accent := ui.Hex("#087CFA")
	sp := func(pt P) (float32, float32) {
		return float32(pt.X*s.zoom + s.panX), float32(pt.Y*s.zoom + s.panY)
	}
	if len(pts) > 1 {
		b := penBounds(pts)
		if g, err := parseSVGPath(penGeometry(pts, closed, b.X, b.Y)); err == nil {
			path := g.Path(float32(b.X*s.zoom+s.panX), float32(b.Y*s.zoom+s.panY), float32(s.zoom), float32(s.zoom))
			p.StrokePath(path, 1.5, ui.RGBA(8, 124, 250, 0.7843))
		}
	}
	for i, pt := range pts {
		px, py := sp(pt.P)
		for _, h := range [2]*P{pt.C1, pt.C2} {
			if h == nil {
				continue
			}
			hx, hy := sp(*h)
			p.Line(px, py, hx, hy, 1, ui.RGBA(8, 124, 250, 0.4706))
			p.Fill(ui.Rect{X: hx - 3, Y: hy - 3, W: 6, H: 6}, ui.RGB(255, 255, 255), 3)
			p.Stroke(ui.Rect{X: hx - 3, Y: hy - 3, W: 6, H: 6}, accent, 3, 1)
		}
		fill := ui.RGB(255, 255, 255)
		if i == sel || i == 0 && len(pts) > 2 && s.tool == toolPen {
			fill = accent
		}
		p.Fill(ui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, fill, 1)
		p.Stroke(ui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, accent, 1, 1.5)
	}
}

func abs64(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func (a *editorApp) canvasInput(c *ui.Context, ev ui.InputEvent) bool {
	s := a.sess
	switch ev.Kind {
	case ui.InputScroll:
		// ⌘/Ctrl+scroll always zooms; WheelZoom makes bare scroll zoom
		// too. Shift turns vertical scroll into horizontal pan.
		if ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0 || appPrefs.WheelZoom {
			f := math.Exp(-float64(ev.DY) * 0.002)
			if appPrefs.InvertWheel {
				f = 1 / f
			}
			s.zoomAt(evPt(ev), f)
		} else if ev.Mods&ui.Shift != 0 {
			s.panX -= float64(ev.DY)
		} else {
			s.panX -= float64(ev.DX)
			s.panY -= float64(ev.DY)
		}
		return true
	case ui.InputZoom:
		s.zoomAt(evPt(ev), float64(ev.Scale))
		return true
	case ui.InputPointerDown:
		if ev.Button == 2 || ev.Button == 1 {
			s.drag = &gesture{kind: "pan", screen: evPt(ev)}
			return true
		}
		if ev.Button != 0 {
			return false
		}
		s.press(evPt(ev), ev)
		return true
	case ui.InputPointerMove:
		if s.drag != nil {
			s.dragMove(evPt(ev), ev)
			return true
		}
		return s.trackHover(evPt(ev), ev.Mods&ui.Alt != 0)
	case ui.InputPointerUp:
		s.drop(evPt(ev), ev)
		return true
	case ui.InputKeyDown:
		if ev.Key == ui.KeySpace && !ev.Repeat {
			s.spaceDown = true
			return true
		}
		s.trackHover(s.hoverPt, ev.Mods&ui.Alt != 0)
		return s.key(c, ev)
	case ui.InputKeyUp:
		if ev.Key == ui.KeySpace {
			s.spaceDown = false
			return true
		}
		return s.trackHover(s.hoverPt, ev.Mods&ui.Alt != 0)
	}
	return false
}

// ---------- inspector ----------

func (a *editorApp) inspector(c *ui.Context) {
	s := a.sess
	p := appPalette(c)
	ui.Column(c).Width(288).FillHeight().Background(p.panel).Border(1, p.border).BorderWidth(0, 0, 0, 1).Children(func() {
		ui.Row(c).FillWidth().Height(48).Padding(0, 16).AlignItems(ui.Center).Children(func() {
			title := "DESIGN"
			if a.inspectorSettings {
				title = "EDITOR SETTINGS"
			}
			components.Text(c, title).FontSize(11).LetterSpacing(.8).TextColor(p.muted).Grow(1)
			components.IconButton(c, lucide.Settings2(), "Editor settings", components.IconButtonCompact).OnClick(func() { a.inspectorSettings = !a.inspectorSettings })
		})
		ui.Scroll(c.Key("inspector-content")).Grow(1).FillWidth().Padding(16).Gap(12).Children(func() {
			if a.inspectorSettings {
				a.settingsSection(c)
				return
			}
			a.checksSection(c)
			sel := s.selectionNodes()
			if len(sel) == 0 {
				components.Text(c, "Select a layer to edit its properties.").Wrap().TextColor(p.muted)
				a.docInspector(c)
			} else if len(sel) > 1 {
				components.Text(c, fmt.Sprintf("%d layers selected", len(sel)))
				a.multiActions(c)
			} else {
				a.nodeInspector(c, sel[0])
			}
		})
		if a.inspectorSettings {
			return
		}
		ui.Column(c).FillWidth().Height(206).Padding(16).Gap(8).Border(1, p.border).BorderWidth(1, 0, 0, 0).Children(func() {
			components.Text(c, "ACTIONS").FontSize(11).LetterSpacing(.8).TextColor(p.muted)
			a.exportButtons(c)
			a.importButtons(c)
			components.Button(c, "Document actions…", components.ButtonSecondary).FillWidth().Height(32).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("New browser node").Chosen() {
					a.newBrowserNode()
				}
				if m.Item("Save copy as .lib.pen").Chosen() {
					a.saveLibrary()
				}
			})
		})
		ui.Column(c).FillWidth().HeightPercent(35.4).MinHeight(145).MaxHeight(276).Padding(16).Gap(14).Border(1, p.border).BorderWidth(1, 0, 0, 0).Children(func() {
			components.Text(c, "EDITOR SETTINGS").FontSize(11).LetterSpacing(.8).TextColor(p.muted)
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				components.Text(c, "Nudge step").TextColor(p.muted).Grow(1)
				components.NumberInput(c.Key("compact-nudge"), &appPrefs.NudgeSmall, .1, 100, .5).Width(66).Label("Nudge step").OnChange(func() { appPrefs.save() })
				components.NumberInput(c.Key("compact-nudge-big"), &appPrefs.NudgeBig, 1, 200, 1).Width(66).Label("Shift nudge step").OnChange(func() { appPrefs.save() })
			})
			ui.Spacer(c).Grow(1)
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				components.Text(c, "Theme").Grow(1).TextColor(p.muted)
				ap := appPrefs.Appearance
				ui.Select(c.Key("compact-appearance"), &ap, []string{"system", "light", "dark"}).Width(130).Label("Theme").OnChange(func() { setAppearance(ap) })
			})
		})
	})
}

// docInspector shows document-level info when nothing is selected.
func (a *editorApp) docInspector(c *ui.Context) {
	s := a.sess
	if len(s.doc.Imports) > 0 {
		components.Text(c, "IMPORTS").Bold()
		for _, im := range s.doc.Imports {
			components.Text(c, im)
		}
	}
	libErrs := s.doc.LibErrors()
	for _, alias := range slices.Sorted(maps.Keys(libErrs)) {
		components.Text(c, "Library "+alias+": "+libErrs[alias].Error()).Wrap()
	}
	a.missingFontsSection(c)
	if missing := missingDependencies(s.doc, s.roots, s.images); len(missing) > 0 {
		components.Text(c, "MISSING DEPENDENCIES").Bold()
		for _, m := range missing {
			components.Text(c, m).Wrap()
		}
	}
}

func (a *editorApp) newBrowserNode() {
	s := a.sess
	s.ws.EditSimple("New browser node", func(d *pen.Document) {
		d.AddChild(s.drawParent(), &pen.Node{Type: "browser", ID: d.NewID("browser"), Props: map[string]any{
			"name": "Browser", "x": 80.0, "y": 80.0, "width": 800.0, "height": 600.0,
			"url": "https://example.com/", "zoom": 1.0, "scrollX": 0.0, "scrollY": 0.0,
			"cornerRadius": 12.0, "stroke": "#202430", "strokeWidth": 1.0,
		}})
	})
	s.refresh()
}

func (a *editorApp) saveLibrary() {
	s := a.sess
	data, err := s.doc.Bytes()
	if err != nil {
		s.status = err.Error()
		return
	}
	go func() {
		defer errreport.Recover()
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title: "Save library", DefaultPath: "library.lib.pen",
		})
		if err != nil || path == "" {
			return
		}
		if !strings.HasSuffix(path, ".pen") {
			path += ".lib.pen"
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return
		}
	}()
}

// settingsSection holds the app-level editor preferences (stored in
// prefs.json, not in the document) — EDIT-04.
func (a *editorApp) settingsSection(c *ui.Context) {
	components.Text(c, "EDITOR SETTINGS").Bold()
	components.NumberInput(c, &appPrefs.NudgeSmall, 0.1, 100, 0.5).Label("Nudge (px)").OnChange(func() { appPrefs.save() })
	components.NumberInput(c, &appPrefs.NudgeBig, 1, 200, 1).Label("Shift-nudge (px)").OnChange(func() { appPrefs.save() })
	components.Checkbox(c, &appPrefs.WheelZoom, "Scroll to zoom").OnChange(func() { appPrefs.save() })
	components.Checkbox(c, &appPrefs.InvertWheel, "Invert zoom direction").OnChange(func() { appPrefs.save() })
	components.Checkbox(c, &appPrefs.SnapPixel, "Snap to pixel").OnChange(func() { appPrefs.save() })
	components.Checkbox(c, &appPrefs.PixelGrid, "Pixel grid (⌘')").OnChange(func() { appPrefs.save() })
	components.Checkbox(c, &appPrefs.ReduceMotion, "Reduce motion").OnChange(func() { appPrefs.save() })
	ap := appPrefs.Appearance
	ui.Select(c.Key("pref-appearance"), &ap, []string{"system", "light", "dark"}).OnChange(func() {
		setAppearance(ap)
	})
}

func (a *editorApp) multiActions(c *ui.Context) {
	s := a.sess
	components.Button(c, "Group (⌘G)", components.ButtonSecondary).OnClick(s.groupSelection)
	components.Button(c, "Create component", components.ButtonSecondary).OnClick(s.createComponent)
	components.Button(c, "Duplicate (⌘D)", components.ButtonSecondary).OnClick(s.duplicate)
	components.Button(c, "Delete", components.ButtonSecondary).OnClick(s.deleteSelection)
}

// propField reads the effective prop value for editing.
func propStr(s *session, e *pen.Expanded, key string) string {
	v, ok := s.doc.EvalStr(e.Node, key, s.themeOf(e))
	if !ok {
		if raw, ok2 := e.Node.Props[key]; ok2 {
			if ss, ok3 := raw.(string); ok3 {
				return ss
			}
		}
		return ""
	}
	return v
}

func propNum(s *session, e *pen.Expanded, key string) float64 {
	v, _ := s.doc.EvalNum(e.Node, key, s.themeOf(e))
	return v
}

func (a *editorApp) numField(c *ui.Context, e *pen.Expanded, key, label string, lo, hi float64) {
	a.inspectorField(c, e, key, label, "number", lo, hi)
}

func (a *editorApp) strField(c *ui.Context, e *pen.Expanded, key, label string) {
	a.inspectorField(c, e, key, label, "string", 0, 0)
}

func (a *editorApp) colorField(c *ui.Context, e *pen.Expanded, key, label string) {
	a.inspectorField(c, e, key, label, "color", 0, 0)
}

func (a *editorApp) nodeInspector(c *ui.Context, e *pen.Expanded) {
	s := a.sess
	n := e.Node

	components.Text(c, strings.ToUpper(n.Type)+"  ·  "+s.pathOf(e)).Wrap()

	// name
	a.strField(c, e, "name", "Name")

	// instance info
	if ref, path := s.refOwner(e); ref != nil {
		components.Text(c, "◇ Instance of "+ref.Str("ref")).Wrap()
		if path != "" {
			components.Text(c, "Descendant "+path+" — edits write overrides").Wrap()
		}
	}
	if _, path, ok := s.slotTarget(e); ok {
		components.Text(c, "SLOT · "+path).Bold()
		components.Text(c, "Insert a component or paste into this slot.").Wrap()
		for _, comp := range s.doc.Components() {
			comp := comp
			components.Button(c.Key("slot-"+comp.ID), "◇ "+comp.Label(), components.ButtonSecondary).OnClick(func() {
				s.insertIntoSlot(comp)
			})
		}
	}
	if ref, path := s.refOwner(e); ref != nil && path == "" {
		components.Text(c, "Target: "+ref.Str("ref")).Wrap()
		components.Button(c, "Go to component", components.ButtonSecondary).OnClick(s.goToComponent)
		components.Button(c, "Detach instance", components.ButtonSecondary).OnClick(s.detachInstance)
	}

	if n.Type == "icon" {
		a.iconPicker(c, e)
	}

	// geometry
	ui.Row(c).Gap(8).Children(func() {
		a.numField(c, e, "x", "X", -1e6, 1e6)
		a.numField(c, e, "y", "Y", -1e6, 1e6)
	})
	ui.Row(c).Gap(8).Children(func() {
		a.numField(c, e, "width", "W", 0, 1e6)
		a.numField(c, e, "height", "H", 0, 1e6)
	})
	a.numField(c, e, "rotation", "°", -360, 360)
	a.numField(c, e, "opacity", "Opacity", 0, 1)

	// appearance
	if hasFillList(e) {
		a.fillSection(c, e)
	} else if n.Type == "icon" {
		a.colorField(c, e, "fill", "Fill")
	}
	a.colorField(c, e, "stroke", "Stroke")
	a.numField(c, e, "strokeWidth", "Border", 0, 200)
	a.numField(c, e, "cornerRadius", "Radius", 0, 500)
	a.effectSection(c, e)

	// text props
	if n.Type == "text" || n.Type == "note" {
		components.Text(c, "TEXT").Bold()
		a.strField(c, e, "content", "Content")
		a.strField(c, e, "fontFamily", "Font")
		a.missingFontNote(c, e)
		a.numField(c, e, "fontWeight", "Weight", 1, 1000)
		a.strField(c, e, "fontStyle", "Style")
		a.numField(c, e, "fontSize", "Size", 1, 400)
		a.numField(c, e, "letterSpacing", "Spacing", -20, 100)
		a.colorField(c, e, "fill", "Color")
		align := propStr(s, e, "textAlign")
		ui.Select(c.Key("ta-"+s.pathOf(e)), &align, []string{"", "left", "center", "right", "justify"}).OnChange(func() {
			s.ws.EditSimple("Set align", func(d *pen.Document) { s.setProp(e, "textAlign", align) })
		})
		growth := propStr(s, e, "textGrowth")
		ui.Select(c.Key("tg-"+s.pathOf(e)), &growth, []string{"", "auto", "fixed-width", "fixed-width-height"}).OnChange(func() {
			s.ws.EditSimple("Set growth", func(d *pen.Document) { s.setProp(e, "textGrowth", growth) })
		})
	}
	if n.Type == "note" {
		a.colorField(c, e, "color", "Note color")
	}
	if n.Type == "polygon" {
		a.numField(c, e, "polygonCount", "Sides", 3, 24)
	}
	if n.Type == "path" {
		components.Button(c, "Edit points", components.ButtonSecondary).OnClick(func() { s.enterPathEdit(e) })
	}

	// browser node: persisted live-page state + live window (IO-03/07)
	if n.Type == "browser" {
		components.Text(c, "BROWSER").Bold()
		a.strField(c, e, "url", "URL")
		a.numField(c, e, "zoom", "Zoom", 0.25, 4)
		ui.Row(c).Gap(4).Children(func() {
			for _, d := range [][3]float64{{1280, 800, 0}, {768, 1024, 0}, {390, 844, 0}} {
				label := map[float64]string{1280: "Desktop", 768: "Tablet", 390: "Phone"}[d[0]]
				w, h := d[0], d[1]
				components.Button(c.Key("dev-"+label), label, components.ButtonSecondary).OnClick(func() {
					s.SetBrowserDevice(e, w, h)
				})
			}
		})
		components.Button(c, "Open live view", components.ButtonSecondary).OnClick(func() {
			s.OpenBrowserWindow(e)
		})
		if p := s.BrowserPage(e); p != nil {
			components.Button(c, "Import page as layers", components.ButtonSecondary).OnClick(func() {
				a.importNodePage(p, e)
			})
			components.Text(c, "Live: "+p.URL()).Wrap()
		}
	}

	// script node: typed inputs, errors, convert (SCRIPT-01..03)
	if n.Type == "script" {
		components.Text(c, "SCRIPT").Bold()
		a.strField(c, e, "scriptUri", "File")
		r := s.doc.RunScript(n)
		if r.Err != nil {
			components.Text(c, "Error: "+r.Err.Error()).Wrap()
		}
		for _, in := range r.Inputs {
			in := in
			cur, _ := n.Props["inputs"]
			m, _ := cur.(map[string]any)
			v := in.Def
			if m != nil {
				if x, ok := m[in.Name]; ok {
					v = x
				}
			}
			setInput := func(x any) {
				s.ws.EditSimple("Set input", func(d *pen.Document) {
					mm := map[string]any{}
					if m != nil {
						for k, val := range m {
							mm[k] = val
						}
					}
					mm[in.Name] = x
					n.Set("inputs", mm)
				})
				s.refresh()
			}
			switch in.Type {
			case "number":
				f, _ := v.(float64)
				ui.NumberInput(c.Key("si-"+in.Name), &f, -1e9, 1e9, 1).OnChange(func() { setInput(f) })
			case "boolean":
				b, _ := v.(bool)
				ui.Checkbox(c.Key("si-"+in.Name), &b, in.Name).OnChange(func() { setInput(b) })
			default:
				str, _ := v.(string)
				ui.TextInput(c.Key("si-"+in.Name), &str).Placeholder(in.Name).OnChange(func() { setInput(str) })
			}
			if in.Desc != "" {
				components.Text(c, in.Name+" — "+in.Desc).Wrap()
			}
		}
		components.Button(c, "Convert to layers", components.ButtonSecondary).OnClick(func() {
			if err := s.ws.ConvertScript(e.Node); err != nil {
				s.status = err.Error()
			} else {
				s.refresh()
			}
		})
	}

	// container layout
	if n.Type == "frame" || n.Type == "group" {
		components.Text(c, "LAYOUT").Bold()
		cur := propStr(s, e, "layout")
		if cur == "" {
			cur = "none"
		}
		ui.Select(c.Key("lay-"+s.pathOf(e)), &cur, []string{"none", "horizontal", "vertical"}).OnChange(func() {
			s.ws.EditSimple("Set layout", func(d *pen.Document) { s.setProp(e, "layout", cur) })
		})
		a.numField(c, e, "gap", "Gap", 0, 400)
		a.numField(c, e, "padding", "Padding", 0, 400)
	}
	clip := n.BoolOr("clip", false)
	ui.Checkbox(c, &clip, "Clip content").OnChange(func() {
		s.ws.EditSimple("Set clip", func(d *pen.Document) { s.setProp(e, "clip", clip) })
	})
	enabled := n.BoolOr("enabled", true)
	ui.Checkbox(c, &enabled, "Visible").OnChange(func() {
		s.ws.EditSimple("Set visible", func(d *pen.Document) { s.setProp(e, "enabled", enabled) })
	})

	// actions
	components.Text(c, "ACTIONS").Bold()
	a.multiActions(c)
}

// exportButtons offers per-format export of the current selection
// (IO-04/05).
func (a *editorApp) exportButtons(c *ui.Context) {
	s := a.sess
	components.Button(c, "Export…", components.ButtonSecondary).FillWidth().Height(32).PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("Export token JSON…").Chosen() {
			a.beginTokenExport()
		}
		export := func(m *ui.Menu, label, def string, fn func(string) error) {
			if m.Item(label).Chosen() {
				go func() {
					defer errreport.Recover()
					path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: label, DefaultPath: def})
					if err == nil && path != "" {
						if err := fn(path); err != nil {
							reportError(err)
						}
					}
				}()
			}
		}
		export(m, "Export PNG", "export.png", func(p string) error { return s.ExportImage(p, 2) })
		export(m, "Export JPEG", "export.jpg", func(p string) error { return s.ExportImage(p, 2) })
		export(m, "Export WEBP", "export.webp", func(p string) error { return s.ExportImage(p, 2) })
		export(m, "Export PDF", "export.pdf", func(p string) error { return s.ExportImage(p, 2) })
		export(m, "Export SVG", "export.svg", s.ExportSVG)
		m.Submenu("Export HTML", func(m *ui.Menu) { a.htmlExportMenu(m) })
		m.Separator()
		m.Submenu("Export selection as ZIP", func(m *ui.Menu) {
			for _, f := range []string{"png", "jpg", "webp", "svg"} {
				export(m, "Each layer as "+strings.ToUpper(f), "export.zip", func(p string) error { return s.ExportSelectionZip(p, f, 2) })
			}
		})
		export(m, "Export selection as PDF", "export.pdf", func(p string) error { return s.ExportSelectionPDF(p, 2) })
		export(m, "Export slides as PDF", "slides.pdf", func(p string) error { return s.ExportSlidesPDF(p, 2) })
		export(m, "Export slides ZIP", "slides.zip", func(p string) error { return s.ExportSlides(p, 2) })
	})
	components.Button(c, "Present (F5)", components.ButtonSecondary).FillWidth().Height(32).OnClick(s.startPresent)
}

// htmlExportMenu lists the HTML export choices: plain CSS or Tailwind, as one
// file or a project folder, with images embedded or copied beside the page.
func (a *editorApp) htmlExportMenu(m *ui.Menu) {
	s := a.sess
	assets := assetsEmbed
	if s.htmlFiles {
		assets = assetsFiles
	}
	for _, c := range []struct {
		label string
		opts  htmlOptions
	}{
		{"Plain CSS file…", htmlOptions{Mode: htmlPlain, Scaffold: scaffoldSingle}},
		{"Tailwind file…", htmlOptions{Mode: htmlTailwind, Scaffold: scaffoldSingle}},
		{"Plain CSS project folder…", htmlOptions{Mode: htmlPlain, Scaffold: scaffoldProject}},
		{"Tailwind project folder…", htmlOptions{Mode: htmlTailwind, Scaffold: scaffoldProject}},
	} {
		if !m.Item(c.label).Chosen() {
			continue
		}
		opts := c.opts
		opts.Assets = assets
		go func() {
			defer errreport.Recover()
			var path string
			var err error
			if opts.Scaffold == scaffoldProject {
				var paths []string
				paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose export folder", Directory: true})
				if len(paths) > 0 {
					path = paths[0]
				}
			} else {
				path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "Export HTML", DefaultPath: "export.html"})
			}
			if err == nil && path != "" {
				if _, err = s.ExportHTMLAs(path, opts); err != nil {
					reportError(err)
				}
			}
		}()
	}
	m.Separator()
	label := "Images: embedded in the page"
	if s.htmlFiles {
		label = "Images: copied to assets/"
	}
	if m.Item(label).Chosen() {
		s.htmlFiles = !s.htmlFiles
	}
}

func (a *editorApp) importButtons(c *ui.Context) {
	s := a.sess
	components.Button(c, "Import…", components.ButtonSecondary).FillWidth().Height(32).PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("Import token JSON…").Chosen() {
			a.chooseTokenImport()
		}
		pick := func(label string, exts []string, fn func(string) error) {
			if m.Item(label).Chosen() {
				go func() {
					defer errreport.Recover()
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: label, Filters: []mygo.FileFilter{{Name: label, Extensions: exts}}})
					if err == nil && len(paths) > 0 {
						if err := fn(paths[0]); err != nil {
							reportError(err)
						}
					}
				}()
			}
		}
		pick("Import image…", []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}, s.ImportImageFile)
		pick("Import SVG…", []string{"svg"}, s.ImportSVGFile)
	})
}

// ---------- status bar ----------

func (a *editorApp) statusbar(c *ui.Context) {
	s := a.sess
	p := appPalette(c)
	ui.Row(c).Height(28).FillWidth().Padding(0, 16).Gap(12).AlignItems(ui.Center).Background(p.panel).Border(1, p.border).BorderWidth(1, 0, 0, 0).Children(func() {
		tool := "Select"
		for _, t := range toolOrder {
			if s.tool == t.kind {
				tool = t.label
			}
		}
		components.Text(c, fmt.Sprintf("%.0f%% · %s", s.zoom*100, tool)).FontSize(11).TextColor(p.muted)
		if s.ws.Dirty {
			components.Text(c, "Edited").FontSize(11).TextColor(p.muted)
		}
		status := s.status
		if status == "" {
			if errors := s.bindingErrors(); len(errors) > 0 {
				status = errors[0]
			}
		}
		components.Text(c, status).Grow(1).SingleLine().FontSize(11).TextColor(p.muted)
		components.Text(c, fmt.Sprintf("Schema %s · %d nodes · %s", s.doc.Version, s.doc.NodeCount(), a.documentStatus())).SingleLine().FontSize(11).TextColor(p.muted)
	})
}

// ---------- document <-> session wiring ----------

// openSession creates the editing session for a mygo document.
func openSession(doc *mygo.Document[*pen.Document]) *session {
	s := newSession(doc.Content())
	if p := doc.Path(); p != "" {
		s.doc.SetDir(filepath.Dir(p))
		addRecent(p)
	}
	if p := doc.Path(); p != "" && s.doc.DesignSystem() != nil {
		s.systemSavedPath = canonicalDocumentPath(p)
		s.systemSavedBytes, _ = os.ReadFile(p)
	}
	s.changedFn = func() { doc.Changed() }
	s.save = doc.Save
	s.ws.OnChange = func() { doc.Changed() }
	doc.OnStateChange(func(st mygo.DocumentState) {
		s.ws.Dirty = st.Edited
		if st.Path != "" {
			s.doc.SetDir(filepath.Dir(st.Path))
			addRecent(st.Path)
		}
		s.refreshSavedSystem(st.Path, st.Conflict, st.Deleted)
	})
	doc.OnReload(func() {
		theme := s.doc.ThemeOverride
		s.doc = doc.Content()
		s.doc.ThemeOverride = theme
		s.ws.Doc = s.doc
		if p := doc.Path(); p != "" {
			s.doc.SetDir(filepath.Dir(p))
		}
		s.refresh()
	})
	return s
}
