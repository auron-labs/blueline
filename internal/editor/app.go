package editor

// app.go: the editor window — toolbar, layers/components panel, canvas,
// inspector and status bar, built on mygo's native view tree.

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"blueline/internal/errreport"
	"blueline/internal/markup"
	"blueline/internal/render"
	"blueline/internal/session"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// documentHandle is the part of a mygo document the editor chrome reads, so
// the views can be built without a real document and window.
type documentHandle interface {
	Path() string
	State() mygo.DocumentState
	Close()
	Select()
	Rename(name string) error
	Window() *mygo.Window
	OnStateChange(func(mygo.DocumentState)) func()
}

type editorApp struct {
	doc               documentHandle
	cv                *canvas
	compSearch        string
	slotPicking       bool
	iconQuery         string
	fontPicker        fontPickerState
	newVarType        string
	win               *mygo.Window
	nav               editorNavigation
	agent             agentPanel // the panel of an editor outside a window, as in tests
	space             *workspace // the project workspace the design is a tab of
	sidebarTab        string
	fontsDismissed    bool   // the Project tab's missing-fonts notice was closed
	inspectorTab      string // "" or "Properties" is the selection's properties; see inspectorTabs
	todos             todosState
	inspectorSettings bool
	catalogue         catalogueState
	metadataKey       string // the entry being added in the Metadata section
	metadataValue     string
	systemDialog      systemDocumentDialog
	systemError       string
	libraryError      string // why a library could not be dropped from the design
	projectLibs       projectLibraries
	tokenExchange     tokenExchangeState
	versions          *versionBrowser
	browser           browserPane
	assetCardsOpen    map[string]bool // Assets cards unfolded; Colours starts open
	layerList         ui.ListState
	layerQuery        string
	layerSearch       layerSearchCache
	multiEdit         multiEditState
	exportFormat      string // inspector export choices, kept while the selection changes
	exportScale       string
	implementation    implementationState
}

func (a *editorApp) view(c *ui.Context) {
	applyAppearance(c)
	a.cv.layerHover = ""
	ui.Column(c).Fill().Background(appPalette(c).bg).Children(func() {
		ui.Row(c).Grow(1).MinHeight(0).Children(func() {
			if a.space != nil {
				a.space.window.projectRail(c, a.space)
			}
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
				a.documentbar(c)
				// Keyed by the editor, so that the tabs of a window keep their own
				// focus, scroll offsets and text being edited.
				ui.Column(c.Key(a)).Grow(1).FillWidth().Children(func() {
					isSystem := a.cv.Doc.DesignSystem() != nil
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
						if a.cv.showLayers {
							a.sidebar(c)
						}
						// The browser covers the canvas and inspector.
						ui.Row(c).Grow(1).FillHeight().MinWidth(0).Clip().Children(func() {
							a.canvas(c)
							if a.cv.showInspector {
								a.inspector(c)
							}
							if a.browser.open {
								a.browserPane(c)
							}
						})
					})
				})
			})
		})
		a.statusbar(c)
	})
	a.systemDialog.view(c, func() { a.systemDialog.create(a.win, a.openNavigationDocument) })
	a.tokenExchangeView(c)
	a.versionBrowserView(c)
}

func (a *editorApp) toolbar(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	divider := func() { ui.Column(c).Size(1, 16).Background(p.border) }
	ui.Row(c).Height(44).FillWidth().Padding(0, 16).Gap(4).AlignItems(ui.Center).
		Background(p.panel).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		a.panelToggle(c, lucide.PanelLeft(), "Toggle left sidebar", &s.showLayers)
		divider()
		components.Text(c, "BLE").Bold()
		divider()
		icons := []func() *ui.SVG{lucide.MousePointer2, lucide.Hand, lucide.Scaling, lucide.Frame, lucide.Square, lucide.Circle, lucide.Type, lucide.StickyNote, lucide.Minus, lucide.PenTool, lucide.Pentagon, lucide.Shapes, lucide.MessageSquare}
		for i, t := range toolOrder {
			ui.Row(c.Key("tool-" + t.label)).Children(func() {
				b := components.IconButton(c, icons[i](), t.label, components.IconButtonPlain).Size(32, 32).TextColor(p.text)
				if s.Tool == t.kind {
					b.Background(p.accent).TextColor(c.Theme().AccentText)
				}
				b.OnClick(func() { s.Tool = t.kind })
			})
			if i == 2 {
				divider()
			}
		}
		ui.Spacer(c).Grow(1)
		components.IconButton(c, lucide.Undo2(), "Undo", components.IconButtonPlain).TextColor(p.text).Disabled(s.WS.UndoLabel() == "").OnClick(func() { s.WS.Undo() })
		components.IconButton(c, lucide.Redo2(), "Redo", components.IconButtonPlain).TextColor(p.text).Disabled(s.WS.RedoLabel() == "").OnClick(func() { s.WS.Redo() })
		divider()
		browserLabel, browserVariant := "Open browser", components.IconButtonPlain
		if a.browser.open {
			browserLabel = "Close browser"
		}
		browserButton := components.IconButton(c, lucide.Globe(), browserLabel, browserVariant).TextColor(p.text).OnClick(a.toggleBrowser)
		if a.browser.open {
			browserButton.Background(p.accent).TextColor(c.Theme().AccentText)
		}
		components.Button(c, "Fit", components.ButtonGhost).Height(28).Padding(0, 8).OnClick(s.zoomFitAll)
		components.Button(c, "Snap", snapVariant(s.snapOn)).Height(28).Padding(0, 8).OnClick(func() { s.snapOn = !s.snapOn })
		components.Button(c, "Px", snapVariant(appPrefs.SnapPixel)).Height(28).Padding(0, 8).Label("Snap to pixel").OnClick(func() { appPrefs.SnapPixel = !appPrefs.SnapPixel; appPrefs.save() })
		components.IconButton(c, lucide.SlidersHorizontal(), "View options", components.IconButtonPlain).TextColor(p.text).PopoverMenuButton(func(m *ui.Menu) {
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
				openShortcuts()
			}
		})
		divider()
		a.panelToggle(c, lucide.PanelRight(), "Toggle inspector", &s.showInspector)
	})
}

// panelToggle shows or hides a panel, and looks pressed while it is shown.
func (a *editorApp) panelToggle(c *ui.Context, icon *ui.SVG, label string, shown *bool) {
	p := appPalette(c)
	b := components.IconButton(c, icon, label, components.IconButtonPlain).OnClick(func() { *shown = !*shown })
	if *shown {
		b.Background(p.raised).TextColor(p.text)
	}
}

func snapVariant(on bool) components.ButtonVariant {
	if on {
		return components.ButtonSecondary
	}
	return components.ButtonGhost
}

func (a *editorApp) sidebar(c *ui.Context) {
	p := appPalette(c)
	if a.cv.comments.reveal {
		a.cv.comments.reveal, a.sidebarTab = false, "Comments"
	}
	ui.Column(c).Width(360).FillHeight().Background(p.panel).Border(1, p.border).BorderWidth(0, 1, 0, 0).Children(func() {
		ui.Row(c).FillWidth().Padding(8).Justify(ui.SpaceBetween).AlignItems(ui.Center).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
			for _, tab := range []struct {
				name string
				icon func() *ui.SVG
			}{{"Agent", lucide.Sparkles}, {"Layers", lucide.Layers}, {"Assets", lucide.Package}, {"Comments", lucide.MessageSquare}} {
				variant := components.ButtonGhost
				if a.leftTab() == tab.name {
					variant = components.ButtonSecondary
				}
				components.Button(c, "", variant).Label(tab.name).Height(30).Padding(0, 8).Tooltip(tab.name).OnClick(func() { a.sidebarTab = tab.name }).Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						components.Icon(c, tab.icon()).Size(12, 12)
						components.Text(c, tab.name).FontSize(12).FontWeight(500)
						if n := a.cv.commentsCount(); tab.name == "Comments" && n > 0 {
							components.Text(c, strconv.Itoa(n)).FontSize(12).FontWeight(500)
						}
					})
				})
			}
		})
		switch a.leftTab() {
		case "Agent":
			a.agentView(c)
		case "Comments":
			a.commentsPanel(c)
		case "Assets":
			ui.Scroll(c.Key("sidebar-content")).Label("Assets and layers").Grow(1).FillWidth().Padding(16).Gap(12).Children(func() {
				a.designSystemLink(c)
				a.assets(c)
				a.variables(c)
			})
		default:
			ui.Column(c.Key("sidebar-layers")).Grow(1).FillWidth().Padding(16, 16, 0).Gap(8).Children(func() { a.layers(c) })
		}
	})
}

// leftTab is the view the left bar shows. A window that has not chosen one
// opens on the agent.
func (a *editorApp) leftTab() string {
	if a.sidebarTab == "" {
		return "Agent"
	}
	return a.sidebarTab
}

// inspectorTabs are the views of the right panel, in order.
var inspectorTabs = []struct {
	name string
	icon func() *ui.SVG
}{
	{"Properties", lucide.SlidersHorizontal},
	{"Design", lucide.TriangleAlert},
	{"Project", lucide.Folder},
	{"To Dos", lucide.ListChecks},
}

// rightTab is the view the right panel shows; a window that has not chosen
// one opens on Properties, which also holds the editor settings.
func (a *editorApp) rightTab() string {
	if a.inspectorTab == "" || a.inspectorSettings {
		return "Properties"
	}
	return a.inspectorTab
}

type layerEntry struct {
	e     *ble.Expanded
	id    string
	depth int
	i     int
}

// layerEntries flattens the expanded tree into the rows the panel shows,
// bottom layer last, skipping the children of collapsed layers.
func (cv *canvas) layerEntries(list []*ble.Expanded) []layerEntry {
	var out []layerEntry
	var walk func(list []*ble.Expanded, depth int)
	walk = func(list []*ble.Expanded, depth int) {
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
			id := e.Path()
			out = append(out, layerEntry{e, id, depth, i})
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
	active  bool // a query was showing last frame
}

// searchLayerEntries returns every layer under list, collapsed or not,
// whose label contains the query, in panel order.
func (s *canvas) searchLayerEntries(list []*ble.Expanded, query string) []layerEntry {
	query = strings.ToLower(query)
	var out []layerEntry
	var walk func(list []*ble.Expanded)
	walk = func(list []*ble.Expanded) {
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
			if strings.Contains(strings.ToLower(e.Node.Label()), query) {
				out = append(out, layerEntry{e, e.Path(), 0, i})
			}
			walk(e.Children)
		}
	}
	walk(list)
	return out
}

func (a *editorApp) layers(c *ui.Context) {
	s := a.cv
	components.Text(c, "LAYERS").FontSize(12).FontWeight(500).TextColor(appPalette(c).muted)
	var list []*ble.Expanded
	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil {
			components.Button(c, "← "+e.Node.Label(), components.ButtonSecondary).OnClick(s.exitEnter)
			list = e.Children
		}
	}
	if list == nil && s.Enter == "" {
		list = s.layout().Roots
	}
	if len(list) == 0 {
		components.Text(c, "Draw on the canvas to add your first layer.").Wrap().TextColor(appPalette(c).muted)
		return
	}
	search := components.TextBox(c.Key("layer-search"), &a.layerQuery, components.TextBoxOptions{LeadingIcon: lucide.Search()})
	searchBorder := appPalette(c).raised
	if search.Focused() {
		searchBorder = appPalette(c).accent
	}
	search.Background(appPalette(c).raised).Border(1, searchBorder).Height(30).FontSize(14).Placeholder("Search layers…").Label("Search layers").
		OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEscape {
				return false
			}
			k.SetText("")
			return true
		})
	searching := a.layerQuery != ""
	if a.layerSearch.active && !searching && len(s.Sel) > 0 {
		s.reveal = s.Sel[len(s.Sel)-1]
	}
	a.layerSearch.active = searching
	if id := s.reveal; id != "" {
		s.reveal = ""
		for cur := s.FindPath(id); cur != nil && cur.Parent != nil; cur = cur.Parent {
			delete(s.collapsed, cur.Parent.Path())
		}
		defer func() {
			if row := slices.IndexFunc(s.layerEntries(list), func(en layerEntry) bool { return en.id == id }); row >= 0 {
				a.layerList.ScrollIntoView(row)
			}
		}()
	}
	// Only the rows in view are built; a large document has thousands.
	var entries []layerEntry
	if searching {
		cache := &a.layerSearch
		if !cache.valid || cache.query != a.layerQuery || cache.gen != s.LayoutGen() || cache.scope != s.Enter {
			cache.query, cache.gen, cache.scope, cache.valid = a.layerQuery, s.LayoutGen(), s.Enter, true
			cache.entries = s.searchLayerEntries(list, a.layerQuery)
		}
		entries = cache.entries
		if len(entries) == 0 {
			components.Text(c, "No layers match.").TextColor(appPalette(c).muted)
			return
		}
	} else {
		entries = s.layerEntries(list)
	}
	a.layerList.Key = func(row int) any { return entries[row].id }
	ui.List(c, &a.layerList, len(entries), func(row int) {
		en := entries[row]
		a.layerRow(c, en.e, en.id, en.depth, en.i, searching)
	}).Label("Layers").Grow(1).FillWidth().Gap(2)
}

func (a *editorApp) assets(c *ui.Context) {
	s := a.cv
	a.systemAssets(c)
	components.Text(c, "COMPONENTS").FontSize(12).FontWeight(500).TextColor(appPalette(c).muted)
	ui.TextInput(c.Key("comp-search"), &a.compSearch).Placeholder("Search components…")
	for _, comp := range s.Doc.Components() {
		if a.compSearch != "" && !strings.Contains(
			strings.ToLower(comp.Label()), strings.ToLower(a.compSearch)) {
			continue
		}
		label := "◇ " + comp.Label()
		el := components.Button(c.Key("comp-"+comp.ID), label, components.ButtonSecondary)
		el.OnClick(func() {
			if sel := s.SelectionNodes(); len(sel) == 1 {
				if _, _, ok := s.slotTarget(sel[0]); ok {
					s.insertIntoSlot(comp.ID)
					return
				}
			}
			s.insertInstance(comp, P{100, 100})
		})
		// drag a component onto the canvas to place an instance
		el.Drag("component:" + comp.ID)
	}
	if len(s.Doc.Components()) == 0 {
		components.Text(c, "Select layers and \u201cCreate component\u201d to start a library.").Wrap()
	}
	components.Button(c, "＋ Starter kit", components.ButtonSecondary).OnClick(s.insertStarterKit)
	a.vendoredLibraryUses(c)
	// imported libraries: browse + insert their components, grouped by library
	for _, alias := range slices.Sorted(maps.Keys(s.Doc.Imports)) {
		lib := s.Doc.Library(alias)
		if lib == nil {
			continue
		}
		a.importedLibraryHeading(c, alias, lib)
		for _, comp := range lib.Components() {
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
	s := a.cv
	if a.newVarType == "" {
		a.newVarType = "color"
	}
	components.Text(c, "VARIABLES").FontSize(12).FontWeight(500).TextColor(appPalette(c).muted)
	if missing := s.BindingErrors(); len(missing) > 0 {
		components.Text(c, strings.Join(missing, "\n")).Wrap()
	}
	for _, axis := range slices.Sorted(maps.Keys(s.Doc.AvailableThemes())) {
		values := s.Doc.AvailableThemes()[axis]
		if len(values) == 0 {
			continue
		}
		selected := s.Doc.DefaultTheme()[axis]
		if selected == "" {
			selected = values[0]
		}
		ui.Column(c.Key("asset-theme-" + axis)).FillWidth().Gap(4).Children(func() {
			components.Text(c, "Theme · "+axis)
			a.catalogueSelect(c, "Canvas theme "+axis, selected, values, func(value string) {
				if s.Doc.ThemeOverride == nil {
					s.Doc.ThemeOverride = ble.Theme{}
				}
				s.Doc.ThemeOverride[axis] = value
				s.InvalidateLayout()
			})
		})
	}
	for _, name := range slices.Sorted(maps.Keys(s.Doc.Variables)) {
		ui.Column(c.Key("asset-variable-"+name)).FillWidth().Gap(6).Padding(8).Border(1, appPalette(c).border).Radius(6).Children(func() {
			a.tokenNameField(c, name)
			theme := ble.Theme{}
			for axis, values := range s.Doc.AvailableThemes() {
				if len(values) > 0 {
					theme[axis] = s.Doc.DefaultTheme()[axis]
					if theme[axis] == "" {
						theme[axis] = values[0]
					}
				}
			}
			a.tokenValueField(c, name, theme, true)
			ui.Row(c).Gap(6).Children(func() {
				components.Button(c, "Duplicate", components.ButtonGhost).Label("Duplicate token " + name).OnClick(func() {
					s.WS.EditSimple("Duplicate variable", func(d *ble.Document) { d.DuplicateVariable(name) })
				})
				components.Button(c, "Delete", components.ButtonGhost).Label("Delete token " + name).OnClick(func() {
					s.WS.EditSimple("Delete variable", func(d *ble.Document) { d.DeleteVariable(name) })
				})
			})
		})
	}
	ui.Row(c.Key("add-variable")).Gap(6).Children(func() {
		a.catalogueSelect(c, "Variable type", a.newVarType, ble.VariableTypes, func(value string) { a.newVarType = value })
		components.Button(c, "+ Variable", components.ButtonSecondary).OnClick(func() {
			s.WS.EditSimple("Add variable", func(d *ble.Document) {
				d.AddVariable(a.newVarType, map[string]any{"color": "#5646E5", "number": 16., "string": "text", "boolean": true}[a.newVarType])
			})
		})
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
	}
	return lucide.Square()
}

// layerRow renders one Layers-tree row: disclosure, icon, name,
// visibility toggle, selection, inline rename, drag reorder/reparent
// and a context menu.
func (a *editorApp) layerRow(c *ui.Context, e *ble.Expanded, id string, depth, i int, flat bool) {
	s := a.cv
	sel := false
	for _, x := range s.Sel {
		if x == id {
			sel = true
		}
	}
	hidden := !e.Node.BoolOr("enabled", true)
	row := ui.Row(c.Key("layer-"+id)).MinHeight(26).Gap(8).AlignItems(ui.Center).FillWidth().
		Padding(0, 8, 0, float32(4+depth*12)).Radius(6)
	hovered := row.Hovered()
	if hovered {
		s.layerHover = id
		row.Background(appPalette(c).raised)
	}
	if sel {
		row.Background(appPalette(c).subtle)
	}
	if id == s.Enter {
		row.Background(appPalette(c).accent.Alpha(.32))
	}
	if hidden {
		row.Opacity(0.45)
	}
	row.Children(func() {
		switch {
		case flat:
			// Search results are a flat list: no disclosure.
		case len(e.Children) > 0:
			arrow, label := lucide.ChevronDown(), "Collapse "+e.Node.Label()
			if s.collapsed[id] {
				arrow, label = lucide.ChevronRight(), "Expand "+e.Node.Label()
			}
			ar := components.IconButton(c, arrow, label, components.IconButtonCompact)
			if ar.Clicked() {
				s.collapsed[id] = !s.collapsed[id]
			}
		default:
			ui.Box(c).Width(20)
		}
		if s.renaming == id {
			ti := ui.TextInput(c.Key("rename-"+id), &s.renameBuf).Grow(1)
			if ti.Submitted() {
				s.renameTo(e)
			}
		} else {
			lbl := components.Button(c, "", components.ButtonGhost).Label("Select layer " + e.Node.Label()).Grow(1).MinWidth(0).Padding(0).Height(24)
			lbl.Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					iconColor, textColor := appPalette(c).muted, appPalette(c).text
					if sel {
						iconColor, textColor = appPalette(c).accent, appPalette(c).accent
					}
					components.Icon(c, layerIcon(e.Node)).Size(14, 14).TextColor(iconColor)
					components.Text(c, e.Node.Label()).FontSize(14).Grow(1).MinWidth(0).SingleLine().TextColor(textColor)
					if flat && e.Parent != nil {
						components.Text(c, e.Parent.Node.Label()).FontSize(12).TextColor(appPalette(c).muted).MinWidth(0).SingleLine()
					}
				})
			})
			if lbl.Clicked() {
				s.Sel = []string{id}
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
		if !hovered && !hidden {
			eb.Opacity(0)
		}
		if eb.Clicked() {
			a.showError(s.editProps("Set visible", e, func() { s.setProp(e, "enabled", hidden) }))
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
			s.Sel = []string{id}
			s.duplicate()
		}
		if m.Item(hiddenText(hidden)).Chosen() {
			a.showError(s.editProps("Set visible", e, func() { s.setProp(e, "enabled", hidden) }))
		}
		if m.Item("Compare with Before").Disabled(s.compareSteps() == 0).Chosen() {
			s.Sel = []string{id}
			s.startCompare()
		}
		m.Separator()
		if m.Item("Group").Chosen() {
			s.Sel = []string{id}
			s.groupSelection()
		}
		if m.Item("Delete").Chosen() {
			s.Sel = []string{id}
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

func (cv *canvas) renameTo(e *ble.Expanded) {
	name := strings.TrimSpace(cv.renameBuf)
	cv.renaming = ""
	if name == "" {
		return
	}
	if err := cv.editProps("Rename", e, func() { cv.setProp(e, "name", name) }); err != nil {
		cv.Status = err.Error()
	}
}

// dropOnLayer reparents the dragged row onto/into the drop target:
// containers take it as their last child, other nodes as a sibling
// after them.
func (s *canvas) dropOnLayer(target *ble.Expanded, fromPath string, after bool) {
	from := s.FindPath(fromPath)
	if from == nil || from == target {
		return
	}
	fn := s.DocNode(from)
	tn := s.DocNode(target)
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
	idx := 0
	if (tn.Type == "frame" || tn.Type == "group") && !after {
		parent, idx = tn, len(tn.Children)
	} else {
		parent, idx = tn.Parent(), tn.Index()+1
	}
	if parent == fn.Parent() && idx > fn.Index() {
		idx--
	}
	if err := s.WS.MoveNode(fn, parent, idx, "Move layer"); err != nil {
		s.Status = err.Error()
	}
}

func (a *editorApp) canvas(c *ui.Context) {
	ui.Column(c).Grow(1).FillHeight().Clip().Children(func() {
		ink := newCanvasInk(c)
		el := ui.Column(c).Grow(1).FillHeight().Background(appPalette(c).canvas).Clip().
			Draw(func(p *ui.Painter, r ui.Rect) { a.drawCanvas(p, r, ink) }).
			HandleInput(func(ev ui.InputEvent) bool { return a.canvasInput(c, ev) }).
			Focusable().
			Cursor(a.cv.cursor).
			Label("Design canvas")
		// A held key's release goes elsewhere once the canvas loses focus.
		if !el.Focused() {
			a.cv.spaceDown, a.cv.zoomDown = false, false
		}
		if a.cv.pointerOff = !el.Hovered(); a.cv.pointerOff {
			a.cv.updateHover()
		}
		// dropping a dragged component inserts an instance at the point
		if v, ok := ui.Drop[string](el); ok && strings.HasPrefix(v, "component:") {
			id := strings.TrimPrefix(v, "component:")
			if a.cv.Doc.Reusable(id) != nil {
				at := P{60, 60}
				if px, py, inside := el.PointerPosition(); inside {
					dp, o := a.cv.toDoc(P{float64(px), float64(py)}), a.cv.drawOrigin()
					at = P{dp.X - o.X, dp.Y - o.Y}
				}
				a.cv.insertInstanceID(id, at)
			}
		}
		if a.cv.compare.active() {
			a.compareOverlay(c, el)
		}
		p := appPalette(c)
		ui.Row(c).Absolute().Right(16).Bottom(16).Height(40).Padding(3).Gap(2).AlignItems(ui.Center).Background(p.panel).Border(1, p.border).Radius(10).Children(func() {
			components.IconButton(c, lucide.Minus(), "Zoom out", components.IconButtonPlain).OnClick(func() { a.cv.zoomCentre(1 / 1.25) })
			components.Button(c, fmt.Sprintf("%.0f%%", a.cv.zoom*100), components.ButtonGhost).Width(58).Height(32).Padding(0).Label("Zoom level").PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("100%").Chosen() {
					a.cv.zoomAt(P{a.cv.viewW / 2, a.cv.viewH / 2}, 1/a.cv.zoom)
				}
				if m.Item("Fit all").Chosen() {
					a.cv.zoomFitAll()
				}
				if m.Item("Fit selection").Disabled(len(a.cv.Sel) == 0).Chosen() {
					a.cv.zoomFitSel()
				}
			})
			components.IconButton(c, lucide.Plus(), "Zoom in", components.IconButtonPlain).OnClick(func() { a.cv.zoomCentre(1.25) })
		})
		if a.cv.textEdit.active() {
			a.textEditOverlay(c, el)
		}
	})
}

// textEditOverlay floats a live text editor over the edited node.
// Edits write through on every keystroke, coalesced.
func (a *editorApp) textEditOverlay(c *ui.Context, canvasEl ui.Element) {
	s := a.cv
	e := s.FindPath(s.textEdit.path)
	if e == nil {
		s.commitTextEdit()
		return
	}
	box, ok := s.layout().Boxes[e]
	if !ok {
		return
	}
	cb := canvasEl.Bounds()
	sr := s.scrRect(box)
	fs := propNum(s.Session, e, "fontSize") * s.zoom
	if fs <= 0 {
		fs = 16 * s.zoom
	}
	ui.Overlay(c, func() {
		ui.TextArea(c.Key("textedit-"+s.textEdit.path), &s.textEdit.buf).
			Absolute().Left(cb.X + sr.X).Top(cb.Y + sr.Y).
			Width(max(80, sr.W+12)).Height(max(float32(fs)*1.6, sr.H+12)).
			Font(propStr(s.Session, e, "fontFamily")).FontSize(float32(fs)).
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

// canvasInk is the colour of what the editor draws on the canvas outside the
// design: the boards' names and the pixel grid, which follow the canvas's
// appearance.
type canvasInk struct{ label, grid ui.Color }

func newCanvasInk(c *ui.Context) canvasInk {
	if c.Theme().Dark {
		return canvasInk{label: appPalette(c).tertiary, grid: ui.RGBA(237, 237, 239, 0.08)}
	}
	return canvasInk{label: ui.Hex("#5F636B"), grid: ui.RGBA(60, 64, 74, 0.14)}
}

func (a *editorApp) drawCanvas(p *ui.Painter, r ui.Rect, ink canvasInk) {
	s := a.cv
	s.UseMeasurer(render.Measurer{Painter: p})
	s.viewW, s.viewH = float64(r.W), float64(r.H)
	if s.fitPending && s.viewW > 0 && s.viewH > 0 {
		s.fitPending = false
		s.zoomFitAll()
	}

	p.Clip(r, 0, func() {
		// pixel grid at high zoom (⌘')
		if appPrefs.PixelGrid && s.zoom >= 4 {
			gx := mathMod(s.panX, s.zoom)
			gy := mathMod(s.panY, s.zoom)
			line := ink.grid
			for x := float32(gx); x < r.W; x += float32(s.zoom) {
				p.Line(r.X+x, r.Y, r.X+x, r.Y+r.H, 1, line)
			}
			for y := float32(gy); y < r.H; y += float32(s.zoom) {
				p.Line(r.X, r.Y+y, r.X+r.W, r.Y+y, 1, line)
			}
		}

		// presentation mode fits the current slide.
		if e := s.presentSlide(); e != nil {
			b, ok := s.layout().Boxes[e]
			if ok {
				scale := math.Min(float64(r.W)/b.W, float64(r.H)/b.H) * 0.9
				ox := float64(r.X) + (float64(r.W)-b.W*scale)/2 - b.X*scale
				oy := float64(r.Y) + (float64(r.H)-b.H*scale)/2 - b.Y*scale
				p.Fill(r, ui.RGBA(0, 0, 0, 1), 0)
				p.Transform(ui.Scaling(float32(scale), float32(scale)).Then(ui.Translation(float32(ox), float32(oy))), 0, 0, func() {
					render.Draw(s.Doc, p, s.layout().Boxes, []*ble.Expanded{e}, render.Measurer{Painter: p}, s.Images(), scale)
				})
			}
			return
		}

		s.paintScene(p, r)

		p.Transform(ui.Translation(r.X, r.Y), 0, 0, func() { a.drawChrome(p, ui.Rect{W: r.W, H: r.H}, ink) })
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
func (a *editorApp) drawChrome(p *ui.Painter, r ui.Rect, ink canvasInk) {
	s := a.cv
	accent := ui.Hex("#087CFA")
	for _, e := range s.layout().Roots {
		if e.Node.Type == "frame" && !e.Node.Reusable() {
			if b, ok := s.layout().Boxes[e]; ok {
				r2 := s.scrRect(b)
				drawFrameLabel(p, r2.X, r2.Y-20, r2.W, e.Node.Label(), ink.label)
			}
		}
	}

	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil {
			if b, ok := s.layout().Boxes[e]; ok {
				p.Stroke(s.scrRect(b), ui.RGBA(8, 124, 250, 0.5490), 0, 2)
			}
		}
	}
	// component origins and instances get a violet identity
	violet := ui.RGB(160, 80, 220)
	laid := s.layout() // gathers the components and slots below
	onScreen := func(b ui.Rect) bool { return b.X < r.W && b.Y < r.H && b.X+b.W > 0 && b.Y+b.H > 0 }
	for _, e := range s.Components() {
		if r2 := s.scrRect(laid.Boxes[e]); onScreen(r2) {
			p.StrokeDashed(r2, ui.RGBA(160, 80, 220, 0.6275), 0, 1)
			p.RichText(r2.X, r2.Y-15, r2.W+60, ui.Span{Text: "◆ " + e.Node.Label(), Size: 11, Color: violet})
		}
	}
	// empty slots are hatched with diagonal lines; this is canvas chrome and
	// never part of an export
	if !s.pathEdit.active() {
		for _, e := range s.Slots() {
			if r2 := s.scrRect(laid.Boxes[e]); onScreen(r2) {
				drawSlotHatch(p, r2)
			}
		}
	}
	for _, e := range s.SelectionNodes() {
		col := accent
		if e.Node.Type == "ref" || e.Node.Reusable() {
			col = violet
		}
		s.outlineNode(p, e, col, 1.5)
	}
	a.drawHoverOutline(p, accent)
	s.drawAgentActivity(p, r)
	s.drawCommentPins(p, r)
	s.drawFillChrome(p)
	s.drawSpacingHandles(p)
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
		if g.kind == gestReorder {
			r := s.scrRect(g.flowLine)
			if g.flowVert {
				r.Y, r.H = r.Y-1, 2
			} else {
				r.X, r.W = r.X-1, 2
			}
			p.Fill(r, accent, 0)
		}
		if g.kind == gestMarquee || g.kind == gestZoom {
			mr := ble.Rect{
				X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
				W: math.Abs(g.last.X - g.start.X), H: math.Abs(g.last.Y - g.start.Y),
			}
			mr2 := s.scrRect(mr)
			p.Fill(mr2, ui.RGBA(8, 124, 250, 0.1176), 0)
			p.Stroke(mr2, ui.RGBA(8, 124, 250, 0.6275), 0, 1)
		}
		if g.kind == gestDraw && g.drawR.W > 0 {
			p.StrokeDashed(s.scrRect(g.drawR), accent, 0, 1)
		}
	}

	s.pen.draw(a, p)
	s.pathEdit.draw(a, p)
}

// drawPenChrome strokes a pen-point path and draws its anchors and
// bezier handles (screen space).
func (a *editorApp) drawPenChrome(p *ui.Painter, pts []penPoint, closed bool, sel int) {
	s := a.cv
	accent := ui.Hex("#087CFA")
	sp := func(pt P) (float32, float32) {
		return float32(pt.X*s.zoom + s.panX), float32(pt.Y*s.zoom + s.panY)
	}
	if len(pts) > 1 {
		b := penBounds(pts)
		if g, err := render.ParseSVGPath(penGeometry(pts, closed, b.X, b.Y)); err == nil {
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
		if i == sel || i == 0 && len(pts) > 2 && s.Tool == session.ToolPen {
			fill = accent
		}
		p.Fill(ui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, fill, 1)
		p.Stroke(ui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, accent, 1, 1.5)
	}
}

func (cv *canvas) outlineNode(p *ui.Painter, e *ble.Expanded, col ui.Color, width float32) {
	b, ok := cv.layout().Boxes[e]
	if !ok {
		return
	}
	if c := cv.xchainOf(e); !c.identity() {
		q := c.quad(b)
		outline := make([][2]float32, 0, 5)
		for i := range 5 {
			pt := cv.toScreen(q[i%4])
			outline = append(outline, [2]float32{float32(pt.X), float32(pt.Y)})
		}
		p.StrokePolyline(outline, width, col)
		return
	}
	p.Stroke(cv.scrRect(b), col, 0, width)
}

// drawHoverOutline shows what a click would select, or the layer under the
// pointer in the Layers panel, with its name above it.
func (a *editorApp) drawHoverOutline(p *ui.Painter, accent ui.Color) {
	s := a.cv
	path := s.hover
	if s.layerHover != "" {
		path = s.layerHover
	}
	e := s.FindPath(path)
	if e == nil || s.drag != nil {
		return
	}
	s.outlineNode(p, e, accent, 1.5)
	if b, ok := s.layout().Boxes[e]; ok && s.xchainOf(e).identity() {
		r := s.scrRect(b)
		p.RichText(r.X, r.Y-18, 0, ui.Span{Text: e.Node.Label(), Size: 11, Font: "Inter", Color: accent})
	}
}

func (a *editorApp) canvasInput(c *ui.Context, ev ui.InputEvent) bool {
	s := a.cv
	switch ev.Kind {
	case ui.InputCommand:
		return s.editCommand(c, ev.Text)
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
		s.hoverPt = evPt(ev)
		s.updateHover()
		return true
	case ui.InputZoom:
		s.zoomAt(evPt(ev), float64(ev.Scale))
		s.hoverPt = evPt(ev)
		s.updateHover()
		return true
	case ui.InputPointerDown:
		if ev.Button == 2 || ev.Button == 1 {
			s.drag = &gesture{kind: gestPan, screen: evPt(ev)}
			return true
		}
		if ev.Button != 0 {
			return false
		}
		s.press(evPt(ev), ev)
		s.updateHover()
		return true
	case ui.InputPointerMove:
		s.deepHeld = ev.Mods&ui.Cmd != 0
		if s.drag != nil {
			s.dragMove(evPt(ev), ev)
			return true
		}
		return s.trackHover(evPt(ev), ev.Mods&ui.Alt != 0)
	case ui.InputPointerUp:
		s.drop(evPt(ev), ev)
		s.hoverPt = evPt(ev)
		s.updateHover()
		return true
	case ui.InputKeyDown:
		if ev.Key == ui.KeyEscape && a.browser.open {
			a.closeBrowserOnEscape()
			return true
		}
		if ev.Key == ui.KeySpace && !ev.Repeat {
			s.spaceDown = true
			s.updateHover()
			return true
		}
		if ev.Key == ui.KeyZ && !ev.Repeat && ev.Mods&(ui.Cmd|ui.Ctrl|ui.Shift) == 0 &&
			!s.textEdit.active() && !s.pathEdit.active() && !s.present.active() {
			s.zoomDown = true
			s.updateHover()
			return true
		}
		s.deepHeld = ev.Mods&ui.Cmd != 0
		handled := s.key(c, ev)
		return s.trackHover(s.hoverPt, ev.Mods&ui.Alt != 0) || handled
	case ui.InputKeyUp:
		s.deepHeld = ev.Mods&ui.Cmd != 0
		if ev.Key == ui.KeySpace {
			s.spaceDown = false
			s.updateHover()
			return true
		}
		if ev.Key == ui.KeyZ {
			s.zoomDown = false
			s.updateHover()
			return true
		}
		return s.trackHover(s.hoverPt, ev.Mods&ui.Alt != 0)
	}
	return false
}

func (a *editorApp) inspector(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	ui.Column(c).Width(360).FillHeight().Background(p.panel).Border(1, p.border).BorderWidth(0, 0, 0, 1).Children(func() {
		a.inspectorTabBar(c)
		tab := a.rightTab()
		if tab == "Project" {
			a.projectPanel(c)
			return
		}
		ui.Scroll(c.Key("inspector-content")).Grow(1).FillWidth().Padding(16).Gap(12).Children(func() {
			switch {
			case tab == "Design":
				a.designPanel(c)
			case tab == "To Dos":
				a.todosPanel(c)
			case a.inspectorSettings:
				a.settingsSection(c)
			default:
				a.propertiesPanel(c)
			}
		})
		ui.Row(c).FillWidth().Padding(8).Gap(4).AlignItems(ui.Center).Border(1, p.border).BorderWidth(1, 0, 0, 0).Children(func() {
			a.exportButtons(c)
			a.importButtons(c)
			components.Button(c, "Present", components.ButtonSecondary).Grow(1).MinWidth(0).Height(28).Padding(0, 4).Tooltip("Present (F5)").OnClick(s.startPresent)
			components.IconButton(c, lucide.Ellipsis(), "Document actions", components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("New browser node").Chosen() {
					a.newBrowserNode()
				}
				if m.Item("Save copy as .lib.ble").Chosen() {
					a.saveLibrary()
				}
			})
		})
	})
}

// inspectorTabBar switches the right panel's view. The Design tab shows how
// many findings the design has.
func (a *editorApp) inspectorTabBar(c *ui.Context) {
	p := appPalette(c)
	errs, warns := findingCounts(a.cv.CheckFindings())
	ui.Row(c).FillWidth().Padding(8).Gap(2).AlignItems(ui.Center).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		for _, tab := range inspectorTabs {
			variant, tint := components.ButtonGhost, p.tertiary
			if a.rightTab() == tab.name {
				variant, tint = components.ButtonSecondary, p.text
			}
			button := components.Button(c.Key("inspector-tab-"+tab.name), "", variant).Label(tab.name).Height(28).Padding(0, 6).MinWidth(0).Radius(6)
			button.Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					components.Icon(c, tab.icon()).Size(14, 14).TextColor(tint)
					components.Text(c, tab.name).FontSize(12).TextColor(tint).SingleLine()
					if n := errs + warns; tab.name == "Design" && n > 0 {
						ui.Row(c).Height(16).Padding(0, 5).Radius(8).AlignItems(ui.Center).Background(p.danger).Children(func() {
							components.Text(c, strconv.Itoa(n)).FontSize(11).FontWeight(600).TextColor(p.panel)
						})
					}
				})
			})
			if button.Clicked() {
				a.inspectorTab, a.inspectorSettings = tab.name, false
			}
		}
	})
}

// propertiesPanel is the properties of the selected layers, or of the design
// when nothing is selected.
func (a *editorApp) propertiesPanel(c *ui.Context) {
	s := a.cv
	a.implementationSection(c)
	sel := s.SelectionNodes()
	switch len(sel) {
	case 0:
		components.Text(c, "Select a layer to edit its properties.").Wrap().TextColor(appPalette(c).muted)
		a.docInspector(c)
	case 1:
		a.nodeInspector(c, sel[0])
	default:
		components.Text(c, fmt.Sprintf("%d layers selected", len(sel)))
		a.multiInspector(c, sel)
		a.multiActions(c)
	}
	if len(sel) > 0 {
		a.exportSection(c, sel)
	}
}

func (a *editorApp) docInspector(c *ui.Context) {
	s := a.cv
	if len(s.Doc.Imports) > 0 {
		components.Text(c, "IMPORTS").Bold()
		for _, im := range s.Doc.Imports {
			components.Text(c, im)
		}
	}
	libErrs := s.Doc.LibErrors()
	for _, alias := range slices.Sorted(maps.Keys(libErrs)) {
		components.Text(c, "Library "+alias+": "+libErrs[alias].Error()).Wrap()
	}
	a.metadataSection(c)
	a.missingFontsSection(c)
	if missing := missingDependencies(s.Doc, s.layout().Roots, s.Images()); len(missing) > 0 {
		components.Text(c, "MISSING DEPENDENCIES").Bold()
		for _, m := range missing {
			components.Text(c, m).Wrap()
		}
	}
}

func (a *editorApp) newBrowserNode() {
	s := a.cv
	s.WS.EditSimple("New browser node", func(d *ble.Document) {
		d.AddChild(s.DrawParent(), &ble.Node{Type: "browser", ID: d.NewID("browser"), Props: map[string]any{
			"name": "Browser", "x": 80.0, "y": 80.0, "width": 800.0, "height": 600.0,
			"url": "https://example.com/", "zoom": 1.0, "scrollX": 0.0, "scrollY": 0.0,
			"cornerRadius": 12.0, "stroke": "#202430", "strokeWidth": 1.0,
		}})
	})
}

func (a *editorApp) saveLibrary() {
	s := a.cv
	data, err := s.Doc.Bytes()
	if err != nil {
		s.Status = err.Error()
		return
	}
	go func() {
		defer errreport.Recover()
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title: "Save library", DefaultPath: "library.lib.ble",
		})
		if err != nil || path == "" {
			return
		}
		if !strings.HasSuffix(path, ".lib.ble") {
			path = strings.TrimSuffix(path, ".ble") + ".lib.ble"
		}
		reportError(appdata.WriteFileAtomic(path, data, 0o644))
	}()
}

// settingsSection holds the app-level editor preferences (stored in
// prefs.json, not in the document).
func (a *editorApp) settingsSection(c *ui.Context) {
	p := appPalette(c)
	labelled := func(label string, field func()) {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			components.Text(c, label).FontSize(12).TextColor(p.muted)
			field()
		})
	}
	hideStepper := components.NumberInputOptions{HideStepper: true}
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		components.Text(c, "EDITOR SETTINGS").FontSize(12).TextColor(p.muted)
		labelled("Nudge (px)", func() {
			components.NumberInput(c, &appPrefs.NudgeSmall, 0.1, 100, 0.5, hideStepper).FillWidth().Height(30).Background(p.raised).FontSize(14).Label("Nudge (px)").OnChange(func() { appPrefs.save() })
		})
		labelled("Shift-nudge (px)", func() {
			components.NumberInput(c, &appPrefs.NudgeBig, 1, 200, 1, hideStepper).FillWidth().Height(30).Background(p.raised).FontSize(14).Label("Shift-nudge (px)").OnChange(func() { appPrefs.save() })
		})
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			components.Checkbox(c, &appPrefs.WheelZoom, "Scroll to zoom").FontSize(14).OnChange(func() { appPrefs.save() })
			components.Checkbox(c, &appPrefs.InvertWheel, "Invert zoom direction").FontSize(14).OnChange(func() { appPrefs.save() })
			components.Checkbox(c, &appPrefs.SnapPixel, "Snap to pixel").FontSize(14).OnChange(func() { appPrefs.save() })
			components.Checkbox(c, &appPrefs.PixelGrid, "Pixel grid (⌘')").FontSize(14).OnChange(func() { appPrefs.save() })
			components.Checkbox(c, &appPrefs.ReduceMotion, "Reduce motion").FontSize(14).OnChange(func() { appPrefs.save() })
		})
		labelled("Appearance", func() {
			ap := appPrefs.Appearance
			ui.Select(c.Key("pref-appearance"), &ap, []string{"system", "light", "dark"}).FillWidth().Height(30).Background(p.bg).Label("Appearance").OnChange(func() {
				setAppearance(ap)
			})
		})
	})
}

func (a *editorApp) multiActions(c *ui.Context) {
	s := a.cv
	components.Button(c, "Group (⌘G)", components.ButtonSecondary).OnClick(s.groupSelection)
	components.Button(c, "Create component", components.ButtonSecondary).OnClick(s.createComponent)
	components.Button(c, "Duplicate (⌘D)", components.ButtonSecondary).OnClick(s.duplicate)
	components.Button(c, "Delete", components.ButtonSecondary).OnClick(s.deleteSelection)
}

func propStr(s *session.Session, e *ble.Expanded, key string) string {
	v, ok := s.Doc.EvalStr(e.Node, key, s.Doc.ThemeAt(e))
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

func propNum(s *session.Session, e *ble.Expanded, key string) float64 {
	v, _ := s.Doc.EvalNum(e.Node, key, s.Doc.ThemeAt(e))
	return v
}

func drawSlotHatch(p *ui.Painter, r ui.Rect) {
	const gap = 8
	line := ui.RGBA(160, 80, 220, 0.4)
	p.Clip(r, 0, func() {
		for off := -r.H; off < r.W; off += gap {
			p.Line(r.X+off, r.Y+r.H, r.X+off+r.H, r.Y, 1, line)
		}
	})
	p.Stroke(r, ui.RGBA(160, 80, 220, 0.55), 0, 1)
}

func (a *editorApp) numField(c *ui.Context, e *ble.Expanded, key, label string, lo, hi float64) {
	a.inspectorField(c, e, key, label, "number", lo, hi)
}

func (a *editorApp) strField(c *ui.Context, e *ble.Expanded, key, label string) {
	a.inspectorField(c, e, key, label, "string", 0, 0)
}

func (a *editorApp) colorField(c *ui.Context, e *ble.Expanded, key, label string) {
	a.inspectorField(c, e, key, label, "color", 0, 0)
}

func (a *editorApp) nodeInspector(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	n := e.Node

	a.selectionHeader(c, e)

	if ref, path := s.RefOwner(e); ref != nil {
		components.Text(c, "◇ Instance of "+ref.Str("ref")).Wrap()
		if path != "" {
			components.Text(c, "Descendant "+path+" — edits write overrides").Wrap()
		}
	}
	a.slotSection(c, e)
	if ref, path := s.RefOwner(e); ref != nil && path == "" {
		components.Button(c, "Go to component", components.ButtonSecondary).OnClick(s.goToComponent)
		components.Button(c, "Detach instance", components.ButtonSecondary).OnClick(s.detachInstance)
	}

	if n.Type == "icon" {
		a.iconPicker(c, e)
	}

	a.layoutSection(c, e)
	a.appearanceSection(c, e)
	if hasFillList(e) {
		inspectorSectionSummary(c, "Fill", strconv.Itoa(len(ble.FillList(n.Props["fill"]))), func() { a.fillSection(c, e) })
	} else if n.Type == "icon" {
		inspectorSection(c, "Fill", func() { a.colorField(c, e, "fill", "Color") })
	}
	a.strokeSection(c, e)
	inspectorSectionSummary(c, "Effects", strconv.Itoa(len(ble.EffectList(n.Props["effect"]))), func() { a.effectSection(c, e) })
	if len(e.Children) > 0 {
		a.selectionColorsSection(c, []*ble.Expanded{e})
	}

	if n.Type == "text" || n.Type == "note" {
		inspectorSection(c, "Typography", func() {
			a.strField(c, e, "content", "Content")
			a.inspectorField(c, e, "fontFamily", "Font", "font", 0, 0)
			a.missingFontNote(c, e)
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				a.numField(c, e, "fontSize", "Size", 1, 400)
				a.numField(c, e, "fontWeight", "Weight", 1, 1000)
			})
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				a.numField(c, e, "lineHeight", "Line", 0, 10)
				a.numField(c, e, "letterSpacing", "Spacing", -20, 100)
			})
			if n.Type == "note" {
				a.colorField(c, e, "fill", "Color")
			}
			a.strField(c, e, "fontStyle", "Style")
			a.selectField(c, e, "textAlign", "Align", "left", []string{"left", "center", "right", "justify"})
			a.selectField(c, e, "textGrowth", "Resize", "auto", []string{"auto", "fixed-width", "fixed-width-height"})
		})
	}
	if n.Type == "note" {
		a.colorField(c, e, "color", "Note color")
	}
	if n.Type == "polygon" {
		fieldRow(c, func() { a.numField(c, e, "polygonCount", "Sides", 3, 24) })
	}
	if n.Type == "path" {
		components.Button(c, "Edit points", components.ButtonSecondary).OnClick(func() { s.enterPathEdit(e) })
	}

	// browser node: persisted live-page state + live window
	if n.Type == "browser" {
		components.Text(c, "BROWSER").Bold()
		a.strField(c, e, "url", "URL")
		fieldRow(c, func() { a.numField(c, e, "zoom", "Zoom", 0.25, 4) })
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

	// script node: typed inputs, errors, convert
	if n.Type == "script" {
		components.Text(c, "SCRIPT").Bold()
		a.strField(c, e, "scriptUri", "File")
		r := s.Doc.RunScript(n, s.Measurer())
		if r.Err != nil {
			components.Text(c, "Error: "+r.Err.Error()).Wrap()
		}
		for _, in := range r.Inputs {
			cur, _ := n.Props["inputs"]
			m, _ := cur.(map[string]any)
			v := in.Def
			if m != nil {
				if x, ok := m[in.Name]; ok {
					v = x
				}
			}
			setInput := func(x any) {
				s.WS.EditSimple("Set input", func(d *ble.Document) {
					mm := map[string]any{}
					if m != nil {
						for k, val := range m {
							mm[k] = val
						}
					}
					mm[in.Name] = x
					n.Set("inputs", mm)
				})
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
			if err := s.WS.ConvertScript(e.Node, s.Measurer()); err != nil {
				s.Status = err.Error()
			}
		})
	}

	inspectorSection(c, "Actions", func() {
		clip := n.BoolOr("clip", false)
		ui.Checkbox(c, &clip, "Clip content").OnChange(func() {
			a.showError(s.editProps("Set clip", e, func() { s.setProp(e, "clip", clip) }))
		})
		enabled := n.BoolOr("enabled", true)
		ui.Checkbox(c, &enabled, "Visible").OnChange(func() {
			a.showError(s.editProps("Set visible", e, func() { s.setProp(e, "enabled", enabled) }))
		})
		a.multiActions(c)
	})
}

// exportButtons offers per-format export of the current selection.
func (a *editorApp) exportButtons(c *ui.Context) {
	s := a.cv
	components.Button(c, "Export…", components.ButtonSecondary).Grow(1).MinWidth(0).Height(28).Padding(0, 4).PopoverMenuButton(func(m *ui.Menu) {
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
}

// htmlExportMenu lists the HTML export choices: plain CSS or Tailwind, as one
// file or a project folder, or React components in one file, with images embedded or copied beside the page.
func (a *editorApp) htmlExportMenu(m *ui.Menu) {
	s := a.cv
	assets := markup.AssetsEmbed
	if s.HTMLFiles {
		assets = markup.AssetsFiles
	}
	for _, c := range []struct {
		label string
		opts  markup.Options
	}{
		{"Plain CSS file…", markup.Options{Mode: markup.ModePlain, Scaffold: markup.ScaffoldSingle}},
		{"Tailwind file…", markup.Options{Mode: markup.ModeTailwind, Scaffold: markup.ScaffoldSingle}},
		{"Plain CSS project folder…", markup.Options{Mode: markup.ModePlain, Scaffold: markup.ScaffoldProject}},
		{"Tailwind project folder…", markup.Options{Mode: markup.ModeTailwind, Scaffold: markup.ScaffoldProject}},
		{"React file…", markup.Options{Mode: markup.ModeReact, Scaffold: markup.ScaffoldSingle}},
		{"Tailwind React file…", markup.Options{Mode: markup.ModeReactTailwind, Scaffold: markup.ScaffoldSingle}},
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
			if opts.Scaffold == markup.ScaffoldProject {
				var paths []string
				paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose export folder", Directory: true})
				if len(paths) > 0 {
					path = paths[0]
				}
			} else {
				title, name := "Export HTML", "export.html"
				if markup.IsReactMode(opts.Mode) {
					title, name = "Export React", "export.tsx"
				}
				path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Title: title, DefaultPath: name})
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
	if s.HTMLFiles {
		label = "Images: copied to assets/"
	}
	if m.Item(label).Chosen() {
		s.HTMLFiles = !s.HTMLFiles
	}
}

func (a *editorApp) importButtons(c *ui.Context) {
	s := a.cv
	components.Button(c, "Import…", components.ButtonSecondary).Grow(1).MinWidth(0).Height(28).Padding(0, 4).PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("Import token JSON…").Chosen() {
			a.chooseTokenImport()
		}
		pick := func(label string, exts []string, fn func(string) error) {
			if m.Item(label).Chosen() {
				go func() {
					defer errreport.Recover()
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: label, Filters: []mygo.FileFilter{{Name: label, Extensions: exts}}})
					if err == nil && len(paths) > 0 {
						a.win.Update(func() { reportError(fn(paths[0])) })
					}
				}()
			}
		}
		pick("Import image…", []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}, s.ImportImageFile)
		pick("Import SVG…", []string{"svg"}, s.ImportSVGFile)
	})
}

func (a *editorApp) statusbar(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	ui.Row(c).Height(24).FillWidth().Padding(0, 16).Gap(12).AlignItems(ui.Center).Background(p.bg).Border(1, p.border).BorderWidth(1, 0, 0, 0).Children(func() {
		tool := "Select"
		for _, t := range toolOrder {
			if s.Tool == t.kind {
				tool = t.label
			}
		}
		components.Text(c, fmt.Sprintf("%.0f%% · %s", s.zoom*100, tool)).FontSize(12).FontWeight(500).TextColor(p.muted)
		if s.WS.Dirty {
			components.Text(c, "Edited").FontSize(12).FontWeight(500).TextColor(p.muted)
		}
		status := s.Status
		if status == "" {
			if errors := s.BindingErrors(); len(errors) > 0 {
				status = errors[0]
			}
		}
		components.Text(c, status).Grow(1).SingleLine().FontSize(12).FontWeight(500).TextColor(p.muted)
		components.Text(c, fmt.Sprintf("Schema %s · %d nodes · %s", s.Doc.Version, s.Doc.NodeCount(), a.documentStatus())).SingleLine().FontSize(12).FontWeight(500).TextColor(p.muted)
	})
}

func openCanvas(doc *mygo.Document[*ble.Document]) *canvas {
	s := newCanvas(doc.Content())
	if p := doc.Path(); p != "" {
		s.Doc.SetDir(filepath.Dir(p))
		s.LoadDocumentFonts()
		s.reportMissingFiles()
		s.savedVersion = versionBeforeOpening(doc, s.Doc)
	}
	if p := doc.Path(); p != "" && s.Doc.DesignSystem() != nil {
		s.systemSavedPath = ble.CanonicalDocumentPath(p)
		s.systemSavedBytes, _ = os.ReadFile(p)
	}
	s.Save = doc.Save
	s.AfterEdit = doc.Changed
	doc.OnStateChange(func(st mygo.DocumentState) {
		s.WS.Dirty = st.Edited
		if st.Path != "" {
			s.Doc.SetDir(filepath.Dir(st.Path))
		}
		s.refreshSavedSystem(st.Path, st.Conflict, st.Deleted)
	})
	doc.OnReload(func() {
		theme := s.Doc.ThemeOverride
		s.Doc = doc.Content()
		s.Doc.ThemeOverride = theme
		s.WS.Doc = s.Doc
		if p := doc.Path(); p != "" {
			s.Doc.SetDir(filepath.Dir(p))
		}
		s.LoadDocumentFonts()
		s.loadMissingFonts()
		s.InvalidateLayout()
		appTools.LibraryReplaced(doc.Path(), s.Session)
	})
	return s
}

// libraryHeading names an imported library by its component-library name.
func libraryHeading(alias string, lib *ble.Document) string {
	if meta := lib.ComponentLibrary(); meta != nil {
		return meta.Name
	}
	return "Library · " + alias
}

// importedLibraryHeading names an imported library and, for a component
// library, offers to stop using it. That is refused while instances remain.
func (a *editorApp) importedLibraryHeading(c *ui.Context, alias string, lib *ble.Document) {
	ui.Row(c.Key("library-heading-" + alias)).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		name := libraryHeading(alias, lib)
		components.Text(c, name).Bold().Grow(1).SingleLine()
		if lib.ComponentLibrary() == nil {
			return
		}
		components.Button(c, "Stop using", components.ButtonGhost).Label("Stop using " + name).Tooltip("Remove " + name + " from this design").OnClick(func() {
			a.libraryError = ""
			if err := a.cv.WS.StopUsingLibrary(a.cv.Doc.ImportPath(alias)); err != nil {
				a.libraryError = name + ": " + err.Error()
			}
		})
	})
	if a.libraryError != "" && strings.HasPrefix(a.libraryError, libraryHeading(alias, lib)+": ") {
		components.Text(c, a.libraryError).Wrap().FontSize(12).TextColor(c.Theme().Danger)
	}
}

// vendoredLibraryUses offers the project's library copies that the open
// design does not import yet.
func (a *editorApp) vendoredLibraryUses(c *ui.Context) {
	p := a.activeProject()
	if p == nil {
		return
	}
	a.projectLibs.refresh(*p, false)
	for _, lib := range a.projectLibs.items {
		if lib.Err != nil || a.cv.Doc.ImportsPath(lib.Path) {
			continue
		}
		components.Button(c.Key("use-library-"+lib.Slug), "Use "+lib.Name, components.ButtonSecondary).Tooltip("Add " + lib.Name + " components to this design").OnClick(func() {
			if _, err := a.cv.WS.UseLibrary(lib.Path); err != nil {
				a.systemError = err.Error()
			}
		})
	}
}
