package editor

// header.go: the editor window's chrome — the 44px header, the floating tool
// strip and the zoom and view control on the canvas.

import (
	"blueline/internal/session"
	"fmt"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// headerDragMinWidth keeps a strip of the header free of tabs, so the window
// can always be grabbed there however many designs are open.
const headerDragMinWidth = 48

// header is one row above the rail and the panels: the panel toggles, the
// open designs as tabs, undo and redo, the browser and the version history,
// then Export and Present. The bar itself moves the window; the buttons and
// tabs keep their clicks.
func (a *editorApp) header() {
	s := a.cv
	p := appPalette()
	divider := func() {
		ui.Column().Style(style.Width(1), style.Height(16), style.Background(p.border))
	}
	iconButton := func(icon *ui.SVG, label string) ui.Element {
		return components.IconButton(icon, label, components.IconButtonPlain).Style(style.Width(28), style.Height(28), style.Radius(6), style.TextColor(p.muted))
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(titleBarHeight), titleBarPadding(), style.Gap(4), style.Align(style.Center), style.Background(p.bg)).DragWindow().Children(func() {
		a.panelToggle(lucide.PanelLeft(), "Toggle left sidebar", &s.showLayers)
		ui.Row().Style(style.Width(8))
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.MinWidth(0), style.Shrink(1), style.Height(32)).Children(func() {
			ui.Row().Style(style.Height(32), style.Gap(2), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(live(a.tabStripKey), func(string) {
					for _, doc := range a.tabDocuments() {
						a.designTab(doc)
					}
				})
				components.IconButton(lucide.Plus(), "New or open design", components.IconButtonCompact).Style(style.Width(24), style.Height(24), style.Radius(6), style.TextColor(p.tertiary)).
					PopoverMenuButton(func(m *ui.Menu) { a.newTabMenu(m, a.tabDocuments()) })
			})
		})
		ui.Spacer().Style(style.Grow(1), style.MinWidth(headerDragMinWidth), style.Height(style.Fill)).DragWindow()
		iconButton(lucide.Undo2(), "Undo").Disabled(live(func() bool { return s.WS.UndoLabel() == "" })).OnClick(func() { s.WS.Undo() })
		iconButton(lucide.Redo2(), "Redo").Disabled(live(func() bool { return s.WS.RedoLabel() == "" })).OnClick(func() { s.WS.Redo() })
		iconButton(lucide.LayoutGrid(), "Tidy canvas").Disabled(live(func() bool { return !s.canMosaic() })).OnClick(s.mosaic)
		divider()
		iconButton(lucide.Globe(), "Open browser").Label(live(func() string {
			if a.browser.open {
				return "Close browser"
			}
			return "Open browser"
		})).Style(style.When(live(func() bool { return a.browser.open }), style.Background(p.accent), style.TextColor(style.Palette.AccentText))).OnClick(a.toggleBrowser)
		if a.doc != nil {
			iconButton(lucide.Clock(), "Browse Versions…").Disabled(a.doc.Path() == "").OnClick(a.openVersionBrowser)
		}
		components.Button("Export", components.ButtonSecondary).Style(style.Height(28), style.Padding(0, 12)).PopoverMenuButton(a.exportMenu)
		components.Button("", components.ButtonSecondary).Label("Present").Style(style.Height(28), style.Padding(0, 12), style.Background(p.text)).Tooltip("Present (F5)").
			OnClick(s.startPresent).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Icon(lucide.Play()).Style(style.Width(14), style.Height(14), style.TextColor(p.bg))
				components.Text("Present").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.bg))
			})
		})
		divider()
		a.panelToggle(lucide.PanelRight(), "Toggle inspector", &s.showInspector)
	})
}

// toolGroups are the tool strip's buttons: the tools of one group sit
// together, a hairline apart from the next. Ellipse, line and polygon are
// chosen from the shape tool's menu.
var toolGroups = [][]session.Tool{
	{session.ToolSelect, session.ToolHand, session.ToolScale},
	{session.ToolFrame, session.ToolSection, session.ToolRect, session.ToolText, session.ToolPen},
	{session.ToolNote, session.ToolComment, session.ToolIcon},
}

// shapeTools are the tools the shape button chooses between.
var shapeTools = []session.Tool{session.ToolRect, session.ToolEllipse, session.ToolLine, session.ToolPolygon}

var toolIcons = map[session.Tool]func() *ui.SVG{
	session.ToolSelect: lucide.MousePointer2, session.ToolHand: lucide.Hand, session.ToolScale: lucide.Scaling,
	session.ToolFrame: lucide.Frame, session.ToolRect: lucide.Square, session.ToolEllipse: lucide.Circle,
	session.ToolLine: lucide.Minus, session.ToolPolygon: lucide.Pentagon, session.ToolText: lucide.Type,
	session.ToolPen: lucide.PenTool, session.ToolNote: lucide.StickyNote, session.ToolComment: lucide.MessageSquare,
	session.ToolIcon: lucide.Shapes, session.ToolSection: lucide.SquareDashed,
}

func toolLabel(kind session.Tool) string {
	for _, t := range toolOrder {
		if t.kind == kind {
			return t.label
		}
	}
	return ""
}

// toolStrip floats over the canvas's left edge. The shape button shows the
// shape tool last chosen and opens the others.
func (a *editorApp) toolStrip() {
	s := a.cv
	p := appPalette()
	ui.Column().Style(style.Position(style.Absolute), style.Left(12), style.Top(12), style.Width(40), style.Padding(4), style.Gap(2), style.Align(style.Center), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border), style.Radius(10), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: 0, Color: style.RGBA(0, 0, 0, .16)})).Children(func() {
		for i, group := range toolGroups {
			if i > 0 {
				ui.Column().Style(style.Width(20), style.Height(1), style.Background(p.border), style.Margin(3, 0))
			}
			for _, kind := range group {
				if kind == session.ToolRect {
					a.shapeButton()
					continue
				}
				components.IconButton(toolIcons[kind](), toolLabel(kind), components.IconButtonPlain).Style(style.Width(32), style.Height(32), style.Radius(6), style.TextColor(p.muted),
					style.When(live(func() bool { return s.Tool == kind }), style.Background(p.accent), style.TextColor(style.Palette.AccentText))).
					OnClick(func() { s.chooseTool(kind) })
			}
		}
	})
}

func (a *editorApp) shapeButton() {
	s := a.cv
	p := appPalette()
	active := func() bool { return slices.Contains(shapeTools, s.Tool) }
	// The button shows the shape tool last chosen.
	shown := func() session.Tool {
		if active() {
			s.shape = s.Tool
		}
		if s.shape == session.ToolSelect {
			return session.ToolRect
		}
		return s.shape
	}
	ui.DynamicOn(live(shown), func(shape session.Tool) {
		components.IconButton(toolIcons[shape](), "Shape", components.IconButtonPlain).Style(style.Width(32), style.Height(32), style.Radius(6), style.TextColor(p.muted),
			style.When(live(active), style.Background(p.accent), style.TextColor(style.Palette.AccentText))).
			PopoverMenuButton(func(m *ui.Menu) {
				for _, kind := range shapeTools {
					item := m.Item(toolLabel(kind)).Checked(s.Tool == kind).OnClick(act(func() { s.Tool = kind }))
					commandShortcut(item, "tool."+strings.ToLower(toolLabel(kind)))
				}
				m.Separator()
				m.Item("Browser").OnClick(act(a.newBrowserNode))
			})
	})
}

// zoomControl is the canvas's bottom-right corner: the zoom level, which
// opens zooming, snapping and the editor's settings.
func (a *editorApp) zoomControl() {
	s := a.cv
	p := appPalette()
	ui.Row().Style(style.Position(style.Absolute), style.Right(16), style.Bottom(16)).Children(func() {
		components.Button("", components.ButtonGhost).Style(style.Height(32), style.Padding(0, 8, 0, 12), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border), style.Radius(6)).Label("Zoom level").
			PopoverMenuButton(func(m *ui.Menu) {
				commandShortcut(m.Item("Zoom to fit"), "zoomFitAll").OnClick(act(s.zoomFitAll))
				commandShortcut(m.Item("Zoom to 100%"), "zoomActual").OnClick(act(func() { s.zoomCentre(1 / s.zoom) }))
				commandShortcut(m.Item("Zoom in"), "zoomIn").OnClick(act(func() { s.zoomCentre(1.25) }))
				commandShortcut(m.Item("Zoom out"), "zoomOut").OnClick(act(func() { s.zoomCentre(1 / 1.25) }))
				m.Separator()
				m.Item("Snap to objects").Checked(s.snapOn).OnClick(act(func() { s.snapOn = !s.snapOn }))
				m.Item("Pixel units").Checked(appPrefs.SnapPixel).OnClick(act(func() {
					appPrefs.SnapPixel = !appPrefs.SnapPixel
					appPrefs.save()
				}))
				m.Item("Pixel grid").Checked(appPrefs.PixelGrid).OnClick(act(func() {
					appPrefs.PixelGrid = !appPrefs.PixelGrid
					appPrefs.save()
				}))
				m.Separator()
				m.Item("Editor settings…").OnClick(act(func() {
					s.showInspector = true
					a.inspectorSettings = true
				}))
				m.Item("Keyboard shortcuts").OnClick(act(openShortcuts))
			}).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(live(func() string { return fmt.Sprintf("%.0f%%", s.zoom*100) })).Style(style.FontSize(13))
				components.Icon(lucide.ChevronDown()).Style(style.Width(12), style.Height(12), style.TextColor(p.tertiary))
			})
		})
	})
}

// statusNotice floats the canvas's last message, such as why an action did
// nothing, in the bottom-left corner. A design whose file changed on disk,
// was deleted or cannot be written says so there too.
func (a *editorApp) statusNotice() {
	status := func() string {
		if a.cv.Status != "" {
			return a.cv.Status
		}
		if errors := a.cv.BindingErrors(); len(errors) > 0 {
			return errors[0]
		}
		if st := a.docState(); st.Conflict || st.Deleted || st.ReadOnly {
			return a.documentStatus()
		}
		return ""
	}
	p := appPalette()
	ui.Show(live(func() bool { return status() != "" }), func() {
		ui.Row().Style(style.Position(style.Absolute), style.Left(16), style.Bottom(16), style.MaxWidth(480), style.Padding(0, 4, 0, 12), style.Gap(4), style.Align(style.Center), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border), style.Radius(6)).Children(func() {
			ui.Text(live(status)).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true), style.MinWidth(0))
			components.IconButton(lucide.X(), "Dismiss message", components.IconButtonCompact).Style(style.Width(24), style.Height(24), style.TextColor(p.tertiary)).OnClick(func() { a.cv.Status = "" })
		})
	})
}

func (a *editorApp) docState() mygo.DocumentState {
	if a.doc == nil {
		return mygo.DocumentState{}
	}
	return a.doc.State()
}
