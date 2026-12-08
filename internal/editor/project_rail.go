package editor

import (
	"blueline/internal/projects"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
var projectColors = [8][2]style.Color{
	{style.Hex("#4C7DFF"), style.Hex("#2F5FE8")},
	{style.Hex("#8B5CF6"), style.Hex("#7C3AED")},
	{style.Hex("#DB4F95"), style.Hex("#C2337A")},
	{style.Hex("#E0693A"), style.Hex("#C2541F")},
	{style.Hex("#B8860B"), style.Hex("#9A6B00")},
	{style.Hex("#2E9E62"), style.Hex("#15803D")},
	{style.Hex("#1F9488"), style.Hex("#0F766E")},
	{style.Hex("#2B8FCC"), style.Hex("#0369A1")},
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

func projectColor(name string) style.Color {
	pair := projectColors[projectColorIndex(name)-1]
	return style.LightDark(pair[1], pair[0])
}

// projectInk is color.project.on, the initials on a project's colour.
func projectInk() style.Color {
	return style.LightDark(style.Hex("#FFFFFF"), style.Hex("#0E0E10"))
}

// projectRail is the column down the window's left edge: the way home, a tile
// for each open project, which scroll when they do not fit, then opening a
// project and Settings. active is the workspace shown, nil on Home.
func (w *editorWindow) projectRail(active *workspace) {
	p := appPalette()
	onHome := live(func() bool { return active == nil && (!w.home || !w.settings) })
	onSettings := live(func() bool { return w.home && w.settings })
	ui.Column().Style(style.Width(railWidth), style.Height(style.Fill), style.Padding(8, 0), style.Gap(8), style.Align(style.Center), style.Background(p.bg), style.BorderWidth(1), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.border)).Children(func() {
		components.IconButton(lucide.House(), "Home", components.IconButtonPlain).OnClick(openDashboard).Style(style.Width(railTileSize), style.Height(railTileSize), style.Radius(10), style.TextColor(p.tertiary), style.When(onHome, style.Background(p.raised), style.TextColor(p.text)))
		ui.Column().Style(style.Width(24), style.Height(1), style.Background(p.border))
		ui.ScrollView().Style(style.Width(railWidth), style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Width(railWidth), style.Gap(8)).Children(func() {
				// A tile's menu can close projects while the rail is built.
				ui.For(live(func() []*workspace { return slices.Clone(w.spaces) }), func(s *workspace) *workspace { return s }, func(s *workspace) {
					w.projectTile(s, s == active)
				})
			})
		})
		if !inBrowser {
			components.IconButton(lucide.Plus(), "Open project", components.IconButtonPlain).OnClick(w.addProject).Style(style.Width(railTileSize), style.Height(railTileSize), style.Radius(10), style.TextColor(p.tertiary), style.BorderWidth(1), style.BorderColor(p.strong))
		}
		components.IconButton(lucide.Settings(), "Settings", components.IconButtonPlain).OnClick(openSettings).Style(style.Width(railTileSize), style.Height(railTileSize), style.Radius(10), style.TextColor(p.tertiary), style.When(onSettings, style.Background(p.raised), style.TextColor(p.text)))
	})
}

// projectTile is a project's initials on its colour. Projects not shown are
// dimmed; the one shown has a bar at the rail's edge. A dot at the corner
// shows an agent reply not yet seen, else a running turn, else unsaved changes.
func (w *editorWindow) projectTile(s *workspace, active bool) {
	p, agent := appPalette(), appAgentPalette()
	name := live(s.title)
	cell := ui.Row().Style(style.Width(railWidth), style.Height(railTileSize), style.Padding(0, 0, 0, 10))
	cell.ContextMenu(func(m *ui.Menu) { w.tileMenu(m, s) })
	cell.Children(func() {
		attrs := []style.Attr{style.Width(railTileSize), style.Height(railTileSize), style.Padding(0), style.Radius(6), style.FontSize(13), style.FontWeight(500), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border), style.TextColor(live(func() style.Color { return projectColor(name()) }))}
		if active {
			attrs = append(attrs, style.Background(p.raised), style.BorderColor(p.strong))
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(8), style.Width(3), style.Height(20), style.Radius(2), style.Background(p.text))
		}
		components.Button("", components.ButtonGhost).OnClick(func() { w.switchTo(s) }).Label(live(func() string { return "Project " + name() })).Style(attrs...).Children(func() {
			ui.Text(live(func() string { return monogram(name()) }))
		})
		dot := func() style.Color {
			switch {
			case s.unseenReply:
				return p.danger
			case s.running():
				return p.accent
			case s.edited():
				return agent.warning
			}
			return style.Color{}
		}
		ui.Box().Style(style.Position(style.Absolute), style.Left(38), style.Top(-2), style.Width(12), style.Height(12), style.Radius(6), style.BorderWidth(2), style.BorderColor(p.bg), style.Background(live(dot))).Hidden(live(func() bool { return dot() == style.Color{} }))
	})
	w.projectCard(cell, s)
}

// tileMenu is a tile's right-click menu.
func (w *editorWindow) tileMenu(m *ui.Menu, s *workspace) {
	folder := s.folder()
	m.Item(revealLabel()).Disabled(folder == "").OnClick(func() {
		mygo.Shell.ShowItemInFolder(folder)
	})
	m.Item("Copy path").Disabled(folder == "").OnClick(func() {
		mygo.Clipboard.WriteText(folder)
	})
	m.Separator()
	label := "Close project"
	if s.key == "" {
		label = "Close design"
	}
	m.Item(label).OnClick(act(func() {
		w.closeProject(s)
	}))
	m.Item("Close other projects").Disabled(len(w.spaces) < 2).OnClick(act(func() {
		for _, other := range slices.Clone(w.spaces) {
			if other != s {
				w.closeProject(other)
			}
		}
	}))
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
// doing, and its open designs. It shows while the pointer is on the tile or on
// the card.
func (w *editorWindow) projectCard(anchor ui.Element, s *workspace) {
	c := ui.Current()
	p := appPalette()
	open := bound(func() bool { return w.card == s }, func(v bool) {
		if v {
			w.card = s
		} else if w.card == s {
			w.card = nil
		}
	})
	var overAnchor, overCard bool
	// Leaving the tile for the card has a moment where the pointer is on neither.
	follow := func() {
		if overAnchor || overCard {
			open.Set(true)
			return
		}
		c.After(50*time.Millisecond, func() { open.Set(overAnchor || overCard) })
	}
	anchor.OnHover(func(in bool) { overAnchor = in; follow() })
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		observeChanges(panel)
		panel.OnHover(func(in bool) { overCard = in; follow() })
		panel.Style(style.Direction(style.Vertical), style.Width(260), style.Padding(12), style.Gap(8), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.strong), style.Radius(10), style.TextColor(p.text), style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Color: style.RGBA(0, 0, 0, .4)})).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.Row().Style(style.Width(railTileSize), style.Height(railTileSize), style.Radius(6), style.Background(p.panel), style.BorderWidth(1), style.BorderColor(p.border), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(live(func() string { return monogram(s.title()) })).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(live(func() style.Color { return projectColor(s.title()) })))
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(live(s.title)).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
						if folder := s.folder(); folder != "" {
							components.Text(displayProjectPath(folder)).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
						}
					})
				})
			})
			ui.Show(live(func() bool { return s.running() && s.last != nil }), func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Padding(4, 0), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(p.accent))
					ui.Text(live(func() string {
						if s.last == nil {
							return ""
						}
						return "Agent running · " + s.last.State().Name
					})).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
				})
			})
			components.Text("Open files").Style(style.FontSize(12), style.TextColor(p.tertiary))
			ui.For(live(func() []*editorApp { return slices.Clone(s.tabs) }), func(app *editorApp) *editorApp { return app }, func(app *editorApp) {
				doc := app.doc
				components.Button("", components.ButtonGhost).
					OnClick(func() {
						w.card = nil
						s.remember()
						doc.Select()
						w.leaveHome()
					}).
					Label(live(func() string { return doc.State().Name })).
					Style(style.Width(style.Fill), style.Height(30), style.Padding(0, 8), style.Radius(6), style.TextAlign(style.Start), style.When(live(func() bool { return doc == s.last }), style.Background(p.raised))).
					Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
							components.Icon(lucide.FileImage()).Style(style.Width(16), style.Height(16))
							ui.Text(live(func() string { return doc.State().Name })).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						})
					})
			})
			ui.Show(live(func() bool { return len(s.tabs) == 0 }), func() {
				components.Text("No files open").Style(style.FontSize(13), style.TextColor(p.tertiary))
			})
			components.Text(shortcutHint()+"1–9 switches projects").Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.muted))
		})
	}, ui.Placement{Side: ui.SideRight})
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
