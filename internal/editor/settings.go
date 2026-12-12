package editor

// settings.go: the app-wide Settings page, shown in the main window beside
// the sidebar. Settings are stored in prefs.json and apply to every project.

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

	"github.com/auron-labs/mygo/framework/logging"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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

// current is the page shown: the one chosen, else the first.
func (s *settingsPage) current() string {
	if s.tab == "" {
		return settingsTabs[0].name
	}
	return s.tab
}

// openSettings shows Settings in the app window, opening the window when it
// is closed.
func openSettings() {
	w := openAppWindow()
	w.showSettings()
	w.win.Show()
	w.win.Focus()
}

// showSettings shows Settings in place of the design.
func (w *editorWindow) showSettings() {
	w.home, w.settings = true, true
	w.prefs.recording, w.prefs.shortcutErr = "", ""
	w.prefs.agent.refreshProviders(w.win, settingsWorkDir)
	if w.dash != nil {
		w.dash.cli.refresh(w.win)
	}
	w.retitle()
	changed()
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

// settingsView is Settings: the page's tabs, then the one chosen.
func (w *editorWindow) settingsView() {
	p, s := appPalette(), &w.prefs
	s.tab = s.current()
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.bg)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Background(p.panel)).Children(func() {
			s.nav(p)
			ui.DynamicOn(live(func() string { return s.tab }), func(tab string) {
				ui.ScrollView().Key("settings-"+tab).Label(tab).Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.MaxWidth(768), style.Padding(24), style.Gap(24)).Children(func() {
						s.page(p, w, tab)
					})
				})
			})
		})
	})
}

// nav lists the pages, the open one raised.
func (s *settingsPage) nav(p chromePalette) {
	ui.Column().Style(style.Width(232), style.Height(style.Fill), style.Padding(24, 16), style.Gap(2), style.BorderWidth(1), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.border)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(0, 8, 16)).Children(func() {
			components.Text("Settings").Style(style.FontSize(18), style.FontWeight(600))
		})
		for _, tab := range settingsTabs {
			active := live(func() bool { return tab.name == s.tab })
			components.Button("", components.ButtonGhost).OnClick(func() { s.tab = tab.name }).Label(tab.name).
				Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 8), style.Radius(6), style.TextAlign(style.Start), style.When(active, style.Background(p.raised))).
				Key("settings-tab-" + tab.name).
				Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						components.Icon(tab.icon()).Style(style.Width(16), style.Height(16), style.TextColor(p.tertiary), style.When(active, style.TextColor(p.text)))
						components.Text(tab.name).Style(style.FontSize(13), style.FontWeight(400), style.TextColor(p.muted), style.When(active, style.FontWeight(500), style.TextColor(p.text)))
					})
				})
		}
	})
}

// page is the heading and sections of the chosen tab.
func (s *settingsPage) page(p chromePalette, w *editorWindow, tab string) {
	i := slices.IndexFunc(settingsTabs, func(t settingsTab) bool { return t.name == tab })
	ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		components.Text(tab).Style(style.FontSize(18), style.FontWeight(600))
		components.Text(settingsTabs[i].description).Style(style.FontSize(12), style.TextColor(p.muted))
	})
	switch tab {
	case "General":
		s.generalPage(p)
	case "Agents":
		s.agentsPage(p, w)
	case "Keyboard":
		s.keyboardPage(p)
	case "Integrations":
		s.integrationsPage(p, w)
	case "Troubleshooting":
		s.troubleshootingPage(p)
	}
}

// settingsList is the rows of one section, divided by lines.
type settingsList struct {
	p    chromePalette
	rows int
}

// settingsSection is a titled box of rows.
func settingsSection(p chromePalette, title string, rows func(l *settingsList)) {
	ui.Column().Key("section-"+title).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		components.Text(title).Style(style.FontSize(13), style.FontWeight(500))
		ui.Column().Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(p.border), style.Radius(8), style.Overflow(style.Clip)).Children(func() {
			rows(&settingsList{p: p})
		})
	})
}

// row is a title and what it does, with its control at the end. desc and
// control may be empty.
func (l *settingsList) row(title, desc string, control func()) {
	l.styledRow(title, desc, l.p.text, style.Color{}, control)
}

func (l *settingsList) styledRow(title, desc string, ink, fill style.Color, control func()) {
	p := l.p
	attrs := []style.Attr{style.Width(style.Fill), style.Padding(12, 16), style.Gap(16), style.Align(style.Center)}
	if fill != (style.Color{}) {
		attrs = append(attrs, style.Background(fill))
	}
	if l.rows > 0 {
		attrs = append(attrs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border))
	}
	l.rows++
	ui.Row().Key("row-" + title).Style(attrs...).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			components.Text(title).Style(style.FontSize(13), style.TextColor(ink))
			if desc != "" {
				components.Text(desc).Style(style.FontSize(12), style.TextColor(p.muted))
			}
		})
		if control != nil {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(control)
		}
	})
}

// toggle is the row's switch for a saved on/off preference.
func (l *settingsList) toggle(title, desc string, on *bool, after func()) {
	l.row(title, desc, func() {
		components.Switch(bound(func() bool { return *on }, func(v bool) {
			*on = v
			after()
		}), title, components.SwitchOptions{HideLabel: true, Compact: true})
	})
}

// distance is the row's field for a length in px.
func (l *settingsList) distance(title, desc string, v *float64, lo, hi, step float64) {
	p := l.p
	l.row(title, desc, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			value := bound(func() float64 { return *v }, func(x float64) {
				*v = x
				appPrefs.save()
			})
			components.NumberInput(value, lo, hi, step, components.NumberInputOptions{HideStepper: true}).Label(title).Style(style.Width(72), style.Height(30), style.Background(p.raised), style.FontSize(13))
			components.Text("px").Style(style.FontSize(12), style.TextColor(p.tertiary))
		})
	})
}

// appearanceNames are the choices of the theme setting by their saved value.
var appearanceNames = [...]struct{ value, name string }{{"system", "System"}, {"light", "Light"}, {"dark", "Dark"}}

func (s *settingsPage) generalPage(p chromePalette) {
	save := func() { appPrefs.save() }
	settingsSection(p, "Appearance", func(l *settingsList) {
		l.row("Theme", "Follow the system, or always use dark or light.", func() {
			names := make([]string, len(appearanceNames))
			for i, a := range appearanceNames {
				names[i] = a.name
			}
			current := bound(func() string {
				for _, a := range appearanceNames {
					if a.value == appPrefs.Appearance {
						return a.name
					}
				}
				return ""
			}, func(name string) {
				for _, a := range appearanceNames {
					if a.name == name {
						setAppearance(a.value)
					}
				}
			})
			ui.Select(current, names).Key("settings-theme").Style(style.Width(160), style.Height(30), style.Background(p.raised)).Label("Theme")
		})
	})
	settingsSection(p, "Canvas", func(l *settingsList) {
		l.distance("Nudge distance", "How far the arrow keys move a selection.", &appPrefs.NudgeSmall, 0.1, 100, 0.5)
		l.distance("Shift-nudge distance", "How far Shift and an arrow key move a selection.", &appPrefs.NudgeBig, 1, 200, 1)
		l.toggle("Scroll to zoom", "The scroll wheel zooms the canvas instead of panning it.", &appPrefs.WheelZoom, save)
		l.toggle("Invert zoom direction", "Scroll down to zoom in.", &appPrefs.InvertWheel, save)
		l.toggle("Snap to pixel", "Keep positions and sizes on whole pixels.", &appPrefs.SnapPixel, save)
		l.toggle("Pixel grid", "Show the pixel grid when zoomed in closely.", &appPrefs.PixelGrid, save)
	})
	settingsSection(p, "Accessibility", func(l *settingsList) {
		l.toggle("Reduce motion", "Turn off panel and zoom animations.", &appPrefs.ReduceMotion, save)
	})
}

func (s *settingsPage) agentsPage(p chromePalette, w *editorWindow) {
	a := &s.agent
	// The selects are made again only when the providers or models they list change.
	type agentsKey struct {
		providers, models, notice string
		discovering, loading      bool
	}
	ui.DynamicOn(live(func() agentsKey {
		names := make([]string, len(a.providers))
		for i, provider := range a.providers {
			names[i] = provider.Name
		}
		return agentsKey{strings.Join(names, "\x00"), strings.Join(choiceNames(a.options.Models), "\x00"), a.discoveryNotice, a.discovering, a.loadingOptions}
	}), func(k agentsKey) {
		names := make([]string, len(a.providers))
		for i, provider := range a.providers {
			names[i] = provider.Name
		}
		settingsSection(p, "Default agent", func(l *settingsList) {
			desc := "Agents installed on this computer. Refresh after installing a new one."
			switch {
			case k.discovering:
				desc = "Looking for local agents…"
			case k.notice != "":
				desc = k.notice
			}
			l.row("Agent", desc, func() {
				provider := bound(func() string { return a.provider }, func(v string) {
					a.provider = v
					appPrefs.DefaultAgent = v
					appPrefs.save()
					a.loadOptions(w.win, settingsWorkDir)
				})
				ui.Select(provider, names).Key("settings-agent").Style(style.Width(240), style.Height(30), style.Background(p.raised)).Label("Agent").Disabled(k.discovering || len(names) == 0)
				outlinedIconButton(p, lucide.RefreshCw(), "Refresh local agents").Disabled(k.discovering).OnClick(func() { a.refreshProviders(w.win, settingsWorkDir) })
			})
			if len(a.options.Models) == 0 && !k.loading {
				return
			}
			desc = "Models the selected agent offers."
			if k.loading {
				desc = "Loading models…"
			}
			l.row("Model", desc, func() {
				if len(a.options.Models) == 0 {
					return
				}
				name := bound(func() string {
					model, _ := a.selection()
					return choiceName(a.options.Models, model)
				}, func(v string) {
					a.choose(a.options.Models, v, func(choice *agentChoice, id string) { choice.Model = id })
				})
				ui.Select(name, choiceNames(a.options.Models)).Key("settings-model").Style(style.Width(240), style.Height(30), style.Background(p.raised)).Label("Model")
			})
		})
	})
	settingsSection(p, "Pictures", func(l *settingsList) {
		l.toggle("Search for pictures", "Agents can fill a picture with a freely licensed photo from Openverse. Only the picture's subject is sent.", &appPrefs.ImageSearch, appPrefs.save)
	})
}

// shortcutGroups are the Keyboard page's sections after Tools and Text,
// which are found by their commands' ids. A command listed in none falls
// under Other.
var shortcutGroups = []struct {
	name string
	ids  []string
}{
	{"Edit", []string{"undo", "redo", "compareBefore", "selectAll", "find", "copy", "cut", "paste", "pasteReplace", "copyAsPNG", "copyAsHTML", "copyAsReact", "copyAsTailwindReact", "duplicate"}},
	{"Arrange", []string{"group", "ungroup", "wrapFrame", "bringForward", "sendBackward", "autoLayout", "removeAutoLayout", "flipHorizontal", "flipVertical", "alignTop", "alignLeft", "alignBottom", "alignRight", "alignHCenter", "alignVCenter", "union", "subtract", "intersect", "exclude", "outlineStroke"}},
	{"Component", []string{"createComponent", "detachInstance", "replaceInsideInstance"}},
	{"View", []string{"leftPanel", "zoomFitAll", "zoomFitSelection", "zoomActual", "zoomIn", "zoomOut", "pixelGrid", "snapToPixel", "present", "browser", "captureWindow"}},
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
func (s *settingsPage) keyboardPage(p chromePalette) {
	search := bound(func() string { return s.search }, func(v string) { s.search = v })
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		components.TextBox(search, components.TextBoxOptions{LeadingIcon: lucide.Search()}).Placeholder("Search shortcuts").Label("Search shortcuts").
			Style(style.Background(p.raised), style.BorderWidth(1), style.BorderColor(p.raised), style.FocusWithin(style.BorderColor(p.accent)), style.Height(30), style.FontSize(13), style.Grow(1), style.MinWidth(0)).
			OnKey(func(k ui.KeyEvent) bool {
				if k.Key != ui.KeyEscape {
					return false
				}
				search.Set("")
				return true
			}).
			Key("shortcut-search")
		secondaryButton("Reset all").Style(style.Height(30)).Disabled(live(func() bool { return len(appPrefs.Shortcuts) == 0 })).OnClick(func() {
			s.recording, s.shortcutErr = "", ""
			resetShortcuts()
		})
	})
	// The list is made again when the search, the shortcut being recorded or
	// the number of changed shortcuts does; the search field stays.
	type listKey struct {
		query, recording, errFor, shortcutErr string
		custom                                int
	}
	ui.DynamicOn(live(func() listKey {
		return listKey{strings.ToLower(strings.TrimSpace(s.search)), s.recording, s.errFor, s.shortcutErr, len(appPrefs.Shortcuts)}
	}), func(k listKey) {
		groups := map[string][]*command{}
		for i := range commands {
			cmd := &commands[i]
			if strings.Contains(strings.ToLower(commandName(cmd)), k.query) {
				group := shortcutGroupOf(cmd)
				groups[group] = append(groups[group], cmd)
			}
		}
		order := []string{"Tools", "Edit", "Arrange", "Text", "Component", "View", "App", "Other"}
		for _, name := range order {
			if len(groups[name]) == 0 {
				continue
			}
			settingsSection(p, name, func(l *settingsList) {
				for _, cmd := range groups[name] {
					s.shortcutRow(l, cmd)
				}
			})
		}
		if len(groups) == 0 {
			components.Text("No shortcuts match.").Style(style.FontSize(13), style.TextColor(p.muted))
		}
	})
}

func (s *settingsPage) shortcutRow(l *settingsList, cmd *command) {
	p := l.p
	name := commandName(cmd)
	_, custom := appPrefs.Shortcuts[cmd.id]
	recording := s.recording == cmd.id
	desc, ink, fill := "", p.muted, style.Color{}
	switch {
	case recording && s.errFor == cmd.id && s.shortcutErr != "":
		desc, ink = s.shortcutErr+". Press other keys, or Esc to cancel.", p.danger
	case custom:
		desc = "Changed from " + defaultShortcutText(cmd)
	}
	if recording {
		fill = p.subtle
	}
	attrs := []style.Attr{style.Width(style.Fill), style.Padding(8, 16), style.Gap(16), style.Align(style.Center)}
	if l.rows > 0 {
		attrs = append(attrs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border))
	}
	if fill != (style.Color{}) {
		attrs = append(attrs, style.Background(fill))
	}
	l.rows++
	ui.Row().Key("shortcut-" + cmd.id).Style(attrs...).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			components.Text(name).Style(style.FontSize(13))
			if desc != "" {
				components.Text(desc).Style(style.FontSize(12), style.TextColor(ink))
			}
		})
		if recording {
			components.Button("", components.ButtonGhost).Label("New shortcut for "+name).AutoFocus().
				OnKey(func(ev ui.KeyEvent) bool { return s.record(cmd, ev) }).
				Style(style.Height(26), style.Padding(0, 8), style.Radius(6), style.Background(p.subtle), style.BorderWidth(1), style.BorderColor(p.accent)).
				Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.accent))
						components.Text("Press keys…").Style(style.FontSize(13), style.FontWeight(500))
					})
				})
			return
		}
		keys := shortcutText(cmd)
		if keys == "" {
			keys = "None"
		}
		components.Button(keys, components.ButtonGhost).OnClick(func() { s.recording, s.shortcutErr = cmd.id, "" }).Label("Change shortcut for "+name).
			Style(style.Height(26), style.Padding(0, 8), style.Radius(6), style.Background(p.raised), style.FontSize(13))
		if custom {
			outlinedIconButton(p, lucide.RotateCcw(), "Reset shortcut for "+name).OnClick(func() {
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
func (s *settingsPage) record(cmd *command, ev ui.KeyEvent) bool {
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

func (s *settingsPage) integrationsPage(p chromePalette, w *editorWindow) {
	cli := &w.dash.cli
	type cliLine struct{ title, desc, button string }
	line := func() cliLine {
		l := cliLine{title: cli.statusLine(), desc: "Installs blueline-cli to ~/.local/bin. Make sure that folder is on your shell's PATH."}
		switch {
		case cli.err != nil:
			l.button = "Try again"
		case cli.checked && cli.status.State == NotInstalled:
			l.button = "Install"
		case cli.checked && cli.status.State == Mismatched:
			theirs := cli.status.Theirs
			if theirs == "" {
				theirs = "an unreadable version"
			}
			l.title = "blueline-cli " + theirs + " is installed"
			l.desc = "This app includes " + cli.status.Ours + ". " + l.desc
			l.button = "Update to " + buildinfo.Version
		case cli.checked:
			l.title = "blueline-cli is installed"
		}
		return l
	}
	ui.DynamicOn(live(line), func(cl cliLine) {
		settingsSection(p, "Command line tool", func(l *settingsList) {
			l.row(cl.title, cl.desc, func() {
				if cl.button != "" {
					primaryButton(cl.button).Disabled(live(func() bool { return cli.busy })).OnClick(func() { cli.install(w.win) })
				}
			})
		})
	})
	settingsSection(p, "Browser extension", func(l *settingsList) {
		if extensionPortTaken() {
			l.styledRow("The extension can't connect", "Another program is using port 7421. Close it, then restart Blueline.", p.warning, style.Color{}, nil)
		}
		l.row("Pairing key", "Paste this key into the extension to connect it to Blueline.", func() {
			secondaryButton("Copy pairing key").OnClick(func() {
				if key, err := extapi.Key(); err != nil {
					logging.ReportUnexpected(context.Background(), slog.Default(), "settingsPage.integrationsPage", "editor", fmt.Errorf("extension: %w", err))
				} else {
					mygo.Clipboard.WriteText(key)
				}
			})
		})
		l.row("Make a new key", "Disconnects any extension that has the current key.", func() {
			secondaryButton("New key").OnClick(func() {
				if _, err := extapi.NewKey(); err != nil {
					logging.ReportUnexpected(context.Background(), slog.Default(), "settingsPage.integrationsPage", "editor", fmt.Errorf("extension: %w", err))
				}
			})
		})
	})
}

func (s *settingsPage) troubleshootingPage(p chromePalette) {
	settingsSection(p, "Logging", func(l *settingsList) {
		l.toggle("Debug logging", "Logs everything agents send and receive. The log grows quickly, so turn this off when you're done.", &appPrefs.DebugLogging, func() {
			applog.SetDebug(appPrefs.DebugLogging)
			appPrefs.save()
		})
		l.row("Log folder", "Open the folder Blueline writes its logs to.", func() {
			// Open the folder rather than select the file: Explorer's /select
			// switch is ignored by replacement file managers.
			if dir, err := applog.Dir(); err == nil {
				secondaryButton("Show log").OnClick(func() {
					if err := mygo.Shell.OpenPath(dir); err != nil {
						slog.Warn("open log folder", "dir", dir, "err", err)
					}
				})
			}
		})
	})
	settingsSection(p, "About", func(l *settingsList) {
		build := ""
		if revision := buildinfo.Revision(); revision != "" {
			build = "Build " + revision
		}
		l.row("Blueline "+buildinfo.Version, build, func() {
			secondaryButton("Copy version").OnClick(func() { mygo.Clipboard.WriteText(buildinfo.String()) })
		})
	})
}
