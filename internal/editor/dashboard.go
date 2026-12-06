package editor

// dashboard.go implements Home: the projects opened before, to open on the
// rail, and the component libraries. It shows in the window in place of the
// editor.

import (
	"blueline/internal/ble"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type dashboard struct {
	win      *mygo.Window
	projects []projects.Project
	// unavailable holds the paths of the projects whose folder is missing;
	// uninitialized those whose folder is there but has no .blueline folder.
	unavailable   map[string]bool
	uninitialized map[string]bool
	page          int    // the page of the Recent list shown, from 0
	search        string // narrows the Recent list to matching projects
	// reinit is the project whose missing .blueline folder the person is asked
	// to re-initialize.
	reinit     projects.Project
	reinitOpen bool
	// keys caches the rail keys of the projects, by path, until they reload.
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
	updateBadges updateBadges
	cli          cliInstall
}

// openDashboard shows Home in the window, opening the window when it is
// closed.
func openDashboard() {
	w := openAppWindow()
	w.home, w.settings = true, false
	w.dash.reload()
	w.retitle()
	w.win.Show()
	w.win.Focus()
	w.win.Invalidate()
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
	d.refreshAvailability()
}

// reload reads the projects again, as the editor records when they open.
func (d *dashboard) reload() {
	registered, err := projects.Load()
	if err != nil {
		reportError(err)
		return
	}
	d.projects, d.keys = registered, nil
	d.libs.refresh(true)
	d.refreshAvailability()
}

// projectKey is the key the rail knows p by.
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

// refreshAvailability finds, off the main thread, the projects whose folder
// is missing.
func (d *dashboard) refreshAvailability() {
	snapshot := slices.Clone(d.projects)
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("dashboard.refreshAvailability", "editor")
		missing, bare := map[string]bool{}, map[string]bool{}
		for _, p := range snapshot {
			if info, err := os.Stat(p.Path); err != nil || !info.IsDir() {
				missing[p.Path] = true
				continue
			}
			info, err := os.Stat(projects.DesignDir(p.Path))
			bare[p.Path] = err != nil || !info.IsDir()
		}
		d.win.Update(func() { d.unavailable, d.uninitialized = missing, bare })
	}()
}

// recentProjects orders the projects for Home, the most recently opened
// first. Showing a project on the rail marks it opened, so the one in use
// leads.
func recentProjects(registered []projects.Project) []projects.Project {
	sorted := slices.Clone(registered)
	slices.SortStableFunc(sorted, func(a, b projects.Project) int { return b.Opened.Compare(a.Opened) })
	return sorted
}

// homePageSize is how many projects a page of Home's Recent list shows.
const homePageSize = 10

// homeView is Home beside the rail.
func (w *editorWindow) homeView(c *ui.Context) {
	p := appPalette(c)
	d := w.dash
	ui.Row(c).Fill().Background(p.bg).Children(func() {
		w.projectRail(c, nil)
		ui.Scroll(c.Key("home")).Grow(1).MinWidth(0).FillHeight().Background(p.panel).Children(func() {
			ui.Column(c).FillWidth().Padding(24).AlignItems(ui.Center).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(860).Padding(32, 0, 0, 0).Gap(32).Children(func() {
					d.cliUpdateNotice(c, p)
					if startupNotice != "" {
						components.Text(c, startupNotice).FontSize(12).TextColor(p.muted)
					}
					if len(d.projects) == 0 {
						w.firstRun(c)
						return
					}
					w.homeHeader(c, "Projects you have opened before. Click one to open it in the rail.", true)
					w.recentSection(c)
					d.librariesSection(c)
				})
			})
		})
	})
	d.projectSettingsDialog(c)
	d.projectLibrariesDialog(c)
	w.reinitDialog(c)
	d.newLibraryDialog(c)
	d.deleteLibraryDialog(c)
	d.systemDialog.view(c, func() {
		d.systemDialog.create(d.win, func(path string) {
			if _, err := openProjectDesign(path); err != nil {
				reportError(err)
				return
			}
			w.leaveHome()
		})
	})
}

func (w *editorWindow) homeHeader(c *ui.Context, description string, add bool) {
	p := appPalette(c)
	ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			components.Text(c, "Projects").FontSize(28).FontWeight(700)
			components.Text(c, description).FontSize(13).TextColor(p.muted).Wrap()
		})
		if add && !inBrowser {
			primaryButton(c, "Add project").OnClick(w.addProject)
		}
	})
}

// firstRun is Home before any project was added.
func (w *editorWindow) firstRun(c *ui.Context) {
	p := appPalette(c)
	if inBrowser {
		w.homeHeader(c, "Projects you add in the Blueline app on this computer appear here.", false)
		return
	}
	w.homeHeader(c, "Open a folder to start designing. Projects you open appear here.", false)
	ui.Column(c).FillWidth().Height(280).Gap(12).Padding(24).Radius(10).Border(1, p.strong).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Row(c).Size(44, 44).Radius(10).Background(p.raised).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			components.Icon(c, lucide.FolderPlus()).Size(20, 20).TextColor(p.muted)
		})
		components.Text(c, "No projects yet").FontSize(13).FontWeight(600)
		components.Text(c, "Choose a folder to open it as a project. Blueline keeps its designs in .blueline.").FontSize(12).FontWeight(500).TextColor(p.tertiary).Wrap()
		primaryButton(c, "Add project").OnClick(w.addProject)
	})
}

// overline is a section's heading on Home.
func overline(c *ui.Context, text string) {
	components.Text(c, text).FontSize(11).FontWeight(600).LetterSpacing(0.6).TextColor(appPalette(c).tertiary)
}

// primaryButton is the design system's Button / Primary.
func primaryButton(c *ui.Context, label string) ui.Element {
	return components.Button(c, label, components.ButtonPrimary).Height(28).Padding(0, 16).Radius(6).FontSize(12).FontWeight(500)
}

// secondaryButton is the design system's Button.
func secondaryButton(c *ui.Context, label string) ui.Element {
	p := appPalette(c)
	return components.Button(c, label, components.ButtonSecondary).Height(28).Padding(0, 16).Radius(6).FontSize(12).FontWeight(500).
		Background(p.raised).Border(1, p.border)
}

// iconButton is the design system's Icon button.
func iconButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	p := appPalette(c)
	return components.IconButton(c, icon, label, components.IconButtonPlain).Size(28, 28).Radius(6).Border(1, p.border).TextColor(p.muted)
}

// recentSection lists the projects opened before, a page at a time.
func (w *editorWindow) recentSection(c *ui.Context) {
	p, d := appPalette(c), w.dash
	recent := recentProjects(d.projects)
	if q := strings.ToLower(strings.TrimSpace(d.search)); q != "" {
		recent = slices.DeleteFunc(recent, func(p projects.Project) bool {
			return !strings.Contains(strings.ToLower(p.Name+"\n"+p.Path), q)
		})
	}
	updates := d.updateBadges.count(d.projects, d.libs.store, d.libs.storeReady)
	pages := (len(recent) + homePageSize - 1) / homePageSize
	d.page = max(0, min(d.page, pages-1))
	first := d.page * homePageSize
	shown := recent[first:min(first+homePageSize, len(recent))]
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			overline(c, "Recent")
			components.Text(c, strconv.Itoa(len(recent))).Font(monoFont).FontSize(12).FontWeight(500).TextColor(p.tertiary)
		})
		components.TextBox(c.Key("project-search"), &d.search, components.TextBoxOptions{LeadingIcon: lucide.Search()}).
			Placeholder("Search projects").Label("Search projects").FillWidth().Height(32).FontSize(13).OnChange(func() { d.page = 0 })
		if len(recent) == 0 {
			components.Text(c, "No projects match your search.").FontSize(13).TextColor(p.muted)
		}
		for _, project := range shown {
			w.homeProjectRow(c, project, updates[project.Path])
		}
		if pages < 2 {
			return
		}
		ui.Row(c).FillWidth().Gap(8).Padding(4, 0, 0).AlignItems(ui.Center).Children(func() {
			components.Text(c, fmt.Sprintf("%d–%d of %d", first+1, first+len(shown), len(recent))).FontSize(12).FontWeight(500).TextColor(p.tertiary).Grow(1)
			iconButton(c.Key("previous"), lucide.ChevronLeft(), "Previous page").Disabled(d.page == 0).OnClick(func() { d.page-- })
			iconButton(c.Key("next"), lucide.ChevronRight(), "Next page").Disabled(d.page >= pages-1).OnClick(func() { d.page++ })
		})
	})
}

// homeProjectRow is a project on Home: what it is and whether it is open.
// Choosing it opens it on the rail, or shows it there.
func (w *editorWindow) homeProjectRow(c *ui.Context, project projects.Project, updates int) {
	p, d := appPalette(c), w.dash
	s := w.space(d.projectKey(project))
	missing, bare := d.unavailable[project.Path], d.uninitialized[project.Path]
	meta, metaColor := "", p.tertiary
	switch {
	case missing:
		meta, metaColor = "Folder not found", c.Theme().Warning
	case bare:
		meta, metaColor = "Not set up", c.Theme().Warning
	case s != nil:
		meta, metaColor = "Open", c.Theme().AccentHover
		if n := len(s.tabs); n > 0 {
			meta += " · " + fileCount(n)
		}
		if s.running() {
			meta += " · agent running"
		} else if s.edited() {
			meta += " · unsaved changes"
		}
	case !project.Opened.IsZero():
		meta = "Opened " + openedAgo(project.Opened, time.Now())
	}
	if updates > 0 && !missing {
		meta = strings.TrimPrefix(meta+" · "+updateCountLabel(updates), " · ")
	}
	row := components.Button(c.Key("home-project-"+project.Path), "", components.ButtonGhost).Label(project.Name).
		FillWidth().Padding(12).Radius(10).Background(p.panel).Border(1, p.border).Justify(ui.Start)
	row.ContextMenu(func(m *ui.Menu) { w.homeProjectMenu(m, project) })
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			projectAvatar(c, project.Name)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				components.Text(c, project.Name).FontSize(13).FontWeight(600).SingleLine()
				components.Text(c, displayProjectPath(project.Path)).Font(monoFont).FontSize(12).FontWeight(500).TextColor(p.tertiary).SingleLine()
			})
			if meta != "" {
				components.Text(c, meta).FontSize(12).FontWeight(500).TextColor(metaColor).SingleLine()
			}
			components.Icon(c, lucide.ChevronRight()).Size(14, 14).TextColor(p.tertiary)
		})
	})
	row.OnClick(func() {
		switch {
		case missing:
			d.relocateProject(project.Path)
		case bare:
			d.reinit, d.reinitOpen = project, true
		default:
			w.openProject(project)
		}
	})
}

// reinitDialog offers to recreate the .blueline folder a project lost.
func (w *editorWindow) reinitDialog(c *ui.Context) {
	d, p := w.dash, appPalette(c)
	components.Dialog(c, &d.reinitOpen, components.DialogOptions{Label: "Re-initialize project"}, func(panel ui.Element) {
		panel.Width(440).Padding(28).Gap(16).Background(p.panel).Radius(12)
		components.Text(c, d.reinit.Name+" has no .blueline folder").Bold().FontSize(20).Wrap()
		components.Text(c, "Re-initialize the project to create a new .blueline folder for its designs. Your other files are not touched.").Wrap().TextColor(p.muted).FontSize(13)
		ui.Row(c).FillWidth().Justify(ui.End).Gap(10).Children(func() {
			components.Button(c, "Cancel", components.ButtonSecondary).OnClick(func() { d.reinitOpen = false })
			components.Button(c, "Re-initialize", components.ButtonPrimary).OnClick(func() {
				d.reinitOpen = false
				if err := projects.Initialize(d.reinit); err != nil {
					reportError(err)
					return
				}
				d.refreshAvailability()
				w.openProject(d.reinit)
			})
		})
	})
}

// canonicalProject is the key the rail knows the project by.
func canonicalProject(p projects.Project) string { return ble.CanonicalDocumentPath(p.Path) }

// projectAvatar is a project's initials on its colour.
func projectAvatar(c *ui.Context, name string) {
	ui.Row(c).Size(railTileSize, railTileSize).Radius(10).Background(projectColor(c, name)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		components.Text(c, monogram(name)).FontSize(13).FontWeight(600).TextColor(projectInk(c))
	})
}

// homeProjectMenu is a project row's right-click menu.
func (w *editorWindow) homeProjectMenu(m *ui.Menu, project projects.Project) {
	d := w.dash
	missing := d.unavailable[project.Path]
	if m.Item("Open").Disabled(missing).Chosen() {
		w.openProject(project)
	}
	if m.Item(revealLabel()).Disabled(missing).Chosen() {
		mygo.Shell.ShowItemInFolder(project.Path)
	}
	if m.Item("Copy path").Chosen() {
		mygo.Clipboard.WriteText(project.Path)
	}
	m.Separator()
	if m.Item("Project settings…").Chosen() {
		d.openProjectSettings(project)
	}
	if m.Item("Libraries…").Disabled(missing).Chosen() {
		d.libsOpen, d.libsProject = true, project
		d.projectLibs.refresh(project, true)
	}
	if m.Item("Import design…").Disabled(missing).Chosen() {
		w.importDesign(project)
	}
	if m.Item("New design system…").Disabled(missing).Chosen() {
		d.systemDialog = newSystemDocumentDialog(project)
	}
	m.Separator()
	if m.Item("Locate folder…").Chosen() {
		d.relocateProject(project.Path)
	}
	if m.Item("Remove from projects").Chosen() {
		d.removeProject(project.Path)
	}
}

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
		w.win.Update(func() {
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

func fileCount(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// openedAgo says how long before now t was: minutes, hours, days or weeks,
// then the date.
func openedAgo(t, now time.Time) string {
	elapsed := now.Sub(t)
	switch {
	case elapsed < time.Minute:
		return "just now"
	case elapsed < time.Hour:
		return agoLabel(int(elapsed.Minutes()), "minute")
	case elapsed < 24*time.Hour:
		return agoLabel(int(elapsed.Hours()), "hour")
	case elapsed < 7*24*time.Hour:
		return agoLabel(int(elapsed.Hours()/24), "day")
	case elapsed < 35*24*time.Hour:
		return agoLabel(int(elapsed.Hours()/(7*24)), "week")
	}
	return "on " + t.Format("Jan 2, 2006")
}

func agoLabel(n int, unit string) string {
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s ago", n, unit)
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

func sectionTitle(c *ui.Context, title string) ui.Element {
	return components.Text(c, title).FontSize(18).FontWeight(600)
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

func (d *dashboard) projectSettingsDialog(c *ui.Context) {
	components.Dialog(c, &d.settings, components.DialogOptions{Label: "Project settings"}, func(panel ui.Element) {
		panel.Width(480).Padding(28).Gap(20).Background(appPalette(c).panel)
		components.Text(c, "Project settings").Bold().FontSize(22)
		components.Text(c, "Project name")
		components.TextBox(c, &d.projectName, components.TextBoxOptions{}).Label("Project name").FillWidth()
		if d.projectError != "" {
			components.Text(c, d.projectError).Wrap().TextColor(c.Theme().Danger)
		}
		components.Text(c, "Additional prompt")
		components.TextBox(c, &d.projectPrompt, components.TextBoxOptions{Multiline: true}).Label("Additional prompt").Lines(4, 8).FillWidth()
		components.Text(c, "Sent to the agent with every request in this project. Saved as .blueline/PROMPT.md.").Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		components.Checkbox(c, &d.tracking, "Track implementation")
		components.Text(c, "Record which designs are implemented in code, and see when the design or the code has changed since.").Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		if d.tracking {
			components.Text(c, "Interface code")
			components.TextBox(c, &d.uiPaths, components.TextBoxOptions{Multiline: true}).Label("Interface code").Lines(3, 6).FillWidth()
			components.Text(c, "One folder or file per line, such as internal/editor. Code here that no design covers is listed in the Implementation tab.").Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		}
		components.Text(c, "Removing a project only removes it from this list. Your files stay on disk.").Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			components.Button(c, "Locate folder…", components.ButtonSecondary).OnClick(func() { d.relocateProject(d.settingsPath) })
			components.Button(c, "Remove from projects", components.ButtonSecondary).OnClick(func() { d.removeProject(d.settingsPath) })
		})
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			components.Button(c, "Cancel", components.ButtonSecondary).OnClick(func() { d.settings = false })
			components.Button(c, "Save", components.ButtonPrimary).OnClick(d.saveProjectSettings)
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
	ps, err := projects.Relink(d.projects, i, folder)
	if err != nil {
		reportError(err)
		return
	}
	d.projects, d.settings, d.keys = ps, false, nil
	d.refreshAvailability()
}

// removeProject takes the project at path out of the projects, and off the
// rail. Its files stay on disk.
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
func (d *dashboard) projectLibrariesDialog(c *ui.Context) {
	components.Dialog(c, &d.libsOpen, components.DialogOptions{Label: d.libsProject.Name + " libraries"}, func(panel ui.Element) {
		panel.Width(720).Padding(28).Gap(16).Background(appPalette(c).panel)
		ui.Scroll(c).FillWidth().MaxHeight(560).Children(func() {
			d.projectLibrariesView(c, d.libsProject)
		})
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			components.Button(c, "Done", components.ButtonPrimary).OnClick(func() { d.libsOpen = false })
		})
	})
}

// cliUpdateNotice is one muted line, shown only when the installed
// blueline-cli differs from this app's.
func (d *dashboard) cliUpdateNotice(c *ui.Context, colors chromePalette) {
	if inBrowser || !d.cli.needsUpdate() {
		return
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Text(c, "The installed blueline-cli is out of date.").FontSize(12).TextColor(colors.muted)
		components.Button(c, "Update", components.ButtonGhost).FontSize(12).Disabled(d.cli.busy).OnClick(func() { d.cli.install(d.win) })
	})
}
