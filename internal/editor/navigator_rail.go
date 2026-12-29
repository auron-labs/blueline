package editor

// navigator_rail.go: the rail that stands in for the collapsed sidebar: the
// way home and a tile for each project.

import (
	"slices"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const (
	railWidth    = 56
	railTileSize = 36
)

// navigatorColumnWidth is the width of what stands left of the page: the
// sidebar, or its rail while it is collapsed.
func (p *prefs) navigatorColumnWidth() float32 {
	if !p.navigatorShown() {
		return railWidth
	}
	return navigatorSize.width(p.NavigatorWidth)
}

// navigatorRail is the collapsed sidebar. Its tiles are in the sidebar's order,
// so ⌘1–9 counts down them.
func (w *editorWindow) navigatorRail() {
	p := palette
	ui.Column().Label("Project rail").Style(style.Width(railWidth), style.Height(style.Fill), style.NoShrink(true), style.Background(p.bg)).Children(func() {
		// The title bar runs on across the rail, under the window controls.
		ui.Row().Style(style.Width(style.Fill), style.Height(titleBarHeight), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border)).DragWindow()
		ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Padding(8, 0, 0), style.Gap(8), style.Align(style.Center), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.border)).Children(func() {
			navButton(lucide.PanelLeft(), "Show sidebar", railTileSize).OnClick(func() { w.sh.prefs.setNavigatorShown(true) })
			onHome := live(func() bool { return w.editor() == nil && !w.settings })
			navButton(lucide.House(), "Home", railTileSize).
				Style(style.Checked(style.Background(p.raised), style.TextColor(p.text))).
				Selected(onHome).OnClick(w.showHome)
			ui.Box().Style(style.Width(24), style.Height(1), style.NoShrink(true), style.Background(p.border))
			ui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(2, 0, 8), style.Gap(8)).Children(func() {
					ui.For(live(func() []*workspace { return slices.Clone(w.spaces) }), func(s *workspace) *workspace { return s }, w.railTile)
				})
			})
		})
	})
}

// railTile is a project's initials in its colour. The project shown is raised,
// with a bar at the window's edge.
func (w *editorWindow) railTile(s *workspace) {
	p := palette
	chosen := live(func() bool {
		app := w.editor()
		return app != nil && app.space == s
	})
	name := live(s.title)
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.Center)).Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top((railTileSize-20)/2), style.Width(3), style.Height(20), style.Radius(2), style.Background(p.text)).
			Hidden(live(func() bool { return !chosen() }))
		components.Button("", components.ButtonGhost).Label(live(func() string { return "Project " + name() })).Tooltip(name).
			Style(style.Width(railTileSize), style.Height(railTileSize), style.Padding(0), style.Radius(6), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border),
				style.Checked(style.Background(p.raised), style.BorderColor(p.strong))).
			Selected(chosen).
			OnClick(func() { w.switchToIndex(slices.Index(w.spaces, s)) }).
			Children(func() {
				ui.Text(live(func() string { return monogram(name()) })).
					Style(style.FontSize(13), style.FontWeight(500), style.TextColor(live(func() style.Color { return projectColor(name()) })))
			})
		// On the tile's top right corner.
		ui.Box().Style(style.Position(style.Absolute), style.Left((railWidth+railTileSize)/2-4), style.Top(-1)).Children(func() {
			navDot("Agent replied", p.danger, func() bool { return s.unseenReply })
		})
	})
}
