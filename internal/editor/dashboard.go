package editor

// dashboard.go implements Home: the projects opened before, to open in the
// sidebar, and the component libraries. It shows in the window in place of the
// editor. It also holds the dialogs that edit a project.

import (
	"blueline/internal/docpath"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/dustin/go-humanize"
)

type dashboard struct {
	win      *mygo.Window
	projects []projects.Project
	// reads holds what was last read of the folders of projects shown, by path;
	// readShown are those of the last reading, finished at readAt. stale asks for
	// another reading.
	reads       map[string]homeRead
	readShown   []projects.Project
	readAt      time.Time
	reading     bool
	stale       bool
	page        int    // the page of the projects shown, from 0
	search      string // narrows the projects to those matching
	focusSearch bool   // Find asks for the keyboard in the search
	// reinit is the project whose missing .blueline folder the person is asked
	// to set up.
	reinit     projects.Project
	reinitOpen bool
	// keys caches the sidebar's keys of the projects, by path, until they reload.
	keys map[string]string

	// The Project settings dialog edits the project at settingsPath.
	settings      bool
	settingsPath  string
	projectName   string
	tracking      bool   // the dialog's "Track implementation" choice
	uiPaths       string // the dialog's interface code folders, one per line
	projectPrompt string // the dialog's additional prompt
	projectError  string

	// The project libraries dialog lists the libraries of libsProject.
	libsOpen     bool
	libsProject  projects.Project
	projectLibs  projectLibraries
	systemDialog systemDocumentDialog
	libs         librarySection
	cli          cliInstall
}

// openDashboard shows Home in the window, opening the window when it is
// closed.
func openDashboard() {
	w := openAppWindow()
	w.showHome()
	w.win.Show()
	w.win.Focus()
}

// showHome shows Home in place of the design.
func (w *editorWindow) showHome() {
	w.home, w.settings = true, false
	if w.dash != nil {
		w.dash.reload()
	}
	w.retitle()
	changed()
}

// newDashboard builds Home with the registered projects. It shows once
// attached to its window.
func newDashboard() *dashboard {
	registered, err := projects.Load()
	if err != nil {
		reportError(err)
	}
	return &dashboard{projects: registered}
}

// attach starts Home in win: it watches the installed blueline-cli while win
// is open.
func (d *dashboard) attach(win *mygo.Window) {
	d.win = win
	d.win.OnClosed(func() { d.cli.closed = true })
	d.cli.refresh(d.win)
	d.libs.refresh(true)
}

// reload reads the projects again, as the editor records when they open.
func (d *dashboard) reload() {
	registered, err := projects.Load()
	if err != nil {
		reportError(err)
		return
	}
	d.projects, d.keys, d.stale = registered, nil, true
	d.libs.refresh(true)
}

// projectKey is the key the sidebar knows p by.
func (d *dashboard) projectKey(p projects.Project) string {
	key, ok := d.keys[p.Path]
	if !ok {
		if d.keys == nil {
			d.keys = map[string]string{}
		}
		key = canonicalProject(p)
		d.keys[p.Path] = key
	}
	return key
}

// projectAvailability reports whether the folder of the project at root is
// missing, or is there without a .blueline folder.
func projectAvailability(root string) (missing, bare bool) {
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return true, false
	}
	info, err := os.Stat(projects.DesignDir(root))
	return false, err != nil || !info.IsDir()
}

// recentProjects orders the projects for Home, the most recently opened
// first. Showing a project's design marks it opened, so the one in use leads.
func recentProjects(registered []projects.Project) []projects.Project {
	sorted := slices.Clone(registered)
	slices.SortStableFunc(sorted, func(a, b projects.Project) int { return b.Opened.Compare(a.Opened) })
	return sorted
}

// homeView is Home.
func (w *editorWindow) homeView() {
	p := appPalette()
	d := w.dash
	ui.DynamicOn(live(func() shortcut { return commandByID("find").shortcuts()[0] }), func(key shortcut) {
		ui.Shortcut(key.mods, key.key, act(d.focusProjectSearch))
	})
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.bg)).Children(func() {
		ui.ScrollView().Key("home").Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(40, 24), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.MaxWidth(860), style.Gap(48)).Children(func() {
					d.cliUpdateNotice(p)
					if startupNotice != "" {
						components.Text(startupNotice).Style(style.FontSize(12), style.TextColor(p.muted))
					}
					ui.DynamicOn(live(func() bool { return len(d.projects) == 0 }), func(empty bool) {
						if empty {
							w.firstRun()
							return
						}
						w.projectsSection()
						d.librariesSection()
					})
				})
			})
		})
	})
	d.newLibraryDialog()
	d.deleteLibraryDialog()
}

// homeHeader is the title of Home before any project was added.
func homeHeader(description string) {
	p := appPalette()
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		components.Text("Projects").Style(style.FontSize(28), style.FontWeight(700))
		components.Text(description).Style(style.FontSize(13), style.TextColor(p.muted))
	})
}

// firstRun is Home before any project was added.
func (w *editorWindow) firstRun() {
	p := appPalette()
	if inBrowser {
		homeHeader("Projects you add in the Blueline app on this computer appear here.")
		return
	}
	homeHeader("Open a folder to start designing. Projects you open appear here.")
	ui.Column().Style(style.Width(style.Fill), style.Height(280), style.Gap(12), style.Padding(24), style.Radius(10), style.BorderWidth(1), style.BorderColor(p.strong), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Row().Style(style.Width(44), style.Height(44), style.Radius(10), style.Background(p.raised), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			components.Icon(lucide.FolderPlus()).Style(style.Width(20), style.Height(20), style.TextColor(p.muted))
		})
		components.Text("No projects yet").Style(style.FontSize(13), style.FontWeight(600))
		components.Text("Choose a folder to open it as a project. Blueline keeps its designs in .blueline.").Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.tertiary))
		primaryButton("Add project").OnClick(w.addProject)
	})
}

// primaryButton is the design system's Button / Primary.
func primaryButton(label string) ui.Element {
	return components.Button(label, components.ButtonPrimary).Style(style.Height(28), style.Padding(0, 16), style.Radius(6), style.FontSize(12), style.FontWeight(500))
}

// secondaryButton is the design system's Button.
func secondaryButton(label string) ui.Element {
	p := appPalette()
	return components.Button(label, components.ButtonSecondary).Style(style.Height(28), style.Padding(0, 16), style.Radius(6), style.FontSize(12), style.FontWeight(500), style.Background(p.raised), style.BorderWidth(1), style.BorderColor(p.border))
}

// iconButton is the design system's Icon button.
func iconButton(icon *ui.SVG, label string) ui.Element {
	p := appPalette()
	return components.IconButton(icon, label, components.IconButtonPlain).Style(style.Width(28), style.Height(28), style.Radius(6), style.BorderWidth(1), style.BorderColor(p.border), style.TextColor(p.muted))
}

// chooseProject opens the project in the sidebar, first asking where its folder
// went when it is missing, or whether to set it up when it is bare.
func (w *editorWindow) chooseProject(project projects.Project, missing, bare bool) {
	switch {
	case missing:
		w.dash.relocateProject(project.Path)
	case bare:
		w.dash.reinit, w.dash.reinitOpen = project, true
	default:
		w.openProject(project)
	}
}

// reinitDialog offers to create the .blueline folder a project is without.
func (w *editorWindow) reinitDialog() {
	d, p := w.dash, appPalette()
	open := bound(func() bool { return d.reinitOpen }, func(v bool) { d.reinitOpen = v })
	components.Dialog(open, components.DialogOptions{Label: "Set up project"}, func(panel ui.Element) {
		observeChanges(panel)
		panel.Style(style.Width(440), style.Padding(28), style.Gap(16), style.Background(p.panel), style.Radius(12))
		panel.Children(func() {
			components.Text(d.reinit.Name+" has no .blueline folder").Style(style.FontWeight(style.Bold), style.FontSize(20))
			components.Text("Set up the project to create a .blueline folder for its designs. Your other files are not touched.").Style(style.TextColor(p.muted), style.FontSize(13))
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(10)).Children(func() {
				components.Button("Cancel", components.ButtonSecondary).OnClick(func() { d.reinitOpen = false })
				components.Button("Set up", components.ButtonPrimary).OnClick(func() {
					d.reinitOpen = false
					if err := projects.Initialize(d.reinit); err != nil {
						reportError(err)
						return
					}
					d.stale = true
					w.openProject(d.reinit)
				})
			})
		})
	})
}

// canonicalProject is the key the sidebar knows the project by.
func canonicalProject(p projects.Project) string { return docpath.Canonical(p.Path) }

// importDesign asks for a design file and copies it, with its local assets
// and libraries, into the project, then opens it.
func (w *editorWindow) importDesign(project projects.Project) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w.win, Title: "Import design", Filters: designFileTypes})
	if err != nil || len(paths) == 0 {
		if err != nil && !errors.Is(err, mygo.ErrCanceled) {
			reportError(err)
		}
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorWindow.importDesign", "editor")
		path, err := projects.ImportDesign(project, paths[0])
		update(w.win, func() {
			if err == nil {
				_, err = openProjectDesign(path)
			}
			if err != nil {
				reportError(err)
				return
			}
			w.leaveHome()
		})
	}()
}

// openedAgos word how long ago a project was opened.
var openedAgos = []humanize.RelTimeMagnitude{
	{D: time.Minute, Format: "just now"},
	{D: 2 * time.Minute, Format: "1 minute ago"},
	{D: time.Hour, Format: "%d minutes ago", DivBy: time.Minute},
	{D: 2 * time.Hour, Format: "1 hour ago"},
	{D: humanize.Day, Format: "%d hours ago", DivBy: time.Hour},
	{D: 2 * humanize.Day, Format: "1 day ago"},
	{D: humanize.Week, Format: "%d days ago", DivBy: humanize.Day},
	{D: 2 * humanize.Week, Format: "1 week ago"},
	{D: 35 * humanize.Day, Format: "%d weeks ago", DivBy: humanize.Week},
}

// openedAgo says how long before now t was: minutes, hours, days or weeks,
// then the date.
func openedAgo(t, now time.Time) string {
	if ago, ok := textfmt.Ago(t, now, openedAgos); ok {
		return ago
	}
	return "on " + t.Format("Jan 2, 2006")
}

func displayProjectPath(path string) string {
	// The stored path stays absolute; abbreviate the home directory only for display.
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func reportError(err error) {
	if err != nil {
		errorreport.Capture(err, "reportError", "editor")
		mygo.Dialog.Error("Blueline", err.Error())
	}
}

// sectionTitle is a heading of a section on Home and in dialogs.
func sectionTitle(title string) {
	components.Text(title).Style(style.FontSize(18), style.FontWeight(600))
}

// projectIndex is the index of the registered project at path, or -1.
func (d *dashboard) projectIndex(path string) int {
	return slices.IndexFunc(d.projects, func(p projects.Project) bool { return p.Path == path })
}

func (d *dashboard) openProjectSettings(project projects.Project) {
	d.settings, d.settingsPath = true, project.Path
	d.projectName = project.Name
	file, _ := implementation.Load(project.Path)
	d.tracking, d.uiPaths = file.Enabled, strings.Join(file.UIPaths, "\n")
	d.projectError = ""
	prompt, err := toolhost.ProjectPrompt(project)
	if err != nil {
		d.projectError = err.Error()
	}
	d.projectPrompt = prompt
}

func (d *dashboard) projectSettingsDialog() {
	open := bound(func() bool { return d.settings }, func(v bool) { d.settings = v })
	components.Dialog(open, components.DialogOptions{Label: "Project settings"}, func(panel ui.Element) {
		observeChanges(panel)
		p := appPalette()
		rule := func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.NoShrink(true), style.Background(p.border))
		}
		panel.Style(style.Width(480), style.Padding(0), style.Gap(0), style.Background(p.panel))
		panel.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(16, 16, 16, 24), style.Align(style.Center)).Children(func() {
				components.Text("Project settings").Style(style.Grow(1), style.FontSize(18), style.FontWeight(600))
				components.IconButton(lucide.X(), "Close", components.IconButtonPlain).Style(style.Width(28), style.Height(28), style.TextColor(p.muted)).
					OnClick(func() { d.settings = false })
			})
			rule()
			ui.ScrollView().Style(style.Width(style.Fill), style.Shrink(1), style.MinHeight(0), style.Padding(0, 24)).Children(func() {
				d.projectSettingsFields(rule)
			})
			ui.Show(live(func() bool { return d.projectError != "" }), func() {
				ui.Text(live(func() string { return d.projectError })).Style(style.Padding(8, 24), style.FontSize(13), style.TextColor(style.Palette.Danger))
			})
			rule()
			ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(16, 24), style.Justify(style.End), style.Gap(8)).Children(func() {
				components.Button("Cancel", components.ButtonOutline).OnClick(func() { d.settings = false })
				components.Button("Save", components.ButtonPrimary).OnClick(d.saveProjectSettings)
			})
		})
	})
}

// projectSettingsFields is the body of the project settings dialog, its groups
// divided by rule.
func (d *dashboard) projectSettingsFields(rule func()) {
	p := appPalette()
	text := func(field *string) *ui.Signal[string] {
		return bound(func() string { return *field }, func(v string) { *field = v })
	}
	title := func(s string) {
		components.Text(s).Style(style.FontSize(13))
	}
	note := func(s string) {
		components.Text(s).Style(style.FontSize(12), style.TextColor(p.muted))
	}
	group := func(children func()) {
		ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(16, 0), style.Gap(4)).Children(children)
	}
	// row is a title over what it means, with its control at the end.
	row := func(name string, detail, control func()) {
		ui.Row().Style(style.Width(style.Fill), style.Gap(16), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				title(name)
				detail()
			})
			control()
		})
	}

	group(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			components.Text("Name").Style(style.Grow(1), style.FontSize(13))
			components.TextBox(text(&d.projectName), components.TextBoxOptions{}).Label("Project name").Style(style.Width(240))
		})
	})
	rule()
	group(func() {
		title("Additional prompt")
		note("Sent to the agent with every request. Saved as .blueline/PROMPT.md.")
		components.TextBox(text(&d.projectPrompt), components.TextBoxOptions{Multiline: true}).Label("Additional prompt").Lines(4, 8).Style(style.Width(style.Fill), style.Margin(8, 0, 0))
	})
	rule()
	group(func() {
		row("Track implementation", func() {
			note("Records which designs are in code, and when either side changes.")
		}, func() {
			tracking := bound(func() bool { return d.tracking }, func(v bool) { d.tracking = v })
			components.Switch(tracking, "Track implementation", components.SwitchOptions{HideLabel: true, Compact: true})
		})
		ui.Show(live(func() bool { return d.tracking }), func() {
			ui.Column().Style(style.Width(style.Fill), style.Margin(12, 0, 0), style.Gap(8)).Children(func() {
				title("Interface code")
				components.TextBox(text(&d.uiPaths), components.TextBoxOptions{Multiline: true}).Label("Interface code").Lines(3, 6).Style(style.Width(style.Fill), style.Font(monoFont))
				note("One folder or file per line, relative to the project folder. Code no design covers is listed in the Implementation tab.")
			})
		})
	})
	rule()
	group(func() {
		row("Folder", func() {
			components.Text(displayProjectPath(d.settingsPath)).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
		}, func() {
			if !inBrowser {
				components.Button("Locate…", components.ButtonOutline).Label("Locate folder").OnClick(func() { d.relocateProject(d.settingsPath) })
			}
		})
	})
	rule()
	group(func() {
		row("Remove from projects", func() {
			note("Takes it off this list. Your files stay on disk.")
		}, func() {
			components.Button("Remove", components.ButtonOutline).Label("Remove from projects").OnClick(func() { d.removeProject(d.settingsPath) })
		})
	})
}

func (d *dashboard) saveProjectSettings() {
	i := d.projectIndex(d.settingsPath)
	if i < 0 {
		d.settings = false
		return
	}
	ps, err := projects.Rename(d.projects, i, d.projectName)
	if err != nil {
		d.projectError = err.Error()
		return
	}
	if err := toolhost.SetProjectPrompt(ps[i], d.projectPrompt); err != nil {
		d.projectError = err.Error()
		return
	}
	d.projects = ps
	if appWindow != nil {
		if s := appWindow.space(canonicalProject(ps[i])); s != nil {
			s.name = ps[i].Name
		}
	}
	if err := implementation.SetEnabled(ps[i].Path, d.tracking); err != nil {
		d.projectError = err.Error()
		return
	}
	if d.tracking {
		if err := implementation.SetUIPaths(ps[i].Path, strings.Split(d.uiPaths, "\n")); err != nil {
			d.projectError = err.Error()
			return
		}
	}
	d.settings = false
}

// relocateProject asks where the folder of the project at path went.
func (d *dashboard) relocateProject(path string) {
	i := d.projectIndex(path)
	if i < 0 {
		return
	}
	folder := chooseFolder(d.win, "Locate "+d.projects[i].Name)
	if folder == "" {
		return
	}
	was := canonicalProject(d.projects[i])
	ps, err := projects.Relink(d.projects, i, folder)
	if err != nil {
		reportError(err)
		return
	}
	d.projects, d.settings, d.keys, d.stale = ps, false, nil, true
	if appWindow == nil || was == canonicalProject(ps[i]) {
		return
	}
	// The sidebar follows the project to its new folder.
	if s := appWindow.space(was); s != nil {
		appWindow.closeProject(s)
		appWindow.openSpace(canonicalProject(ps[i]), ps[i].Name)
	}
}

// removeProject takes the project at path out of the projects, and out of the
// sidebar. Its files stay on disk.
func (d *dashboard) removeProject(path string) {
	i := d.projectIndex(path)
	if i < 0 {
		return
	}
	removed := d.projects[i]
	next := slices.Delete(slices.Clone(d.projects), i, i+1)
	if err := projects.Save(next); err != nil {
		reportError(err)
		return
	}
	d.projects, d.settings = next, false
	if appWindow != nil {
		if s := appWindow.space(canonicalProject(removed)); s != nil {
			appWindow.closeProject(s)
		}
	}
}

// projectLibrariesDialog manages the libraries the project holds copies of.
func (d *dashboard) projectLibrariesDialog() {
	open := bound(func() bool { return d.libsOpen }, func(v bool) { d.libsOpen = v })
	components.Dialog(open, components.DialogOptions{Label: "Project libraries"}, func(panel ui.Element) {
		observeChanges(panel)
		panel.Label(d.libsProject.Name+" libraries").Style(style.Width(720), style.Padding(28), style.Gap(16), style.Background(appPalette().panel))
		panel.Children(func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(560)).Children(func() {
				d.projectLibrariesView(d.libsProject)
			})
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
				components.Button("Done", components.ButtonPrimary).OnClick(func() { d.libsOpen = false })
			})
		})
	})
}

// cliUpdateNotice is one muted line, shown only when the installed
// blueline-cli differs from this app's.
func (d *dashboard) cliUpdateNotice(colors chromePalette) {
	ui.Show(live(func() bool { return !inBrowser && d.cli.needsUpdate() }), func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Text("The installed blueline-cli is out of date.").Style(style.FontSize(12), style.TextColor(colors.muted))
			components.Button("Update", components.ButtonGhost).Style(style.FontSize(12)).Disabled(live(func() bool { return d.cli.busy })).OnClick(func() { d.cli.install(d.win) })
		})
	})
}
