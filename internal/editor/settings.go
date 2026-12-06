package editor

// settings.go: the app-wide Settings page, shown in the main window beside
// the project rail. Settings are stored in prefs.json and apply to every
// project.

import (
	"blueline/internal/applog"
	"blueline/internal/buildinfo"
	"blueline/internal/extapi"
	"blueline/internal/projects"
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/logging"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type settingsTab struct {
	name, description string
	icon              func() *ui.SVG
}

// settingsTabs are the pages of Settings, in the order the nav lists them.
var settingsTabs = []settingsTab{
	{"General", "These settings apply to every project.", lucide.SlidersHorizontal},
	{"Agents", "The agent and model new conversations start with. You can still switch in the Agent panel.", lucide.Bot},
	{"Keyboard", "Click a shortcut, then press the keys you want. Esc cancels.", lucide.Keyboard},
	{"Integrations", "Connect Blueline to your terminal and your browser.", lucide.Plug},
	{"Troubleshooting", "Information to include when you report a problem.", lucide.LifeBuoy},
}

// settingsPage is the state of the Settings page.
type settingsPage struct {
	tab string
	// agent reuses the Agent panel's provider discovery and model choices.
	agent agentPanel
	// search filters the Keyboard page.
	search string
	// recording is the command whose new shortcut the next key press sets.
	recording string
	// shortcutErr says why the shortcut for errFor was not changed.
	shortcutErr, errFor string
}

// openSettings shows Settings in the app window, opening the window when it
// is closed.
func openSettings() {
	w := openAppWindow()
	w.home, w.settings = true, true
	w.prefs.recording, w.prefs.shortcutErr = "", ""
	w.prefs.agent.refreshProviders(w.win, settingsWorkDir)
	w.dash.cli.refresh(w.win)
	w.retitle()
	w.win.Show()
	w.win.Focus()
	w.win.Invalidate()
}

// settingsWorkDir is where agents are started to read their models: the
// selected project, else the home folder.
func settingsWorkDir() string {
	if registered, err := projects.Load(); err == nil {
		if i := projects.LoadSelected(registered); i >= 0 && i < len(registered) {
			return registered[i].Path
		}
	}
	home, _ := os.UserHomeDir()
	return home
}

// settingsView is Settings beside the rail: the page's tabs, then the one
// chosen.
func (w *editorWindow) settingsView(c *ui.Context) {
	p, s := appPalette(c), &w.prefs
	if s.tab == "" {
		s.tab = settingsTabs[0].name
	}
	ui.Row(c).Fill().Background(p.bg).Children(func() {
		w.projectRail(c, nil)
		ui.Row(c).Grow(1).MinWidth(0).FillHeight().Background(p.panel).Children(func() {
			s.nav(c, p)
			ui.Scroll(c.Key("settings-" + s.tab)).Label(s.tab).Grow(1).MinWidth(0).FillHeight().Children(func() {
				ui.Column(c).FillWidth().MaxWidth(768).Padding(24).Gap(24).Children(func() {
					s.page(c, p, w)
				})
			})
		})
	})
}

// nav lists the pages, the open one raised.
func (s *settingsPage) nav(c *ui.Context, p chromePalette) {
	ui.Column(c).Width(232).FillHeight().Padding(24, 16).Gap(2).Border(1, p.border).BorderWidth(0, 1, 0, 0).Children(func() {
		ui.Column(c).FillWidth().Padding(0, 8, 16).Children(func() {
			components.Text(c, "Settings").FontSize(18).FontWeight(600)
		})
		for _, tab := range settingsTabs {
			active := tab.name == s.tab
			item := components.Button(c.Key("settings-tab-"+tab.name), "", components.ButtonGhost).FillWidth().Height(28).Padding(0, 8).Radius(6).
				TextAlign(ui.Start).Label(tab.name)
			ink, iconInk, weight := p.muted, p.tertiary, 400
			if active {
				item.Background(p.raised)
				ink, iconInk, weight = p.text, p.text, 500
			}
			item.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					components.Icon(c, tab.icon()).Size(16, 16).TextColor(iconInk)
					components.Text(c, tab.name).FontSize(13).FontWeight(weight).TextColor(ink)
				})
			}).OnClick(func() { s.tab = tab.name })
		}
	})
}

// page is the heading and sections of the chosen tab.
func (s *settingsPage) page(c *ui.Context, p chromePalette, w *editorWindow) {
	i := slices.IndexFunc(settingsTabs, func(t settingsTab) bool { return t.name == s.tab })
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		components.Text(c, s.tab).FontSize(18).FontWeight(600)
		components.Text(c, settingsTabs[i].description).Wrap().FontSize(12).TextColor(p.muted)
	})
	switch s.tab {
	case "General":
		s.generalPage(c, p)
	case "Agents":
		s.agentsPage(c, p, w)
	case "Keyboard":
		s.keyboardPage(c, p)
	case "Integrations":
		s.integrationsPage(c, p, w)
	case "Troubleshooting":
		s.troubleshootingPage(c, p)
	}
}

// settingsList is the rows of one section, divided by lines.
type settingsList struct {
	c    *ui.Context
	p    chromePalette
	rows int
}

// settingsSection is a titled box of rows.
func settingsSection(c *ui.Context, p chromePalette, title string, rows func(l *settingsList)) {
	ui.Column(c.Key("section-" + title)).FillWidth().Gap(8).Children(func() {
		components.Text(c, title).FontSize(13).FontWeight(500)
		ui.Column(c).FillWidth().Border(1, p.border).Radius(8).Clip().Children(func() {
			rows(&settingsList{c: c, p: p})
		})
	})
}

// row is a title and what it does, with its control at the end. desc and
// control may be empty.
func (l *settingsList) row(title, desc string, control func()) {
	l.styledRow(title, desc, l.p.text, ui.Color{}, control)
}

func (l *settingsList) styledRow(title, desc string, ink, fill ui.Color, control func()) {
	c, p := l.c, l.p
	row := ui.Row(c.Key("row-"+title)).FillWidth().Padding(12, 16).Gap(16).AlignItems(ui.Center)
	if fill != (ui.Color{}) {
		row.Background(fill)
	}
	if l.rows > 0 {
		row.Border(1, p.border).BorderWidth(1, 0, 0, 0)
	}
	l.rows++
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			components.Text(c, title).Wrap().FontSize(13).TextColor(ink)
			if desc != "" {
				components.Text(c, desc).Wrap().FontSize(12).TextColor(p.muted)
			}
		})
		if control != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(control)
		}
	})
}

// toggle is the row's switch for a saved on/off preference.
func (l *settingsList) toggle(title, desc string, on *bool, changed func()) {
	l.row(title, desc, func() {
		before := *on
		components.Switch(l.c, on, title, components.SwitchOptions{HideLabel: true, Compact: true})
		if *on != before {
			changed()
		}
	})
}

// distance is the row's field for a length in px.
func (l *settingsList) distance(title, desc string, v *float64, lo, hi, step float64) {
	c, p := l.c, l.p
	l.row(title, desc, func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			components.NumberInput(c, v, lo, hi, step, components.NumberInputOptions{HideStepper: true}).Width(72).Height(30).Background(p.raised).
				FontSize(13).Label(title).OnChange(func() { appPrefs.save() })
			components.Text(c, "px").FontSize(12).TextColor(p.tertiary)
		})
	})
}

// appearanceNames are the choices of the theme setting by their saved value.
var appearanceNames = [...]struct{ value, name string }{{"system", "System"}, {"light", "Light"}, {"dark", "Dark"}}

func (s *settingsPage) generalPage(c *ui.Context, p chromePalette) {
	save := func() { appPrefs.save() }
	settingsSection(c, p, "Appearance", func(l *settingsList) {
		l.row("Theme", "Follow the system, or always use dark or light.", func() {
			names := make([]string, len(appearanceNames))
			current := ""
			for i, a := range appearanceNames {
				names[i] = a.name
				if a.value == appPrefs.Appearance {
					current = a.name
				}
			}
			ui.Select(c.Key("settings-theme"), &current, names).Width(160).Height(30).Background(p.raised).Label("Theme").OnChange(func() {
				for _, a := range appearanceNames {
					if a.name == current {
						setAppearance(a.value)
					}
				}
			})
		})
	})
	settingsSection(c, p, "Canvas", func(l *settingsList) {
		l.distance("Nudge distance", "How far the arrow keys move a selection.", &appPrefs.NudgeSmall, 0.1, 100, 0.5)
		l.distance("Shift-nudge distance", "How far Shift and an arrow key move a selection.", &appPrefs.NudgeBig, 1, 200, 1)
		l.toggle("Scroll to zoom", "The scroll wheel zooms the canvas instead of panning it.", &appPrefs.WheelZoom, save)
		l.toggle("Invert zoom direction", "Scroll down to zoom in.", &appPrefs.InvertWheel, save)
		l.toggle("Snap to pixel", "Keep positions and sizes on whole pixels.", &appPrefs.SnapPixel, save)
		l.toggle("Pixel grid", "Show the pixel grid when zoomed in closely.", &appPrefs.PixelGrid, save)
	})
	settingsSection(c, p, "Accessibility", func(l *settingsList) {
		l.toggle("Reduce motion", "Turn off panel and zoom animations.", &appPrefs.ReduceMotion, save)
	})
}

func (s *settingsPage) agentsPage(c *ui.Context, p chromePalette, w *editorWindow) {
	a := &s.agent
	names := make([]string, len(a.providers))
	for i, provider := range a.providers {
		names[i] = provider.Name
	}
	settingsSection(c, p, "Default agent", func(l *settingsList) {
		desc := "Agents installed on this computer. Refresh after installing a new one."
		switch {
		case a.discovering:
			desc = "Looking for local agents…"
		case a.discoveryNotice != "":
			desc = a.discoveryNotice
		}
		l.row("Agent", desc, func() {
			ui.Select(c.Key("settings-agent"), &a.provider, names).Width(240).Height(30).Background(p.raised).Label("Agent").Disabled(a.discovering || len(names) == 0).OnChange(func() {
				appPrefs.DefaultAgent = a.provider
				appPrefs.save()
				a.loadOptions(w.win, settingsWorkDir)
			})
			outlinedIconButton(c, p, lucide.RefreshCw(), "Refresh local agents").Disabled(a.discovering).OnClick(func() { a.refreshProviders(w.win, settingsWorkDir) })
		})
		if len(a.options.Models) == 0 && !a.loadingOptions {
			return
		}
		desc = "Models the selected agent offers."
		if a.loadingOptions {
			desc = "Loading models…"
		}
		l.row("Model", desc, func() {
			if len(a.options.Models) == 0 {
				return
			}
			model, _ := a.selection()
			name := choiceName(a.options.Models, model)
			ui.Select(c.Key("settings-model"), &name, choiceNames(a.options.Models)).Width(240).Height(30).Background(p.raised).Label("Model").OnChange(func() {
				a.choose(a.options.Models, name, func(choice *agentChoice, id string) { choice.Model = id })
			})
		})
	})
}

// shortcutGroups are the Keyboard page's sections after Tools and Text,
// which are found by their commands' ids. A command listed in none falls
// under Other.
var shortcutGroups = []struct {
	name string
	ids  []string
}{
	{"Edit", []string{"undo", "redo", "compareBefore", "selectAll", "copy", "cut", "paste", "pasteReplace", "copyAsPNG", "copyAsHTML", "copyAsReact", "copyAsTailwindReact", "duplicate"}},
	{"Arrange", []string{"group", "ungroup", "wrapFrame", "bringForward", "sendBackward", "autoLayout", "removeAutoLayout", "flipHorizontal", "flipVertical", "alignTop", "alignLeft", "alignBottom", "alignRight", "alignHCenter", "alignVCenter", "union", "subtract", "intersect", "exclude", "outlineStroke"}},
	{"Component", []string{"createComponent", "detachInstance", "replaceInsideInstance"}},
	{"View", []string{"zoomFitAll", "zoomFitSelection", "zoomActual", "zoomIn", "zoomOut", "pixelGrid", "snapToPixel", "present", "browser", "captureWindow"}},
	{"App", []string{"home", "settings", "closeTab"}},
}

// shortcutGroupOf is the Keyboard page section of a command.
func shortcutGroupOf(cmd *command) string {
	if strings.HasPrefix(cmd.id, "tool.") {
		return "Tools"
	}
	if slices.ContainsFunc(textCommands, func(t command) bool { return t.id == cmd.id }) {
		return "Text"
	}
	for _, g := range shortcutGroups {
		if slices.Contains(g.ids, cmd.id) {
			return g.name
		}
	}
	return "Other"
}

// commandName is the command's name without the ellipsis a menu item adds.
func commandName(cmd *command) string { return strings.TrimSuffix(cmd.label, "…") }

// keyboardPage lists the commands by section. Clicking a command's keys
// records the next key press as its shortcut.
func (s *settingsPage) keyboardPage(c *ui.Context, p chromePalette) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		search := components.TextBox(c.Key("shortcut-search"), &s.search, components.TextBoxOptions{LeadingIcon: lucide.Search()})
		border := p.raised
		if search.Focused() {
			border = p.accent
		}
		search.Background(p.raised).Border(1, border).Height(30).FontSize(13).Grow(1).MinWidth(0).Placeholder("Search shortcuts").Label("Search shortcuts").
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape {
					return false
				}
				k.SetText("")
				return true
			})
		secondaryButton(c, "Reset all").Height(30).Disabled(len(appPrefs.Shortcuts) == 0).OnClick(func() {
			s.recording, s.shortcutErr = "", ""
			resetShortcuts()
		})
	})
	query := strings.ToLower(strings.TrimSpace(s.search))
	groups := map[string][]*command{}
	for i := range commands {
		cmd := &commands[i]
		if strings.Contains(strings.ToLower(commandName(cmd)), query) {
			group := shortcutGroupOf(cmd)
			groups[group] = append(groups[group], cmd)
		}
	}
	order := []string{"Tools", "Edit", "Arrange", "Text", "Component", "View", "App", "Other"}
	for _, name := range order {
		if len(groups[name]) == 0 {
			continue
		}
		settingsSection(c, p, name, func(l *settingsList) {
			for _, cmd := range groups[name] {
				s.shortcutRow(l, cmd)
			}
		})
	}
	if len(groups) == 0 {
		components.Text(c, "No shortcuts match.").FontSize(13).TextColor(p.muted)
	}
}

func (s *settingsPage) shortcutRow(l *settingsList, cmd *command) {
	c, p := l.c, l.p
	name := commandName(cmd)
	_, custom := appPrefs.Shortcuts[cmd.id]
	recording := s.recording == cmd.id
	desc, ink, fill := "", p.muted, ui.Color{}
	switch {
	case recording && s.errFor == cmd.id && s.shortcutErr != "":
		desc, ink = s.shortcutErr+". Press other keys, or Esc to cancel.", p.danger
	case custom:
		desc = "Changed from " + defaultShortcutText(cmd)
	}
	if recording {
		fill = p.subtle
	}
	row := ui.Row(c.Key("shortcut-"+cmd.id)).FillWidth().Padding(8, 16).Gap(16).AlignItems(ui.Center)
	if l.rows > 0 {
		row.Border(1, p.border).BorderWidth(1, 0, 0, 0)
	}
	if fill != (ui.Color{}) {
		row.Background(fill)
	}
	l.rows++
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			components.Text(c, name).Wrap().FontSize(13)
			if desc != "" {
				components.Text(c, desc).Wrap().FontSize(12).TextColor(ink)
			}
		})
		if recording {
			components.Button(c, "", components.ButtonGhost).Height(26).Padding(0, 8).Radius(6).Background(p.subtle).Border(1, p.accent).
				Label("New shortcut for " + name).AutoFocus().
				HandleInput(func(ev ui.InputEvent) bool { return s.record(cmd, ev) }).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(p.accent)
					components.Text(c, "Press keys…").FontSize(13).FontWeight(500)
				})
			})
			return
		}
		keys := shortcutText(cmd)
		if keys == "" {
			keys = "None"
		}
		components.Button(c, keys, components.ButtonGhost).Height(26).Padding(0, 8).Radius(6).Background(p.raised).FontSize(13).
			Label("Change shortcut for " + name).OnClick(func() { s.recording, s.shortcutErr = cmd.id, "" })
		if custom {
			outlinedIconButton(c, p, lucide.RotateCcw(), "Reset shortcut for "+name).OnClick(func() {
				s.recording, s.shortcutErr = "", ""
				if err := setShortcut(cmd, nil); err != nil {
					s.recording, s.errFor, s.shortcutErr = cmd.id, cmd.id, err.Error()
				}
			})
		}
	})
}

// record makes a key press the recording command's shortcut. Esc stops
// recording; keys a shortcut cannot use go on to the button.
func (s *settingsPage) record(cmd *command, ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown {
		return false
	}
	if ev.Key == ui.KeyEscape {
		s.recording, s.shortcutErr = "", ""
		return true
	}
	if _, ok := keyNames[ev.Key]; !ok {
		return false
	}
	s.errFor = cmd.id
	if ev.Mods&^(ui.Cmd|ui.Shift|ui.Alt) != 0 {
		s.shortcutErr = "Shortcuts can use " + shortcutModifiers() + " with a key"
		return true
	}
	sc := shortcut{key: ev.Key, mods: ev.Mods}
	if err := setShortcut(cmd, &sc); err != nil {
		s.shortcutErr = err.Error()
		return true
	}
	s.recording, s.shortcutErr = "", ""
	return true
}

func shortcutModifiers() string {
	if runtime.GOOS == "darwin" {
		return "⌘, ⌥ and ⇧"
	}
	return "Ctrl, Alt and Shift"
}

func (s *settingsPage) integrationsPage(c *ui.Context, p chromePalette, w *editorWindow) {
	cli := &w.dash.cli
	settingsSection(c, p, "Command line tool", func(l *settingsList) {
		title, button := cli.statusLine(), ""
		desc := "Installs blueline-cli to ~/.local/bin. Make sure that folder is on your shell's PATH."
		switch {
		case cli.err != nil:
			button = "Try again"
		case cli.checked && cli.status.State == NotInstalled:
			button = "Install"
		case cli.checked && cli.status.State == Mismatched:
			theirs := cli.status.Theirs
			if theirs == "" {
				theirs = "an unreadable version"
			}
			title = "blueline-cli " + theirs + " is installed"
			desc = "This app includes " + cli.status.Ours + ". " + desc
			button = "Update to " + buildinfo.Version
		case cli.checked:
			title = "blueline-cli is installed"
		}
		l.row(title, desc, func() {
			if button != "" {
				primaryButton(c, button).Disabled(cli.busy).OnClick(func() { cli.install(w.win) })
			}
		})
	})
	settingsSection(c, p, "Browser extension", func(l *settingsList) {
		if extensionPortTaken() {
			l.styledRow("The extension can't connect", "Another program is using port 7421. Close it, then restart Blueline.", p.warning, ui.Color{}, nil)
		}
		l.row("Pairing key", "Paste this key into the extension to connect it to Blueline.", func() {
			secondaryButton(c, "Copy pairing key").OnClick(func() {
				if key, err := extapi.Key(); err != nil {
					logging.ReportUnexpected(context.Background(), slog.Default(), "settingsPage.integrationsPage", "editor", fmt.Errorf("extension: %w", err))
				} else {
					mygo.Clipboard.WriteText(key)
				}
			})
		})
		l.row("Make a new key", "Disconnects any extension that has the current key.", func() {
			secondaryButton(c, "New key").OnClick(func() {
				if _, err := extapi.NewKey(); err != nil {
					logging.ReportUnexpected(context.Background(), slog.Default(), "settingsPage.integrationsPage", "editor", fmt.Errorf("extension: %w", err))
				}
			})
		})
	})
}

func (s *settingsPage) troubleshootingPage(c *ui.Context, p chromePalette) {
	settingsSection(c, p, "Logging", func(l *settingsList) {
		l.toggle("Debug logging", "Logs everything agents send and receive. The log grows quickly, so turn this off when you're done.", &appPrefs.DebugLogging, func() {
			applog.SetDebug(appPrefs.DebugLogging)
			appPrefs.save()
		})
		l.row("Log folder", "Open the folder Blueline writes its logs to.", func() {
			// Open the folder rather than select the file: Explorer's /select
			// switch is ignored by replacement file managers.
			if dir, err := applog.Dir(); err == nil {
				secondaryButton(c, "Show log").OnClick(func() {
					if err := mygo.Shell.OpenPath(dir); err != nil {
						slog.Warn("open log folder", "dir", dir, "err", err)
					}
				})
			}
		})
	})
	settingsSection(c, p, "About", func(l *settingsList) {
		build := ""
		if revision := buildinfo.Revision(); revision != "" {
			build = "Build " + revision
		}
		l.row("Blueline "+buildinfo.Version, build, func() {
			secondaryButton(c, "Copy version").OnClick(func() { mygo.Clipboard.WriteText(buildinfo.String()) })
		})
	})
}
