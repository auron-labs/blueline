package editor

// header.go: the editor's chrome — the 44px header, the floating tool
// strip and the zoom and view control on the canvas.

import (
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// header is one row above the panels: the path to the design, then the
// buttons for history, the canvas and the panels. A design system also has
// its view switch, and in the catalogue the buttons for its tokens, history
// and panels only.
func (a *editorApp) header() {
	s := a.cv
	p := palette
	iconButton := func(icon *ui.SVG, label string) ui.Element {
		return components.IconButton(icon, label, components.IconButtonPlain).Style(style.Width(28), style.Height(28), style.Radius(6), style.TextColor(p.muted))
	}
	// pressed raises a button while what it shows is on.
	pressed := func(button ui.Element, on func() bool) ui.Element {
		return button.Style(style.When(live(on), style.Background(p.raised), style.TextColor(p.text)))
	}
	prefs := a.cv.sh.prefs
	besideSidebar := func() bool { return a.space != nil && prefs.navigatorShown() }
	titleRow(besideSidebar).Children(func() {
		if a.space != nil {
			ui.Show(live(func() bool { return !prefs.navigatorShown() }), func() { showNavigatorButton(prefs) })
		}
		a.breadcrumb()
		ui.Show(live(a.isSystem), a.systemViewSwitch)
		ui.Spacer().Style(style.Grow(1))
		separator := func() { ui.Column().Style(style.Width(1), style.Height(16), style.Background(p.border)) }
		history := func() {
			iconButton(lucide.Undo2(), "Undo").Disabled(live(func() bool { return s.WS.UndoLabel() == "" })).OnClick(func() { s.WS.Undo() })
			iconButton(lucide.Redo2(), "Redo").Disabled(live(func() bool { return s.WS.RedoLabel() == "" })).OnClick(func() { s.WS.Redo() })
		}
		inspectorToggle := func() {
			pressed(iconButton(lucide.PanelRight(), "Toggle inspector"), func() bool { return s.showInspector }).
				OnClick(func() { s.showInspector = !s.showInspector })
		}
		catalogueActions := func() {
			a.tokenActions()
			separator()
			history()
			pressed(iconButton(lucide.Sparkles(), "Toggle agent"), func() bool { return a.catalogue.agentOpen }).
				OnClick(func() { a.catalogue.agentOpen = !a.catalogue.agentOpen })
			inspectorToggle()
		}
		canvasActions := func() {
			history()
			iconButton(lucide.LayoutGrid(), "Tidy canvas").Disabled(live(func() bool { return !s.canMosaic() })).OnClick(s.mosaic)
			pressed(iconButton(lucide.Globe(), "Open browser"), func() bool { return a.browser.open }).Label(live(func() string {
				if a.browser.open {
					return "Close browser"
				}
				return "Open browser"
			})).OnClick(a.toggleBrowser)
			if a.doc != nil {
				versions := pressed(iconButton(lucide.Clock(), "Browse Versions…"), a.versionsOpen).
					Disabled(a.doc.Path() == "").OnClick(a.toggleVersionBrowser)
				a.versionPopover(versions)
			}
			inspectorToggle()
		}
		ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Show(live(a.showsCatalogue), catalogueActions, canvasActions)
		})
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

func toolCommandID(kind session.Tool) string { return "tool." + strings.ToLower(toolLabel(kind)) }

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
	p := palette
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
	p := palette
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
					commandShortcut(a.cv.sh.prefs, item, toolCommandID(kind))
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
	p := palette
	ui.Row().Style(style.Position(style.Absolute), style.Right(16), style.Bottom(16)).Children(func() {
		components.Button("", components.ButtonGhost).Style(style.Height(32), style.Padding(0, 8, 0, 12), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border), style.Radius(6)).Label("Zoom level").
			PopoverMenuButton(func(m *ui.Menu) {
				commandItem(m, "Zoom to fit", "zoomFitAll", s)
				commandItem(m, "Zoom to 100%", "zoomActual", s)
				commandItem(m, "Zoom in", "zoomIn", s)
				commandItem(m, "Zoom out", "zoomOut", s)
				m.Separator()
				m.Item("Snap to objects").Checked(s.snapOn).OnClick(act(func() { s.snapOn = !s.snapOn }))
				m.Item("Pixel units").Checked(a.cv.sh.prefs.SnapPixel).OnClick(act(func() { commandByID("snapToPixel").do(s) }))
				m.Item("Pixel grid").Checked(a.cv.sh.prefs.PixelGrid).OnClick(act(func() { commandByID("pixelGrid").do(s) }))
				m.Separator()
				m.Item("Editor settings…").OnClick(act(func() {
					s.showInspector = true
					a.inspectorSettings = true
				}))
				m.Item("Keyboard shortcuts").OnClick(act(a.cv.sh.openShortcuts))
			}).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(live(func() string { return textfmt.Percent(s.zoom) })).Style(style.FontSize(13))
				components.Icon(lucide.ChevronDown()).Style(style.Width(12), style.Height(12), style.TextColor(p.tertiary))
			})
		})
	})
}

// statusNotice floats the canvas's last message, such as why an action did
// nothing, in the bottom-left corner, wrapping a long one. A design whose file changed on disk,
// was deleted or cannot be written says so there too.
func (a *editorApp) statusNotice() {
	status := func() string {
		if a.cv.Status != "" {
			return a.cv.Status
		}
		if err := a.checkedDesign().bindingError; err != "" {
			return err
		}
		if st := a.docState(); st.Conflict || st.Deleted || st.ReadOnly {
			return a.documentStatus()
		}
		return ""
	}
	p := palette
	ui.Show(live(func() bool { return status() != "" }), func() {
		// Held between the canvas's edges, so a narrow canvas keeps the button.
		ui.Row().Style(style.Position(style.Absolute), style.Left(16), style.Right(16), style.Bottom(16)).PassThrough(true).Children(func() {
			ui.Row().Style(style.MaxWidth(480), style.MinWidth(0), style.Padding(0, 4, 0, 12), style.Gap(4), style.Align(style.Center), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border), style.Radius(6)).Children(func() {
				// The padding leaves one line as tall as the button.
				ui.Text(live(status)).Style(style.FontSize(13), style.TextColor(p.muted), style.Wrap(true), style.MinWidth(0), style.Padding(4, 0))
				components.IconButton(lucide.X(), "Dismiss message", components.IconButtonCompact).Style(style.Width(24), style.Height(24), style.NoShrink(true), style.AlignSelf(style.Start), style.TextColor(p.tertiary)).OnClick(func() { a.cv.Status = "" })
			})
		})
	})
}

func (a *editorApp) docState() mygo.DocumentState {
	if a.doc == nil {
		return mygo.DocumentState{}
	}
	return a.doc.State()
}
