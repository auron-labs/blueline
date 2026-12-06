package editor

import (
	"blueline/internal/projects"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

// folder is the folder the workspace stands for: the project's, or that of
// the design outside every project, "" for an unsaved one.
func (s *workspace) folder() string {
	if s.key != "" || s.last == nil || s.last.Path() == "" {
		return s.key
	}
	return filepath.Dir(s.last.Path())
}

// projectColors are the design system's color.project.1–8, dark then light.
var projectColors = [8][2]ui.Color{
	{ui.Hex("#4C7DFF"), ui.Hex("#2F5FE8")},
	{ui.Hex("#8B5CF6"), ui.Hex("#7C3AED")},
	{ui.Hex("#DB4F95"), ui.Hex("#C2337A")},
	{ui.Hex("#E0693A"), ui.Hex("#C2541F")},
	{ui.Hex("#B8860B"), ui.Hex("#9A6B00")},
	{ui.Hex("#2E9E62"), ui.Hex("#15803D")},
	{ui.Hex("#1F9488"), ui.Hex("#0F766E")},
	{ui.Hex("#2B8FCC"), ui.Hex("#0369A1")},
}

// projectColorIndex picks a project's colour, color.project.1–8, from its
// name: djb2 of the lowercase name, so a name has the same colour on every
// machine.
func projectColorIndex(name string) int {
	var h uint32 = 5381
	for _, r := range strings.ToLower(name) {
		h = h*33 + uint32(r) //nolint:gosec // a rune from ranging over a string is a valid, non-negative code point
	}
	return int(h%8) + 1
}

func projectColor(c *ui.Context, name string) ui.Color {
	pair := projectColors[projectColorIndex(name)-1]
	if c.Theme().Dark {
		return pair[0]
	}
	return pair[1]
}

// projectInk is color.project.on, the initials on a project's colour.
func projectInk(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#0E0E10")
	}
	return ui.Hex("#FFFFFF")
}

// projectRail is the column down the window's left edge: the way home, a tile
// for each open project, which scroll when they do not fit, then opening a
// project and Settings. active is the workspace shown, nil on Home.
func (w *editorWindow) projectRail(c *ui.Context, active *workspace) {
	p := appPalette(c)
	ui.Column(c).Width(railWidth).FillHeight().Padding(8, 0).Gap(8).AlignItems(ui.Center).
		Background(p.bg).Border(1, p.border).BorderWidth(0, 1, 0, 0).Children(func() {
		home := components.IconButton(c, lucide.House(), "Home", components.IconButtonPlain).Size(railTileSize, railTileSize).
			Radius(10).TextColor(p.tertiary).OnClick(openDashboard)
		onSettings := w.home && w.settings
		if active == nil && !onSettings {
			home.Background(p.raised).TextColor(p.text)
		}
		ui.Column(c).Width(24).Height(1).Background(p.border)
		ui.Scroll(c).Width(railWidth).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Width(railWidth).Gap(8).Children(func() {
				// A tile's menu can close projects while the rail is built.
				for _, s := range slices.Clone(w.spaces) {
					w.projectTile(c, s, s == active)
				}
			})
		})
		if !inBrowser {
			components.IconButton(c, lucide.Plus(), "Open project", components.IconButtonPlain).Size(railTileSize, railTileSize).
				Radius(10).TextColor(p.tertiary).Border(1, p.strong).OnClick(w.addProject)
		}
		gear := components.IconButton(c, lucide.Settings(), "Settings", components.IconButtonPlain).Size(railTileSize, railTileSize).
			Radius(10).TextColor(p.tertiary).OnClick(openSettings)
		if onSettings {
			gear.Background(p.raised).TextColor(p.text)
		}
	})
}

// projectTile is a project's initials on its colour. Projects not shown are
// dimmed; the one shown has a bar at the rail's edge. A dot at the corner
// shows an agent reply not yet seen, else a running turn, else unsaved changes.
func (w *editorWindow) projectTile(c *ui.Context, s *workspace, active bool) {
	p, agent := appPalette(c), appAgentPalette(c)
	name := s.title()
	cell := ui.Row(c.Key(fmt.Sprintf("rail-%p", s))).Width(railWidth).Height(railTileSize).Padding(0, 0, 0, 10)
	cell.ContextMenu(func(m *ui.Menu) { w.tileMenu(m, s) })
	cell.Children(func() {
		tile := components.Button(c, monogram(name), components.ButtonGhost).Size(railTileSize, railTileSize).Padding(0).Radius(6).
			FontSize(13).FontWeight(500).Label("Project "+name).Background(p.panel).Border(1, p.border).TextColor(projectColor(c, name))
		if active {
			tile.Background(p.raised).Border(1, p.strong)
			ui.Box(c).Absolute().Left(0).Top(8).Size(3, 20).Radius(2).Background(p.text)
		}
		tile.OnClick(func() { w.switchTo(s) })
		dot := ui.Color{}
		switch {
		case s.unseenReply:
			dot = p.danger
		case s.running():
			dot = p.accent
		case s.edited():
			dot = agent.warning
		}
		if dot != (ui.Color{}) {
			ui.Box(c).Absolute().Left(38).Top(-2).Size(12, 12).Radius(6).Background(dot).Border(2, p.bg)
		}
	})
	if cell.Hovered() {
		w.card = s
	}
	if w.card == s {
		w.projectCard(c, cell, s)
	}
}

// tileMenu is a tile's right-click menu.
func (w *editorWindow) tileMenu(m *ui.Menu, s *workspace) {
	folder := s.folder()
	if m.Item(revealLabel()).Disabled(folder == "").Chosen() {
		mygo.Shell.ShowItemInFolder(folder)
	}
	if m.Item("Copy path").Disabled(folder == "").Chosen() {
		mygo.Clipboard.WriteText(folder)
	}
	m.Separator()
	label := "Close project"
	if s.key == "" {
		label = "Close design"
	}
	if m.Item(label).Chosen() {
		w.closeProject(s)
	}
	if m.Item("Close other projects").Disabled(len(w.spaces) < 2).Chosen() {
		for _, other := range slices.Clone(w.spaces) {
			if other != s {
				w.closeProject(other)
			}
		}
	}
}

// revealLabel names showing a file in the platform's file manager.
func revealLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "Show in Finder"
	case "windows":
		return "Show in Explorer"
	}
	return "Show in Files"
}

// projectCard is the hover card beside a tile: the project, what its agent is
// doing, and its open designs.
func (w *editorWindow) projectCard(c *ui.Context, anchor ui.Element, s *workspace) {
	p := appPalette(c)
	folder := s.folder()
	open := true
	ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopRight, ui.AnchorTopLeft).Column().Width(260).Padding(12).Gap(8).
			Background(p.panel).Border(1, p.strong).Radius(10).TextColor(p.text).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .4)).Children(func() {
			if !anchor.Hovered() && !panel.Hovered() {
				w.card = nil
			}
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Row(c).Size(railTileSize, railTileSize).Radius(6).Background(p.panel).Border(1, p.border).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						components.Text(c, monogram(s.title())).FontSize(13).FontWeight(500).TextColor(projectColor(c, s.title()))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						components.Text(c, s.title()).FontSize(13).FontWeight(500).SingleLine()
						if folder != "" {
							components.Text(c, displayProjectPath(folder)).Font(monoFont).FontSize(12).TextColor(p.muted).SingleLine()
						}
					})
				})
			})
			if s.running() && s.last != nil {
				ui.Row(c).FillWidth().Gap(8).Padding(4, 0).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(p.accent)
					components.Text(c, "Agent running · "+s.last.State().Name).FontSize(12).FontWeight(500).SingleLine()
				})
			}
			components.Text(c, "Open files").FontSize(12).TextColor(p.tertiary)
			for _, app := range s.tabs {
				doc := app.doc
				row := components.Button(c.Key("card-"+doc.Path()), "", components.ButtonGhost).FillWidth().Height(30).Padding(0, 8).Radius(6).
					TextAlign(ui.Start).Label(doc.State().Name)
				if doc == s.last {
					row.Background(p.raised)
				}
				row.Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						components.Icon(c, lucide.FileImage()).Size(16, 16)
						components.Text(c, doc.State().Name).FontSize(13).SingleLine().Grow(1).MinWidth(0)
					})
				}).OnClick(func() {
					w.card = nil
					s.remember()
					doc.Select()
					w.leaveHome()
				})
			}
			if len(s.tabs) == 0 {
				components.Text(c, "No files open").FontSize(13).TextColor(p.tertiary)
			}
			components.Text(c, shortcutHint()+"1–9 switches projects").FontSize(12).FontWeight(500).TextColor(p.muted)
		})
	})
}

// addProject asks for a project folder, adds it to the projects when it is
// new, and opens it on the rail.
func (w *editorWindow) addProject() {
	path := chooseFolder(w.win, "Open project folder")
	if path == "" {
		return
	}
	registered, err := projects.Load()
	if err == nil {
		var i int
		registered, i, err = projects.Register(registered, filepath.Base(path), path)
		if err == nil {
			w.openProject(registered[i])
			return
		}
	}
	reportError(err)
}

// chooseFolder asks for a folder, "" when the person cancels.
func chooseFolder(parent *mygo.Window, title string) string {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, Directory: true})
	if err != nil {
		if !errors.Is(err, mygo.ErrCanceled) {
			reportError(err)
		}
		return ""
	}
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func shortcutHint() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}
