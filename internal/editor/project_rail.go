package editor

import (
	"runtime"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

const (
	railWidth    = 56
	railTileSize = 36
)

// running reports whether the project's agent is working on a turn.
func (s *workspace) running() bool { return s.agent.running }

// edited reports whether any of the project's open designs has unsaved
// changes.
func (s *workspace) edited() bool {
	for _, app := range s.tabs {
		if app.doc.State().Edited {
			return true
		}
	}
	return false
}

// projectRail is the column down the window's left edge: the way home, a tile
// for each open project, the project menu and Settings.
func (a *editorApp) projectRail(c *ui.Context) {
	p := appPalette(c)
	w := a.space.window
	ui.Column(c).Width(railWidth).FillHeight().Padding(8, 0).Gap(8).AlignItems(ui.Center).
		Background(p.bg).Border(1, p.border).BorderWidth(0, 1, 0, 0).Children(func() {
		components.IconButton(c, lucide.House(), "Home", components.IconButtonPlain).Size(railTileSize, railTileSize).
			Radius(10).TextColor(p.muted).OnClick(openDashboard)
		ui.Column(c).Width(24).Height(1).Background(p.border)
		for _, s := range w.spaces {
			a.projectTile(c, s, s == a.space)
		}
		add := components.IconButton(c, lucide.Plus(), "Open project", components.IconButtonPlain).Size(railTileSize, railTileSize).
			Radius(10).TextColor(p.muted).Border(1, p.border)
		add.OnClick(func() { a.nav.switcher = !a.nav.switcher })
		a.projectMenu(c, add)
		ui.Spacer(c).Grow(1)
		components.IconButton(c, lucide.Settings(), "Settings", components.IconButtonPlain).Size(railTileSize, railTileSize).
			Radius(10).TextColor(p.muted).OnClick(openSettings)
	})
}

// projectTile is a project's monogram on the rail. The active project's is
// filled with the accent and has an indicator at the rail's edge; a dot at
// the corner shows a running agent turn, else unsaved changes.
func (a *editorApp) projectTile(c *ui.Context, s *workspace, active bool) {
	p, agent := appPalette(c), appAgentPalette(c)
	w := s.window
	cell := ui.Row(c.Key("rail-"+s.key)).Width(railWidth).Height(railTileSize).Padding(0, 0, 0, 10)
	cell.Children(func() {
		tile := components.Button(c, monogram(s.name), components.ButtonGhost).Size(railTileSize, railTileSize).Padding(0).Radius(10).
			FontSize(12).FontWeight(500).Label("Project " + s.name).Background(p.raised).TextColor(p.text)
		if active {
			tile.Background(p.accent).TextColor(c.Theme().AccentText)
			ui.Box(c).Absolute().Left(0).Top(8).Size(3, 20).Radius(4).Background(p.accent)
		}
		tile.OnClick(func() { w.switchTo(s) })
		dot := ui.Color{}
		switch {
		case s.running():
			dot = p.accent
		case s.edited():
			dot = agent.warning
		}
		if dot != (ui.Color{}) {
			ui.Box(c).Absolute().Left(39).Top(-1).Size(10, 10).Radius(5).Background(dot).Border(2, p.bg)
		}
	})
	if cell.Hovered() {
		w.cardKey = s.key
	}
	if w.cardKey == s.key {
		a.projectCard(c, cell, s)
	}
}

// projectCard is the hover card beside a tile: the project, what its agent is
// doing, and its open designs.
func (a *editorApp) projectCard(c *ui.Context, anchor ui.Element, s *workspace) {
	p, w := appPalette(c), s.window
	open := true
	ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopRight, ui.AnchorTopLeft).Column().Width(260).Padding(12).Gap(8).
			Background(p.panel).Border(1, p.border).Radius(10).TextColor(p.text).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .4)).Children(func() {
			if !anchor.Hovered() && !panel.Hovered() {
				w.cardKey = ""
			}
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				components.Text(c, s.name).FontSize(14).SingleLine()
				components.Text(c, displayProjectPath(s.key)).FontSize(12).FontWeight(500).TextColor(p.muted).SingleLine()
			})
			if s.running() && s.last != nil {
				ui.Row(c).FillWidth().Gap(8).Padding(4, 8).AlignItems(ui.Center).Radius(6).Background(p.subtle).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(p.accent)
					components.Text(c, "Agent running · "+s.last.State().Name).FontSize(12).FontWeight(500).SingleLine()
				})
			}
			components.Text(c, "OPEN FILES").FontSize(12).FontWeight(500).TextColor(p.muted)
			for _, app := range s.tabs {
				doc := app.doc
				row := components.Button(c.Key("card-"+doc.Path()), "", components.ButtonGhost).FillWidth().Height(30).Padding(0, 8).
					TextAlign(ui.Start).Label(doc.State().Name)
				if doc == s.last {
					row.Background(p.raised)
				}
				row.Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						components.Icon(c, lucide.FileImage()).Size(16, 16)
						components.Text(c, doc.State().Name).FontSize(14).SingleLine().Grow(1).MinWidth(0)
					})
				}).OnClick(func() {
					w.cardKey = ""
					doc.Select()
				})
			}
			components.Text(c, shortcutHint()+"1–9 switches projects").FontSize(12).FontWeight(500).TextColor(p.muted)
		})
	})
}

func shortcutHint() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}
