package editor

// app.go: the editor — toolbar, layers/components panel, canvas,
// inspector and status bar, built on mygo's native view tree.

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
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

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
	doc                  documentHandle
	cv                   *canvas
	canvasEl             ui.Element
	slotPicking          bool
	iconQuery            string
	iconSearch           iconSearch
	fontPicker           fontPickerState
	win                  *mygo.Window
	nav                  editorNavigation
	agent                agentPanel // the panel of an editor outside a window, as in tests
	space                *workspace // the project workspace the design is open in
	seenPath, realPath   string     // the design's file and it with links resolved; see canonicalPath
	sidebarTab           string
	canvasWidth          float32 // the canvas's width in the last frame, which limits how wide a panel may be dragged
	fontsDismissed       bool    // the Project tab's missing-fonts notice was closed
	inspectorTab         string  // "" or "Properties" is the selection's properties; see inspectorTabs
	inspectorSettings    bool
	catalogue            catalogueState
	metadataKey          string // the entry being added in the Metadata section
	layerMetaKey         string // the entry being added to the selected layer's metadata
	layerMetaValue       string
	layerMetaFocus       int // bumped to focus the new-entry key field
	metadataValue        string
	systemDialog         systemDocumentDialog
	systemError          string
	libraryError         string // why a library could not be dropped from the design
	projectLibs          projectLibraries
	tokenExchange        tokenExchangeState
	versions             *versionBrowser
	browser              browserPane
	assetsTab            assetsState
	canvasMenu           canvasMenuState
	moveTo               moveDialog
	layerQuery           string
	layerSearch          layerSearchCache
	multiEdit            multiEditState
	exportFormat         string // inspector export choices, kept while the selection changes
	exportScale          string
	onExportLayer        func(*ble.Expanded) // replaces the save dialog, for tests
	implementation       implementationState
	implementationReport implementationReport
	// postRefresh tells the views that the editor changed while a frame was
	// painted. The canvas sets it as it is made; nil while no window shows the
	// editor.
	postRefresh func()
}

// refresh tells the views that the editor changed while painting.
func (a *editorApp) refresh() {
	if a.postRefresh != nil {
		a.postRefresh()
	}
}

func (a *editorApp) view() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(appPalette().bg)).Children(func() {
		a.header()
		ui.Row().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
			ui.Show(live(a.showsCatalogue), a.designSystemView, func() {
				ui.Show(live(func() bool { return a.cv.showLayers }), a.sidebar)
				// The browser covers the canvas and inspector.
				ui.Row().Style(style.Grow(1), style.Height(style.Fill), style.MinWidth(live(a.workMinWidth)), style.Overflow(style.Clip)).Children(func() {
					a.canvas()
					ui.Show(live(func() bool { return a.cv.showInspector }), a.inspector)
					ui.Show(live(func() bool { return a.browser.open }), a.browserPane)
				})
			})
		})
	})
	a.systemDialog.view(func() { a.systemDialog.create(a.win, a.openNavigationDocument) })
	a.tokenExchangeView()
	a.versionBrowserView()
}

// isSystem is whether the design is a design system.
func (a *editorApp) isSystem() bool { return a.cv.Doc.DesignSystem() != nil }

// showsCatalogue is whether the design system's catalogue replaces the canvas.
func (a *editorApp) showsCatalogue() bool { return a.isSystem() && a.catalogue.view == 0 }

func (a *editorApp) sidebar() {
	p := appPalette()
	ui.Column().Style(style.Width(live(func() float32 { return sidebarSize.width(appPrefs.SidebarWidth) })), style.MinWidth(sidebarSize.min), style.Height(style.Fill), style.Background(p.panel), style.BorderWidth(1), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.border)).Children(func() {
		resizeHandle("sidebar-resize", "Resize left sidebar", sidebarSize, &appPrefs.SidebarWidth, true, &a.canvasWidth)
		bar := ui.Row().Style(style.Width(style.Fill), style.Padding(8), style.Gap(2), style.Align(style.Center), style.BorderWidth(1), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border))
		width := bar.Size()
		fits := func() bool {
			count := ""
			if n := a.cv.commentsCount(); n > 0 {
				count = strconv.Itoa(n)
			}
			// The bar's padding and gaps, and each tab's icon and padding.
			return tabLabelsFit(width.Get().Width, 16+3*2+4*26, "Agent", "Layers", "Assets", "Comments", count)
		}
		bar.Children(func() {
			for _, tab := range []struct {
				name string
				icon func() *ui.SVG
			}{{"Agent", lucide.Sparkles}, {"Layers", lucide.Layers}, {"Assets", lucide.Package}, {"Comments", lucide.MessageSquare}} {
				chosen := func() bool { return a.leftTab() == tab.name }
				iconOnly := func() bool { return !chosen() && !fits() }
				a.panelTab("sidebar-tab-"+tab.name, tab.name, tab.icon, chosen, iconOnly, func() {
					if tab.name != "Comments" {
						return
					}
					ui.Show(live(func() bool { return a.cv.commentsCount() > 0 }), func() {
						ui.Text(live(func() string { return strconv.Itoa(a.cv.commentsCount()) })).Style(style.FontSize(13), style.TextColor(p.muted))
					})
				}).OnClick(func() { a.sidebarTab = tab.name })
			}
		})
		// A comment pin revealed on the canvas opens the Comments tab.
		ui.Watch(live(func() bool { return a.cv.comments.reveal }), func(reveal, _ bool) {
			if reveal {
				a.cv.comments.reveal, a.sidebarTab = false, "Comments"
				changed()
			}
		})
		ui.DynamicOn(live(a.leftTab), func(tab string) {
			switch tab {
			case "Agent":
				a.agentView()
			case "Comments":
				a.commentsPanel()
			case "Assets":
				a.assets()
			default:
				ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Gap(8), style.Padding(16, 16, 0)).Children(a.layers)
			}
		})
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

// panelTab is one tab of the sidebar or the inspector: its icon and name, with
// the chosen tab on a raised fill in medium weight. While iconOnly holds the
// name shows as a tooltip. extra adds to the label.
func (a *editorApp) panelTab(key, name string, icon func() *ui.SVG, chosen, iconOnly func() bool, extra func()) ui.Element {
	p := appPalette()
	picked, bare := live(chosen), live(iconOnly)
	button := components.Button("", components.ButtonGhost).Key(key).Label(name).Style(style.Height(28), style.Padding(0, 6), style.Radius(6),
		style.When(picked, style.Background(p.raised))).
		Tooltip(func() string {
			if bare() {
				return name
			}
			return ""
		})
	return button.Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			components.Icon(icon()).Style(style.Width(14), style.Height(14), style.TextColor(p.tertiary))
			components.Text(name).Hidden(bare).Style(style.FontSize(13), style.NoWrap(true),
				style.FontWeight(func() style.Weight {
					if picked() {
						return 500
					}
					return 400
				}), style.TextColor(func() style.Color {
					if picked() {
						return p.text
					}
					return p.muted
				}))
			extra()
		})
	})
}

// tabLabelsFit reports whether a tab bar width wide shows every one of texts
// beside the room its padding, gaps and icons take. A bar not laid out yet
// counts as wide enough.
func tabLabelsFit(width, room float32, texts ...string) bool {
	face := style.Of(style.Font("Inter"), style.FontSize(13))
	for _, text := range texts {
		if text != "" {
			room += 6 + ui.ShapeText(text, face, 0).Width
		}
	}
	return width == 0 || room <= width
}

// inspectorTabs are the views of the right panel, in order.
var inspectorTabs = []struct {
	name string
	icon func() *ui.SVG
}{
	{"Properties", lucide.SlidersHorizontal},
	{"Design", lucide.TriangleAlert},
	{"Project", lucide.Folder},
	{"Implementation", lucide.GitCompare}, // an icon only, and only in a project that tracks implementation
}

// rightTab is the view the right panel shows; a window that has not chosen
// one opens on Properties, which also holds the editor settings.
func (a *editorApp) rightTab() string {
	if a.inspectorTab == "" || a.inspectorSettings || (a.inspectorTab == "Implementation" && !a.implementationTracked()) {
		return "Properties"
	}
	return a.inspectorTab
}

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
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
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
	query = strings.ToLower(query)
	var out []layerEntry
	var walk func(list []*ble.Expanded)
	walk = func(list []*ble.Expanded) {
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
			if strings.Contains(strings.ToLower(e.Node.Label()), query) {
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
			f.enter, f.enterLabel = s.Enter, e.Node.Label()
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
	components.Text("Layers").Style(style.FontSize(12), style.TextColor(appPalette().tertiary))
	ui.DynamicOn(live(a.layerFrame), func(f layersFrame) {
		if f.enter != "" {
			components.Button("← "+f.enterLabel, components.ButtonSecondary).OnClick(s.exitEnter)
		}
		if f.empty {
			components.Text("Draw on the canvas to add your first layer.").Style(style.TextColor(appPalette().muted))
			return
		}
		a.layerSearchBox()
		rows := ui.NewMemoFunc(live(a.layerRows), slices.Equal[[]layerEntry])
		ui.Show(live(func() bool { return a.layerQuery != "" && len(rows.Get()) == 0 }), func() {
			components.Text("No layers match.").Style(style.TextColor(appPalette().muted))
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
	p := appPalette()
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
	p := appPalette()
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
	p := appPalette()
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
				arrow, label := lucide.ChevronDown(), "Collapse "+e.Node.Label()
				if collapsed {
					arrow, label = lucide.ChevronRight(), "Expand "+e.Node.Label()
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
			lbl := components.Button("", components.ButtonGhost).Label(live(func() string { return "Select layer " + e.Node.Label() })).Style(style.Grow(1), style.MinWidth(0), style.Padding(0), style.Height(24))
			lbl.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Icon(layerIcon(e.Node)).Style(style.Width(14), style.Height(14), style.TextColor(iconColor))
					ui.Text(live(e.Node.Label)).Style(style.FontSize(14), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(textColor))
					if flat && e.Parent != nil {
						components.Text(e.Parent.Node.Label()).Style(style.FontSize(12), style.TextColor(p.muted), style.MinWidth(0), style.SingleLine(true))
					}
				})
			})
			lbl.OnClick(func() { s.Sel = []string{id} })
			lbl.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
					s.renaming = id
					s.renameBuf = e.Node.Label()
					changed()
				}
			})
		})
		ui.DynamicOn(live(hidden), func(hidden bool) {
			eye, label := lucide.Eye(), "Hide layer "+e.Node.Label()
			if hidden {
				eye, label = lucide.EyeOff(), "Show layer "+e.Node.Label()
			}
			eb := components.IconButton(eye, label, components.IconButtonCompact).OnClick(func() {
				a.showError(s.editProps("Set visible", e, func() { s.setProp(e, "enabled", hidden) }))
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
			s.renameBuf = e.Node.Label()
		}}
		entries := a.layerMenuEntries(e, id, func() { s.Sel = []string{id} })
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
	if err := cv.editProps("Rename", e, func() { cv.setProp(e, "name", name) }); err != nil {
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
	if parent == fn.Parent() && idx > fn.Index() {
		idx--
	}
	if err := cv.WS.MoveNode(fn, parent, idx, "Move layer"); err != nil {
		cv.Status = err.Error()
	}
}

// workMinWidth is the least width of the canvas and the inspector beside it,
// which the left panel leaves them.
func (a *editorApp) workMinWidth() float32 {
	if a.cv.showInspector {
		return narrowCanvasWidth + inspectorSize.min
	}
	return narrowCanvasWidth
}

func (a *editorApp) canvas() {
	c := ui.Current()
	ui.Column().Style(style.Grow(1), style.MinWidth(narrowCanvasWidth), style.Height(style.Fill), style.Overflow(style.Clip)).Children(func() {
		ink := newCanvasInk()
		a.postRefresh = func() { c.Post(changed) }
		el := ui.Column().Style(style.Grow(1), style.Height(style.Fill), style.Background(appPalette().canvas), style.Overflow(style.Clip),
			style.Cursor(live(func() style.CursorShape { return a.cv.cursor }))).
			Draw(func(p *ui.Painter, r ui.Rect) { a.drawCanvas(p, r, ink) }).
			Focusable().
			Label("Design canvas").
			OnPointer(a.canvasPointer).
			OnPointerMove(func(x, y float32) { a.canvasHover(P{float64(x), float64(y)}) }).
			OnScroll(a.canvasScroll).
			OnPinch(a.canvasPinch).
			OnKey(func(ev ui.KeyEvent) bool { return a.canvasKey(ui.InputKeyDown, ev) }).
			OnKeyUp(func(ev ui.KeyEvent) bool { return a.canvasKey(ui.InputKeyUp, ev) }).
			ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputCommand {
					a.canvasInput(ev)
				}
			}).
			OnFocus(func(focused bool) {
				// A held key's release goes elsewhere once the canvas loses focus.
				if !focused {
					a.cv.spaceDown, a.cv.zoomDown = false, false
				}
			}).
			OnHover(func(in bool) {
				if a.cv.pointerOff = !in; a.cv.pointerOff {
					a.cv.updateHover()
					changed()
				}
			})
		a.canvasEl = el
		// Presentation reads its keys from the canvas, and the button or menu
		// that started it holds the focus.
		ui.Watch(live(a.cv.present.active), func(presenting, _ bool) {
			if presenting {
				el.Focus()
			}
		})
		// dropping a dragged component inserts an instance at the point
		el.OnDrop(func(v string, at ui.Point) {
			id, ok := strings.CutPrefix(v, "component:")
			if !ok || a.cv.Doc.Reusable(id) == nil {
				return
			}
			pt := P{60, 60}
			if x, y, inside := el.WindowToLocal(at.X, at.Y); inside {
				dp, o := a.cv.toDoc(P{float64(x), float64(y)}), a.cv.drawOrigin()
				pt = P{dp.X - o.X, dp.Y - o.Y}
			}
			a.cv.insertInstanceID(id, pt)
		})
		// The canvas draws what the editor holds: paint again as it changes.
		ui.Effect(func() {
			revision.Get()
			el.Repaint()
		})
		ui.Show(live(a.cv.compare.active), func() { a.compareOverlay(el) })
		a.canvasContextMenu()
		a.moveDialogView()
		a.toolStrip()
		ui.Show(live(func() bool { return a.cv.find.open }), a.findBar)
		a.findShortcut()
		a.zoomControl()
		a.statusNotice()
		ui.DynamicOn(live(a.textEditPath), func(path string) {
			if path != "" {
				a.textEditOverlay(el, path)
			}
		})
		ui.DynamicOn(live(func() string { return a.cv.titleEdit }), func(id string) {
			if id != "" {
				a.sectionTitleOverlay(el, id)
			}
		})
	})
}

// textEditPath is the layer being edited on the canvas, "" for none.
func (a *editorApp) textEditPath() string {
	if a.cv.textEdit.active() {
		return a.cv.textEdit.path
	}
	return ""
}

// textEditGeometry is where the editor of the text layer at path floats, in
// the window, and the font size it shows. It reports false once the layer is
// gone.
func (a *editorApp) textEditGeometry(canvasEl ui.Element, path string) (box ui.Rect, fontSize float32, ok bool) {
	s := a.cv
	e := s.FindPath(path)
	if e == nil {
		return ui.Rect{}, 0, false
	}
	b, found := s.layout().Boxes[e]
	if !found {
		return ui.Rect{}, 0, false
	}
	cb, sr := canvasEl.Bounds(), s.scrRect(b)
	fs := propNum(s.Session, e, "fontSize") * s.zoom
	if fs <= 0 {
		fs = 16 * s.zoom
	}
	return ui.Rect{X: cb.X + sr.X, Y: cb.Y + sr.Y, W: max(80, sr.W+12), H: max(float32(fs)*1.6, sr.H+12)}, float32(fs), true
}

// textEditOverlay floats a live text editor over the edited node.
// Edits write through on every keystroke, coalesced.
func (a *editorApp) textEditOverlay(canvasEl ui.Element, path string) {
	s := a.cv
	e := s.FindPath(path)
	if e == nil {
		s.commitTextEdit()
		ui.Current().Post(changed)
		return
	}
	geometry := func() (ui.Rect, float32) {
		box, fs, _ := a.textEditGeometry(canvasEl, path)
		return box, fs
	}
	buf := bound(func() string { return s.textEdit.buf }, func(v string) { s.textEdit.buf = v })
	ui.Overlay(func() {
		s.textEdit.area = ui.TextArea(buf)
		s.textEdit.area.
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					s.commitTextEdit()
					changed()
					return true
				}
				return false
			}).
			OnChange(s.liveTextEdit).
			Style(style.Position(style.Absolute),
				style.Left(live(func() float32 { b, _ := geometry(); return b.X })),
				style.Top(live(func() float32 { b, _ := geometry(); return b.Y })),
				style.Width(live(func() float32 { b, _ := geometry(); return b.W })),
				style.Height(live(func() float32 { b, _ := geometry(); return b.H })),
				style.Font(propStr(s.Session, e, "fontFamily")),
				style.FontSize(live(func() float32 { _, fs := geometry(); return fs }))).
			Key("textedit-" + path).
			AutoFocus()
	})
}

// canvasInk is the colour of what the editor draws on the canvas outside the
// design: the boards' names, section outlines and the pixel grid, which follow
// the canvas's appearance.
type canvasInk struct{ label, grid, section style.Color }

var canvasColors = canvasInk{
	label:   style.LightDark(style.Hex("#5F636B"), style.Hex("#8A8A92")),
	grid:    style.LightDark(style.RGBA(60, 64, 74, 0.14), style.RGBA(237, 237, 239, 0.08)),
	section: style.LightDark(style.RGBA(60, 64, 74, 0.24), style.RGBA(237, 237, 239, 0.18)),
}

func newCanvasInk() canvasInk { return canvasColors }

func (a *editorApp) drawCanvas(p *ui.Painter, r ui.Rect, ink canvasInk) {
	s := a.cv
	s.UseMeasurer(render.Measurer{Painter: p})
	s.viewW, s.viewH = float64(r.W), float64(r.H)
	a.canvasWidth = r.W
	// The first frame fits the content; the panels that show the zoom hear of it
	// after the frame.
	if s.fitPending && s.viewW > 0 && s.viewH > 0 {
		s.fitPending = false
		s.zoomFitAll()
		a.refresh()
	}
	if s.RevealSelection && s.viewW > 0 && s.viewH > 0 {
		s.RevealSelection = false
		s.zoomFitSel()
		a.refresh()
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
				p.Fill(r, style.RGBA(0, 0, 0, 1), 0)
				p.Transform(ui.Scaling(float32(scale), float32(scale)).Then(ui.Translation(float32(ox), float32(oy))).Around(0, 0), func() {
					render.Draw(s.Doc, p, s.layout().Boxes, []*ble.Expanded{e}, render.Measurer{Painter: p}, s.Images(), scale)
				})
			}
			return
		}

		// Sections lie behind the screens.
		p.Transform(ui.Translation(r.X, r.Y).Around(0, 0), func() { s.drawSections(p, ui.Rect{W: r.W, H: r.H}, ink) })

		s.paintScene(p, r)

		p.Transform(ui.Translation(r.X, r.Y).Around(0, 0), func() {
			s.drawFindMatches(p, ui.Rect{W: r.W, H: r.H})
			a.drawChrome(p, ui.Rect{W: r.W, H: r.H}, ink)
		})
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
	accent := style.Hex("#087CFA")
	laid := s.layout() // also gathers the components and slots below
	hovered := s.hoveredLayer()
	for _, e := range laid.Roots {
		if s.labelFor(e) != labelAlways {
			continue
		}
		if b, ok := laid.Boxes[e]; ok {
			col := ink.label
			if e == hovered {
				col = accent
			}
			r2 := s.scrRect(b)
			drawFrameLabel(p, r2.X, r2.Y-20, r2.W, e.Node.Label(), col, &s.labels)
		}
	}

	if s.Enter != "" {
		if e := s.FindPath(s.Enter); e != nil {
			if b, ok := s.layout().Boxes[e]; ok {
				p.Border(s.scrRect(b), style.RGBA(8, 124, 250, 0.5490), 2, 0)
			}
		}
	}
	// component origins and instances get a violet identity
	violet := style.RGB(160, 80, 220)
	onScreen := func(b ui.Rect) bool { return b.X < r.W && b.Y < r.H && b.X+b.W > 0 && b.Y+b.H > 0 }
	for _, e := range s.Components() {
		if r2 := s.scrRect(laid.Boxes[e]); onScreen(r2) {
			p.StrokeDashed(r2, style.RGBA(160, 80, 220, 0.6275), 0, 1)
			p.RichText(r2.X, r2.Y-15, r2.W+60, ui.Span{Text: "◆ " + e.Node.Label(), Style: style.Of(style.FontSize(11), style.TextColor(violet))})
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
			p.Fill(ui.Rect{X: float32(hx.X) - 3.5, Y: float32(hx.Y) - 3.5, W: 7, H: 7}, style.RGB(255, 255, 255), 1)
			p.Border(ui.Rect{X: float32(hx.X) - 3.5, Y: float32(hx.Y) - 3.5, W: 7, H: 7}, accent, 1, 1)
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
				p.Line(r.X+float32(x), r.Y+float32(gd.from*s.zoom+s.panY), r.X+float32(x), r.Y+float32(gd.to*s.zoom+s.panY), 1, style.RGB(240, 80, 120))
			} else {
				y := gd.at*s.zoom + s.panY
				p.Line(r.X+float32(gd.from*s.zoom+s.panX), r.Y+float32(y), r.X+float32(gd.to*s.zoom+s.panX), r.Y+float32(y), 1, style.RGB(240, 80, 120))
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
			p.Fill(mr2, style.RGBA(8, 124, 250, 0.1176), 0)
			p.Border(mr2, style.RGBA(8, 124, 250, 0.6275), 1, 0)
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
	accent := style.Hex("#087CFA")
	sp := func(pt P) (float32, float32) {
		return float32(pt.X*s.zoom + s.panX), float32(pt.Y*s.zoom + s.panY)
	}
	if len(pts) > 1 {
		b := penBounds(pts)
		if g, err := render.ParseSVGPath(penGeometry(pts, closed, b.X, b.Y)); err == nil {
			path := g.Path(float32(b.X*s.zoom+s.panX), float32(b.Y*s.zoom+s.panY), float32(s.zoom), float32(s.zoom))
			p.StrokePath(path, 1.5, style.RGBA(8, 124, 250, 0.7843))
		}
	}
	for i, pt := range pts {
		px, py := sp(pt.P)
		for _, h := range [2]*P{pt.C1, pt.C2} {
			if h == nil {
				continue
			}
			hx, hy := sp(*h)
			p.Line(px, py, hx, hy, 1, style.RGBA(8, 124, 250, 0.4706))
			p.Fill(ui.Rect{X: hx - 3, Y: hy - 3, W: 6, H: 6}, style.RGB(255, 255, 255), 3)
			p.Border(ui.Rect{X: hx - 3, Y: hy - 3, W: 6, H: 6}, accent, 1, 3)
		}
		fill := style.RGB(255, 255, 255)
		if i == sel || i == 0 && len(pts) > 2 && s.Tool == session.ToolPen {
			fill = accent
		}
		p.Fill(ui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, fill, 1)
		p.Border(ui.Rect{X: px - 4, Y: py - 4, W: 8, H: 8}, accent, 1.5, 1)
	}
}

func (cv *canvas) outlineNode(p *ui.Painter, e *ble.Expanded, col style.Color, width float32) {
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
	p.Border(cv.scrRect(b), col, width, 0)
}

// hoveredLayer is what a click would select, or the layer under the pointer in
// the Layers panel; nil for none and during a gesture.
func (cv *canvas) hoveredLayer() *ble.Expanded {
	if cv.drag != nil {
		return nil
	}
	path := cv.hover
	if cv.layerHover != "" {
		path = cv.layerHover
	}
	return cv.FindPath(path)
}

// drawHoverOutline outlines the hovered layer, with its name above it unless
// the canvas or the design already shows it.
func (a *editorApp) drawHoverOutline(p *ui.Painter, accent style.Color) {
	s := a.cv
	e := s.hoveredLayer()
	if e == nil {
		return
	}
	s.outlineNode(p, e, accent, 1.5)
	if b, ok := s.layout().Boxes[e]; ok && s.xchainOf(e).identity() && s.labelFor(e) == labelWhileHovered {
		r := s.scrRect(b)
		p.RichText(r.X, r.Y-18, 0, ui.Span{Text: e.Node.Label(), Style: style.Of(style.FontSize(11), style.Font("Inter"), style.TextColor(accent))})
	}
}

// canvasPointer is a press, the moves while it lasts and its release.
func (a *editorApp) canvasPointer(ev ui.PointerEvent) {
	in := ui.InputEvent{Mods: ev.Mods, X: ev.X, Y: ev.Y, Button: ev.Button, Clicks: ev.Clicks, Pointer: ev.Pointer, Pressure: ev.Pressure}
	switch ev.Kind {
	case ui.PointerPress:
		in.Kind = ui.InputPointerDown
		pointerHeld = false // a drag on the canvas keeps the panels following it
		a.canvasInput(in)
	case ui.PointerMove:
		s := a.cv
		s.deepHeld = ev.Mods&ui.Cmd != 0
		if s.drag != nil {
			s.dragMove(evPt(in), in)
		} else {
			s.trackHover(evPt(in), ev.Mods&ui.Alt != 0)
		}
	case ui.PointerRelease, ui.PointerCancel:
		in.Kind, in.Canceled = ui.InputPointerUp, ev.Kind == ui.PointerCancel
		a.canvasInput(in)
	}
	changed()
}

// canvasHover follows the pointer over the canvas while no button is down.
func (a *editorApp) canvasHover(pt P) {
	mods := ui.Current().Modifiers()
	a.cv.deepHeld = mods&ui.Cmd != 0
	if a.cv.trackHover(pt, mods&ui.Alt != 0) {
		changed()
	}
}

// canvasScroll zooms or pans. ⌘/Ctrl+scroll always zooms; WheelZoom makes bare
// scroll zoom too. Shift turns vertical scroll into horizontal pan.
func (a *editorApp) canvasScroll(ev ui.ScrollEvent) bool {
	s := a.cv
	at := P{float64(ev.X), float64(ev.Y)}
	switch {
	case ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0 || appPrefs.WheelZoom:
		f := math.Exp(-float64(ev.DY) * 0.002)
		if appPrefs.InvertWheel {
			f = 1 / f
		}
		s.zoomAt(at, f)
	case ev.Mods&ui.Shift != 0:
		s.panX -= float64(ev.DY)
	default:
		s.panX -= float64(ev.DX)
		s.panY -= float64(ev.DY)
	}
	s.hoverPt = at
	s.updateHover()
	changed()
	return true
}

func (a *editorApp) canvasPinch(p ui.Pinch) {
	at := P{float64(p.X), float64(p.Y)}
	a.cv.zoomAt(at, float64(p.Scale))
	a.cv.hoverPt = at
	a.cv.updateHover()
	changed()
}

// canvasKey is a key pressed or released with the canvas focused.
func (a *editorApp) canvasKey(kind ui.InputKind, ev ui.KeyEvent) bool {
	handled := a.canvasInput(ui.InputEvent{Kind: kind, Key: ev.Key, Physical: ev.Physical, Code: ev.Code, Mods: ev.Mods, Repeat: ev.Repeat})
	changed()
	return handled
}

// canvasInput handles the input of the kinds the canvas hears as an
// InputEvent: presses and releases, keys and the edit commands of the menus.
func (a *editorApp) canvasInput(ev ui.InputEvent) bool {
	s := a.cv
	switch ev.Kind { //nolint:exhaustive // text and compose events are ignored here
	case ui.InputCommand:
		return s.editCommand(ev.Text)
	case ui.InputPointerDown:
		if ev.Button == 2 || ev.Button == 1 {
			s.drag = &gesture{kind: gestPan, screen: evPt(ev), pressScreen: evPt(ev), secondary: ev.Button == 1}
			return true
		}
		if ev.Button != 0 {
			return false
		}
		s.press(evPt(ev), ev)
		s.updateHover()
		return true
	case ui.InputPointerUp:
		click := s.drag != nil && s.drag.secondary && !s.drag.moved
		s.drop(evPt(ev), ev)
		if click && ev.Button == 1 && !ev.Canceled {
			a.openCanvasMenu(evPt(ev))
		}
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
		handled := s.key(ev)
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

// inspectorPage is what the right panel shows: a tab, or the editor settings
// in place of Properties.
type inspectorPage struct {
	tab      string
	settings bool
}

func (a *editorApp) inspectorPage() inspectorPage {
	return inspectorPage{tab: a.rightTab(), settings: a.inspectorSettings}
}

func (a *editorApp) inspector() {
	p := appPalette()
	a.pollImplementation()
	ui.Column().Style(style.Width(live(func() float32 { return inspectorSize.width(appPrefs.InspectorWidth) })), style.MinWidth(inspectorSize.min), style.Height(style.Fill), style.Background(p.panel), style.BorderWidth(1), style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.border)).Children(func() {
		resizeHandle("inspector-resize", "Resize inspector", inspectorSize, &appPrefs.InspectorWidth, false, &a.canvasWidth)
		a.inspectorTabBar()
		ui.DynamicOn(live(a.inspectorPage), func(page inspectorPage) {
			if page.tab == "Project" {
				a.projectPanel()
				return
			}
			ui.ScrollView().Style(style.Grow(1), style.Width(style.Fill), style.Padding(16), style.Gap(12)).Children(func() {
				switch {
				case page.tab == "Design":
					a.designPanel()
				case page.tab == "Implementation":
					a.implementationPanel()
				case page.settings:
					a.settingsSection()
				default:
					a.propertiesPanel()
				}
			})
		})
		a.inspectorFooter()
	})
}

// inspectorFooter holds the actions on the whole design, under every tab.
func (a *editorApp) inspectorFooter() {
	p := appPalette()
	button := func(label string) ui.Element {
		return components.Button(label, components.ButtonOutline).Style(style.Grow(1), style.Height(28), style.Padding(0, 8))
	}
	ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8), style.Gap(4), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border)).Children(func() {
		button("Export…").PopoverMenuButton(a.exportMenu)
		button("Import…").PopoverMenuButton(a.importMenu)
		button("Present").Tooltip("Present (F5)").OnClick(a.cv.startPresent)
		if inBrowser {
			return
		}
		components.IconButton(lucide.Ellipsis(), "More actions", components.IconButtonPlain).Style(style.Width(28), style.Height(28), style.TextColor(p.muted)).
			PopoverMenuButton(func(m *ui.Menu) {
				label := "Open project folder"
				if a.activeProject() == nil {
					label = "Open document folder"
				}
				m.Item(label).Disabled(a.projectFolder() == "").OnClick(act(a.openProjectFolder))
			})
	})
}

// inspectorTabBar switches the right panel's view. The Design tab shows how
// many errors the design has.
func (a *editorApp) inspectorTabBar() {
	p := appPalette()
	errorCount := func() int { return a.cv.ErrorCount(findingIsError) }
	bar := ui.Row().Style(style.Width(style.Fill), style.Padding(8, 4), style.Gap(2), style.Align(style.Center), style.BorderWidth(1), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border))
	width := bar.Size()
	fits := func() bool {
		count := ""
		if n := errorCount(); n > 0 {
			count = strconv.Itoa(n)
		}
		// The bar's padding and gaps, and each tab's icon and padding.
		room := float32(8 + 2*2 + 3*26)
		if a.implementationTracked() {
			room += 2 + 26
		}
		return tabLabelsFit(width.Get().Width, room, "Properties", "Design", "Project", count)
	}
	bar.Children(func() {
		for _, tab := range inspectorTabs {
			chosen := func() bool { return a.rightTab() == tab.name }
			implementation := tab.name == "Implementation"
			iconOnly := func() bool { return implementation || !chosen() && !fits() }
			button := a.panelTab("inspector-tab-"+tab.name, tab.name, tab.icon, chosen, iconOnly, func() {
				if tab.name != "Design" {
					return
				}
				ui.Show(live(func() bool { return errorCount() > 0 }), func() {
					ui.Text(live(func() string { return strconv.Itoa(errorCount()) })).Style(style.FontSize(12), style.TextColor(p.danger))
				})
			})
			button.OnClick(func() {
				a.inspectorTab, a.inspectorSettings = tab.name, false
			})
			if implementation {
				button.Hidden(live(func() bool { return !a.implementationTracked() }))
			}
		}
	})
}

// propertiesKey is what the Properties tab is built around: the section or the
// layers selected, and their kinds. Edits to a layer leave it alone, so the
// fields keep the focus while it is edited; the fields follow the layer through
// bindings.
type propertiesKey struct{ section, layers, kinds string }

func (a *editorApp) propertiesKey() propertiesKey {
	s := a.cv
	if n := s.SelectedSection(); n != nil {
		return propertiesKey{section: n.ID}
	}
	var paths, kinds []string
	for _, e := range s.SelectionNodes() {
		paths, kinds = append(paths, e.Path()), append(kinds, e.Node.Type)
	}
	return propertiesKey{layers: strings.Join(paths, "\x00"), kinds: strings.Join(kinds, "\x00")}
}

// propertiesPanel is the properties of the selected layers, or of the design
// when nothing is selected.
func (a *editorApp) propertiesPanel() {
	s := a.cv
	ui.DynamicOn(live(a.propertiesKey), func(propertiesKey) {
		if n := s.SelectedSection(); n != nil {
			a.sectionInspector(n)
			return
		}
		a.implementationSection()
		sel := s.SelectionNodes()
		switch len(sel) {
		case 0:
			a.designSummary()
			a.designThemeSection()
			components.Text("Select a layer to edit its properties.").Style(style.TextColor(appPalette().muted))
			a.docInspector()
		case 1:
			a.nodeInspector(sel[0])
		default:
			components.Text(fmt.Sprintf("%d layers selected", len(sel)))
			a.multiInspector(sel)
			a.multiActions()
		}
		if len(sel) > 0 {
			a.exportSection(sel)
		}
	})
}

func (a *editorApp) docInspector() {
	s := a.cv
	rebuilt(func() {
		libErrs := s.Doc.LibErrors()
		for _, alias := range slices.Sorted(maps.Keys(libErrs)) {
			components.Text("Library " + alias + ": " + libErrs[alias].Error())
		}
	})
	a.metadataSection()
	a.missingFontsSection()
	rebuilt(func() {
		if missing := s.missingDependencies(); len(missing) > 0 {
			components.Text("Missing dependencies").Style(style.FontWeight(500))
			for _, m := range missing {
				components.Text(m)
			}
		}
	})
}

// settingsSection holds the app-level editor preferences (stored in
// prefs.json, not in the document).
func (a *editorApp) settingsSection() {
	p := appPalette()
	labelled := func(label string, field func()) {
		ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			components.Text(label).Style(style.FontSize(12), style.TextColor(p.muted))
			field()
		})
	}
	hideStepper := components.NumberInputOptions{HideStepper: true}
	ui.Column().Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
		components.Text("Editor settings").Style(style.FontSize(12), style.TextColor(p.muted))
		labelled("Nudge (px)", func() {
			components.NumberInput(pref(&appPrefs.NudgeSmall), 0.1, 100, 0.5, hideStepper).Style(style.Width(style.Fill), style.Height(30), style.Background(p.raised), style.FontSize(14)).Label("Nudge (px)")
		})
		labelled("Shift-nudge (px)", func() {
			components.NumberInput(pref(&appPrefs.NudgeBig), 1, 200, 1, hideStepper).Style(style.Width(style.Fill), style.Height(30), style.Background(p.raised), style.FontSize(14)).Label("Shift-nudge (px)")
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			components.Checkbox(pref(&appPrefs.WheelZoom), "Scroll to zoom").Style(style.FontSize(14))
			components.Checkbox(pref(&appPrefs.InvertWheel), "Invert zoom direction").Style(style.FontSize(14))
			components.Checkbox(pref(&appPrefs.SnapPixel), "Snap to pixel").Style(style.FontSize(14))
			components.Checkbox(pref(&appPrefs.PixelGrid), "Pixel grid (⌘')").Style(style.FontSize(14))
			components.Checkbox(pref(&appPrefs.ReduceMotion), "Reduce motion").Style(style.FontSize(14))
		})
		labelled("Appearance", func() {
			appearance := bound(func() string { return appPrefs.Appearance }, setAppearance)
			ui.Select(appearance, []string{"system", "light", "dark"}).Style(style.Width(style.Fill), style.Height(30), style.Background(p.bg)).Label("Appearance")
		})
	})
}

func (a *editorApp) newBrowserNode() {
	s := a.cv
	_ = s.WS.EditSimple("New browser node", func(d *ble.Document) {
		d.AddChild(s.DrawParent(), ble.NewNode(d.NewID("browser"), "browser", map[string]any{
			"name": "Browser", "x": 80.0, "y": 80.0, "width": 800.0, "height": 600.0,
			"url": "https://example.com/", "zoom": 1.0, "scrollX": 0.0, "scrollY": 0.0,
			"cornerRadius": 12.0, "stroke": "#202430", "strokeWidth": 1.0,
		}))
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
		defer errorreport.RecoverAndRepanicWithTags("editorApp.saveLibrary", "editor")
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

func (a *editorApp) multiActions() {
	s := a.cv
	components.Button("Group (⌘G)", components.ButtonSecondary).OnClick(s.groupSelection)
	components.Button("Create component", components.ButtonSecondary).OnClick(s.createComponent)
	components.Button("Duplicate (⌘D)", components.ButtonSecondary).OnClick(s.duplicate)
	components.Button("Delete", components.ButtonSecondary).OnClick(s.deleteSelection)
}

func propStr(s *session.Session, e *ble.Expanded, key string) string {
	v, ok := s.Doc.EvalStr(e.Node, key, s.Doc.ThemeAt(e))
	if !ok {
		if raw, ok2 := e.Node.Get(key); ok2 {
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
	line := style.RGBA(160, 80, 220, 0.4)
	p.Clip(r, 0, func() {
		for off := -r.H; off < r.W; off += gap {
			p.Line(r.X+off, r.Y+r.H, r.X+off+r.H, r.Y, 1, line)
		}
	})
	p.Border(r, style.RGBA(160, 80, 220, 0.55), 1, 0)
}

func (a *editorApp) numField(e *ble.Expanded, key, label string, lo, hi float64) {
	a.inspectorField(e, key, label, "number", lo, hi)
}

func (a *editorApp) strField(e *ble.Expanded, key, label string) {
	a.inspectorField(e, key, label, "string", 0, 0)
}

func (a *editorApp) colorField(e *ble.Expanded, key, label string) {
	a.inspectorField(e, key, label, "color", 0, 0)
}

func (a *editorApp) nodeInspector(e *ble.Expanded) {
	s := a.cv
	n := e.Node
	cur := a.current(e)

	a.layerHeader(e)
	a.fieldLegend()
	a.alignmentSection()

	if ref, path := s.RefOwner(e); ref != nil {
		components.Text("◇ Instance of " + ref.Str("ref"))
		if path != "" {
			components.Text("Descendant " + path + " — edits write overrides")
		}
	}
	a.slotSection(e)

	if n.Type == "icon" {
		a.iconPicker(e)
	}

	a.frameThemeSection([]*ble.Expanded{e})
	a.positionSection(e)
	a.autoLayoutSection(e)
	a.fillStrokeSection(e)
	a.layerMetadataSection(e)
	a.effectsSection(e)
	a.appearanceSection(e)
	if len(e.Children) > 0 {
		a.selectionColorsSection([]*ble.Expanded{e})
	}

	if n.Type == "text" || n.Type == "note" {
		inspectorSection("Typography", func() {
			a.strField(e, "content", "Content")
			a.inspectorField(e, "fontFamily", "Font", "font", 0, 0)
			a.missingFontNote(e)
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				a.numField(e, "fontSize", "Size", 1, 400)
				a.numField(e, "fontWeight", "Weight", 1, 1000)
			})
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				a.numField(e, "lineHeight", "Line", 0, 10)
				a.numField(e, "letterSpacing", "Spacing", -20, 100)
			})
			if n.Type == "note" {
				a.colorField(e, "fill", "Color")
			}
			a.strField(e, "fontStyle", "Style")
			a.selectField(e, "textAlign", "Align", "left", []string{"left", "center", "right", "justify"})
			a.selectField(e, "textGrowth", "Resize", "auto", []string{"auto", "fixed-width", "fixed-width-height"})
		})
	}
	if n.Type == "note" {
		a.colorField(e, "color", "Note color")
	}
	if n.Type == "polygon" {
		fieldRow(func() { a.numField(e, "polygonCount", "Sides", 3, 24) })
	}
	if n.Type == "path" {
		components.Button("Edit points", components.ButtonSecondary).OnClick(func() { s.enterPathEdit(e) })
	}

	// browser node: persisted live-page state + live window
	if n.Type == "browser" {
		components.Text("Browser").Style(style.FontWeight(500))
		a.strField(e, "url", "URL")
		fieldRow(func() { a.numField(e, "zoom", "Zoom", 0.25, 4) })
		ui.Row().Style(style.Gap(4)).Children(func() {
			for _, d := range [][3]float64{{1280, 800, 0}, {768, 1024, 0}, {390, 844, 0}} {
				label := map[float64]string{1280: "Desktop", 768: "Tablet", 390: "Phone"}[d[0]]
				w, h := d[0], d[1]
				components.Button(label, components.ButtonSecondary).Key("dev-" + label).OnClick(func() {
					s.SetBrowserDevice(cur(), w, h)
				})
			}
		})
		components.Button("Open live view", components.ButtonSecondary).OnClick(func() {
			s.OpenBrowserWindow(cur())
		})
		ui.Show(live(func() bool { return s.BrowserPage(cur()) != nil }), func() {
			components.Button("Import page as layers", components.ButtonSecondary).OnClick(func() {
				if e := cur(); e != nil {
					a.importNodePage(s.BrowserPage(e), e)
				}
			})
			ui.Text(live(func() string {
				if p := s.BrowserPage(cur()); p != nil {
					return "Live: " + p.URL()
				}
				return ""
			}))
		})
	}

	// script node: typed inputs, errors, convert
	if n.Type == "script" {
		components.Text("Script").Style(style.FontWeight(500))
		a.strField(e, "scriptUri", "File")
		ui.DynamicOn(live(func() string { return a.scriptSignature(cur()) }), func(string) { a.scriptInputs(cur) })
		components.Button("Convert to layers", components.ButtonSecondary).OnClick(func() {
			if err := s.WS.ConvertScript(cur().Node, s.Measurer()); err != nil {
				s.Status = err.Error()
			}
		})
	}

	inspectorSection("Actions", func() {
		if n.Type != "frame" && n.Type != "group" {
			clip := bound(func() bool { return cur().Node.BoolOr("clip", false) }, func(v bool) {
				e := cur()
				a.showError(s.editProps("Set clip", e, func() { s.setProp(e, "clip", v) }))
			})
			ui.Checkbox(clip, "Clip content")
		}
		enabled := bound(func() bool { return cur().Node.BoolOr("enabled", true) }, func(v bool) {
			e := cur()
			a.showError(s.editProps("Set visible", e, func() { s.setProp(e, "enabled", v) }))
		})
		ui.Checkbox(enabled, "Visible")
		a.multiActions()
	})
}

// scriptSignature is what a script node's input fields are built from: the
// script's error and the names and types of its inputs.
func (a *editorApp) scriptSignature(e *ble.Expanded) string {
	if e == nil {
		return ""
	}
	r := a.cv.Doc.RunScript(e.Node, a.cv.Measurer())
	var sig strings.Builder
	if r.Err != nil {
		sig.WriteString(r.Err.Error())
	}
	for _, in := range r.Inputs {
		sig.WriteString("\x00" + in.Name + "\x00" + in.Type + "\x00" + in.Desc)
	}
	return sig.String()
}

// scriptInputs is the fields of a script node's inputs, and the error that
// stops it.
func (a *editorApp) scriptInputs(cur func() *ble.Expanded) {
	s := a.cv
	r := s.Doc.RunScript(cur().Node, s.Measurer())
	if r.Err != nil {
		components.Text("Error: " + r.Err.Error())
	}
	for _, in := range r.Inputs {
		value := func() any {
			if e := cur(); e != nil {
				raw, _ := e.Node.Get("inputs")
				if values, ok := raw.(map[string]any); ok {
					if x, ok := values[in.Name]; ok {
						return x
					}
				}
			}
			return in.Def
		}
		setInput := func(x any) {
			e := cur()
			if e == nil {
				return
			}
			_ = s.WS.EditSimple("Set input", func(_ *ble.Document) {
				mm := map[string]any{}
				raw, _ := e.Node.Get("inputs")
				m, _ := raw.(map[string]any)
				for k, val := range m {
					mm[k] = val
				}
				mm[in.Name] = x
				e.Node.Set("inputs", mm)
			})
		}
		switch in.Type {
		case "number":
			ui.NumberInput(bound(func() float64 { f, _ := value().(float64); return f }, func(v float64) { setInput(v) }), -1e9, 1e9, 1).Key("si-" + in.Name)
		case "boolean":
			ui.Checkbox(bound(func() bool { b, _ := value().(bool); return b }, func(v bool) { setInput(v) }), in.Name).Key("si-" + in.Name)
		default:
			ui.TextInput(bound(func() string { str, _ := value().(string); return str }, func(v string) { setInput(v) })).Placeholder(in.Name).Key("si-" + in.Name)
		}
		if in.Desc != "" {
			components.Text(in.Name + " — " + in.Desc)
		}
	}
}

// exportMenu is the Export… menu: the design as an image, a
// document or code, and as a library.
func (a *editorApp) exportMenu(m *ui.Menu) {
	s := a.cv
	m.Item("Export token JSON…").OnClick(act(a.beginTokenExport))
	export := func(m *ui.Menu, label, def string, fn func(string) error) {
		m.Item(label).OnClick(func() {
			go func() {
				defer errorreport.RecoverAndRepanicWithTags("editorApp.exportMenu", "editor")
				path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: label, DefaultPath: def})
				if err == nil && path != "" {
					if err := fn(path); err != nil {
						reportError(err)
					}
				}
			}()
		})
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
	m.Separator()
	m.Item("Save copy as .lib.ble").OnClick(act(a.saveLibrary))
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
		opts := c.opts
		opts.Assets = assets
		m.Item(c.label).OnClick(func() { go a.exportHTML(opts) })
	}
	m.Separator()
	label := "Images: embedded in the page"
	if s.HTMLFiles {
		label = "Images: copied to assets/"
	}
	m.Item(label).OnClick(act(func() { s.HTMLFiles = !s.HTMLFiles }))
}

// exportHTML asks where to write the design as HTML or React and writes it.
func (a *editorApp) exportHTML(opts markup.Options) {
	defer errorreport.RecoverAndRepanicWithTags("editorApp.htmlExportMenu", "editor")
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
		if _, err = a.cv.ExportHTMLAs(path, opts); err != nil {
			reportError(err)
		}
	}
}

// importMenu is the Import… menu: what can be brought into the design.
func (a *editorApp) importMenu(m *ui.Menu) {
	s := a.cv
	m.Item("Import token JSON…").OnClick(act(a.chooseTokenImport))
	pick := func(label string, exts []string, fn func(string) error) {
		m.Item(label).OnClick(func() {
			go func() {
				defer errorreport.RecoverAndRepanicWithTags("editorApp.importMenu", "editor")
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: label, Filters: []mygo.FileFilter{{Name: label, Extensions: exts}}})
				if err == nil && len(paths) > 0 {
					update(a.win, func() { reportError(fn(paths[0])) })
				}
			}()
		})
	}
	pick("Import image…", []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}, s.ImportImageFile)
	pick("Import SVG…", []string{"svg"}, s.ImportSVGFile)
}

func canvasAfterEdit(cv *canvas, changed func()) func() {
	return func() {
		changed()
		cv.loadMissingFonts()
		cv.loadIconifyIcons()
	}
}

func openCanvas(doc *mygo.Document[*ble.Document]) *canvas {
	s := newCanvas(designContent(doc))
	s.Status = startupNotice
	if p := doc.Path(); p != "" {
		s.Doc.SetDir(filepath.Dir(p))
		s.LoadDocumentFonts()
		s.reportMissingFiles()
		s.openHistory(doc, p)
	}
	if p := doc.Path(); p != "" && s.Doc.DesignSystem() != nil {
		s.systemSavedPath = ble.CanonicalDocumentPath(p)
		s.systemSavedBytes, _ = os.ReadFile(p) //nolint:gosec // G304: reads a design-system file inside the project
	}
	trackCommittedText(s.WS)
	trackUndoHistory(s.WS, doc)
	doc.OnClosed(func() { openWorkspaces.Delete(s.WS.Doc) })
	s.Save = doc.Save
	s.AfterEdit = canvasAfterEdit(s, doc.Changed)
	s.AfterReload = s.loadMissingFonts
	doc.OnStateChange(func(st mygo.DocumentState) {
		s.WS.Dirty = st.Edited
		if st.Path != "" {
			s.Doc.SetDir(filepath.Dir(st.Path))
		}
		s.refreshSavedSystem(st.Path, st.Conflict, st.Deleted)
	})
	doc.OnReload(func() {
		previous := s.Doc
		openWorkspaces.Delete(s.Doc)
		s.Doc = doc.Content()
		s.Doc.KeepViewThemes(previous)
		s.WS.Doc = s.Doc
		s.WS.ClearHistory()
		trackCommittedText(s.WS)
		if p := doc.Path(); p != "" {
			s.Doc.SetDir(filepath.Dir(p))
		}
		s.LoadDocumentFonts()
		s.loadMissingFonts()
		s.loadIconifyIcons()
		s.InvalidateLayout()
		appTools.LibraryReplaced(doc.Path(), s.Session)
	})
	return s
}
