package editor

// app.go: a design's editor and its layout: the left panel, the canvas and the
// inspector, and the tabs of both panels. The Layers tab, the canvas, the
// inspector and the Export and Import menus have files of their own.

import (
	"blueline/internal/ble"
	"strconv"

	"github.com/auron-labs/mygo"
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
	layerMetaFocus       int    // bumped to focus the new-entry key field
	layerMetaAdding      string // the layer whose empty Metadata section shows the new-entry row
	metadataValue        string
	metadataAdding       bool // the empty Metadata section shows the new-entry row
	metadataFocus        int  // bumped to focus the new-entry key field
	systemDialog         systemDocumentDialog
	systemError          string
	systemPicker         systemPickerState
	issues               designIssues
	checked              checkedDesign
	libraryError         libraryFailure // why a library could not be added to or dropped from the design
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
	exportOpen           bool                // the Export section shows its choices
	paint                paintTarget         // whose paint choices show beside the inspector
	paintQuery           string              // the colour token search of those choices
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
	a.checked.loop = checkAfterShown(a)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(palette.bg)).Children(func() {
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
}

// isSystem is whether the design is a design system.
func (a *editorApp) isSystem() bool { return a.cv.Doc.DesignSystem() != nil }

// showsCatalogue is whether the design system's catalogue replaces the canvas.
func (a *editorApp) showsCatalogue() bool { return a.isSystem() && a.catalogue.view == 0 }

func (a *editorApp) sidebar() {
	p := palette
	ui.Column().Style(style.Width(live(func() float32 { return sidebarSize.width(a.cv.sh.prefs.SidebarWidth) })), style.MinWidth(sidebarSize.min), style.Height(style.Fill), style.Background(p.panel), style.BorderWidth(1), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.border)).Children(func() {
		resizeHandle(a.cv.sh.prefs, "sidebar-resize", "Resize left sidebar", sidebarSize, &a.cv.sh.prefs.SidebarWidth, true, &a.canvasWidth)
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
	p := palette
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
