package editor

// header.go: the editor window's chrome — the 44px header, the floating tool
// strip and the zoom and view control on the canvas.

import (
	"blueline/internal/session"
	"fmt"
	"slices"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// headerDragMinWidth keeps a strip of the header free of tabs, so the window
// can always be grabbed there however many designs are open.
const headerDragMinWidth = 48

// header is one row above the rail and the panels: the panel toggles, the
// open designs as tabs, undo and redo, the browser and the version history,
// then Export and Present. The bar itself moves the window; the buttons and
// tabs keep their clicks.
func (a *editorApp) header(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	left, right := titleBarInsets(c)
	divider := func() { ui.Column(c).Size(1, 16).Background(p.border) }
	iconButton := func(icon *ui.SVG, label string) ui.Element {
		return components.IconButton(c, icon, label, components.IconButtonPlain).Size(28, 28).Radius(6).TextColor(p.muted)
	}
	ui.Row(c).FillWidth().Height(titleBarHeight).Padding(0, right, 0, left).Gap(4).AlignItems(ui.Center).Background(p.bg).DragWindow().Children(func() {
		a.panelToggle(c, lucide.PanelLeft(), "Toggle left sidebar", &s.showLayers)
		ui.Row(c).Width(8)
		ui.ScrollHorizontal(c).MinWidth(0).Shrink(1).Height(32).Children(func() {
			ui.Row(c).Height(32).Gap(2).AlignItems(ui.Center).Children(func() {
				open := a.tabDocuments()
				for _, doc := range open {
					a.designTab(c, doc)
				}
				components.IconButton(c, lucide.Plus(), "New or open design", components.IconButtonCompact).Size(24, 24).Radius(6).TextColor(p.tertiary).
					PopoverMenuButton(func(m *ui.Menu) { a.newTabMenu(m, open) })
			})
		})
		ui.Spacer(c).Grow(1).MinWidth(headerDragMinWidth).FillHeight().DragWindow()
		iconButton(lucide.Undo2(), "Undo").Disabled(s.WS.UndoLabel() == "").OnClick(func() { s.WS.Undo() })
		iconButton(lucide.Redo2(), "Redo").Disabled(s.WS.RedoLabel() == "").OnClick(func() { s.WS.Redo() })
		iconButton(lucide.LayoutGrid(), "Tidy canvas").Disabled(!s.canMosaic()).OnClick(s.mosaic)
		divider()
		browserLabel := "Open browser"
		if a.browser.open {
			browserLabel = "Close browser"
		}
		browser := iconButton(lucide.Globe(), browserLabel).OnClick(a.toggleBrowser)
		if a.browser.open {
			browser.Background(p.accent).TextColor(c.Theme().AccentText)
		}
		if a.doc != nil {
			iconButton(lucide.Clock(), "Browse Versions…").Disabled(a.doc.Path() == "").OnClick(a.openVersionBrowser)
		}
		components.Button(c, "Export", components.ButtonSecondary).Height(28).Padding(0, 12).PopoverMenuButton(a.exportMenu)
		components.Button(c, "", components.ButtonSecondary).Label("Present").Height(28).Padding(0, 12).Background(p.text).Tooltip("Present (F5)").
			OnClick(s.startPresent).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Play()).Size(14, 14).TextColor(p.bg)
				components.Text(c, "Present").FontSize(13).FontWeight(500).TextColor(p.bg)
			})
		})
		divider()
		a.panelToggle(c, lucide.PanelRight(), "Toggle inspector", &s.showInspector)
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
func (a *editorApp) toolStrip(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	ui.Column(c).Absolute().Left(12).Top(12).Width(40).Padding(4).Gap(2).AlignItems(ui.Center).Background(p.panel).Border(1, p.border).Radius(10).
		Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16)).Children(func() {
		for i, group := range toolGroups {
			if i > 0 {
				ui.Column(c).Size(20, 1).Background(p.border).Margin(3, 0)
			}
			for _, kind := range group {
				if kind == session.ToolRect {
					a.shapeButton(c)
					continue
				}
				b := components.IconButton(c, toolIcons[kind](), toolLabel(kind), components.IconButtonPlain).Size(32, 32).Radius(6).TextColor(p.muted)
				if s.Tool == kind {
					b.Background(p.accent).TextColor(c.Theme().AccentText)
				}
				b.OnClick(func() { s.chooseTool(kind) })
			}
		}
	})
}

func (a *editorApp) shapeButton(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	active := slices.Contains(shapeTools, s.Tool)
	if active {
		s.shape = s.Tool
	}
	shape := s.shape
	if shape == session.ToolSelect {
		shape = session.ToolRect
	}
	b := components.IconButton(c, toolIcons[shape](), "Shape", components.IconButtonPlain).Size(32, 32).Radius(6).TextColor(p.muted)
	if active {
		b.Background(p.accent).TextColor(c.Theme().AccentText)
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, kind := range shapeTools {
			item := m.Item(toolLabel(kind)).Checked(s.Tool == kind)
			for _, t := range toolOrder {
				if t.kind == kind {
					item.Shortcut(0, t.key)
				}
			}
			if item.Chosen() {
				s.Tool = kind
			}
		}
		m.Separator()
		if m.Item("Browser").Chosen() {
			a.newBrowserNode()
		}
	})
}

// zoomControl is the canvas's bottom-right corner: the zoom level, which
// opens zooming, snapping and the editor's settings.
func (a *editorApp) zoomControl(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	ui.Row(c).Absolute().Right(16).Bottom(16).Children(func() {
		components.Button(c, "", components.ButtonGhost).Height(32).Padding(0, 8, 0, 12).Background(p.panel).Border(1, p.border).Radius(6).Label("Zoom level").
			PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("Zoom to fit").Shortcut(ui.Shift, ui.Key1).Chosen() {
					s.zoomFitAll()
				}
				if m.Item("Zoom to 100%").Shortcut(ui.Cmd, ui.Key0).Chosen() {
					s.zoomCentre(1 / s.zoom)
				}
				if m.Item("Zoom in").Shortcut(ui.Cmd, ui.KeyEqual).Chosen() {
					s.zoomCentre(1.25)
				}
				if m.Item("Zoom out").Shortcut(ui.Cmd, ui.KeyMinus).Chosen() {
					s.zoomCentre(1 / 1.25)
				}
				m.Separator()
				if m.Item("Snap to objects").Checked(s.snapOn).Chosen() {
					s.snapOn = !s.snapOn
				}
				if m.Item("Pixel units").Checked(appPrefs.SnapPixel).Chosen() {
					appPrefs.SnapPixel = !appPrefs.SnapPixel
					appPrefs.save()
				}
				if m.Item("Pixel grid").Checked(appPrefs.PixelGrid).Chosen() {
					appPrefs.PixelGrid = !appPrefs.PixelGrid
					appPrefs.save()
				}
				m.Separator()
				if m.Item("Editor settings…").Chosen() {
					s.showInspector = true
					a.inspectorSettings = true
				}
				if m.Item("Keyboard shortcuts").Chosen() {
					openShortcuts()
				}
			}).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				components.Text(c, fmt.Sprintf("%.0f%%", s.zoom*100)).FontSize(13)
				components.Icon(c, lucide.ChevronDown()).Size(12, 12).TextColor(p.tertiary)
			})
		})
	})
}

// statusNotice floats the canvas's last message, such as why an action did
// nothing, in the bottom-left corner. A design whose file changed on disk,
// was deleted or cannot be written says so there too.
func (a *editorApp) statusNotice(c *ui.Context) {
	status := a.cv.Status
	if status == "" {
		if errors := a.cv.BindingErrors(); len(errors) > 0 {
			status = errors[0]
		}
	}
	if st := a.docState(); status == "" && (st.Conflict || st.Deleted || st.ReadOnly) {
		status = a.documentStatus()
	}
	if status == "" {
		return
	}
	p := appPalette(c)
	ui.Row(c).Absolute().Left(16).Bottom(16).MaxWidth(480).Padding(0, 4, 0, 12).Gap(4).AlignItems(ui.Center).Background(p.panel).Border(1, p.border).Radius(6).Children(func() {
		components.Text(c, status).FontSize(13).TextColor(p.muted).SingleLine().MinWidth(0)
		components.IconButton(c, lucide.X(), "Dismiss message", components.IconButtonCompact).Size(24, 24).TextColor(p.tertiary).OnClick(func() { a.cv.Status = "" })
	})
}

func (a *editorApp) docState() mygo.DocumentState {
	if a.doc == nil {
		return mygo.DocumentState{}
	}
	return a.doc.State()
}
