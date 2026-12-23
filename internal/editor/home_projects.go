package editor

// home_projects.go: Home's table of projects, with its search and pages, and
// what it reads from the folders of the projects shown.

import (
	"blueline/internal/gitrepo"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const (
	// homePageSize is how many projects a page of Home's table shows.
	homePageSize  = 10
	homeRowHeight = 52
)

// homeRead is what Home reads of a project's folder.
type homeRead struct {
	missing, bare bool
	branch        string // "" outside a git repository
	branchErr     error
	updates       int // libraries with an update available
}

func readHomeProject(p projects.Project, store libraries.Store, storeReady bool) homeRead {
	var read homeRead
	if read.missing, read.bare = projectAvailability(p.Path); read.missing {
		return read
	}
	read.branch, read.branchErr = gitrepo.Branch(p.Path)
	if storeReady {
		read.updates = projects.LibrariesWithUpdates(p, store)
	}
	return read
}

// readRows reads the folders of the projects on the page, off the main thread,
// when the page changes and again when the last reading is old.
func (d *dashboard) readRows(c *ui.Context, shown []projects.Project) {
	if d.reading || !d.stale && slices.Equal(shown, d.readShown) && time.Since(d.readAt) < libraryRescan {
		return
	}
	d.reading, d.stale, d.readShown = true, false, slices.Clone(shown)
	snapshot, store, storeReady := d.readShown, d.libs.store, d.libs.storeReady
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("dashboard.readRows", "editor")
		reads := make(map[string]homeRead, len(snapshot))
		for _, p := range snapshot {
			reads[p.Path] = readHomeProject(p, store, storeReady)
		}
		c.Post(func() {
			d.publishReads(reads)
			changed()
		})
	}()
}

// publishReads keeps the new readings, logging why one failed the first time it
// does.
func (d *dashboard) publishReads(reads map[string]homeRead) {
	for path, read := range reads {
		if read.branchErr != nil && d.reads[path].branchErr == nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "dashboard.readRows", "editor", fmt.Errorf("read project %s: %w", path, read.branchErr))
		}
	}
	if d.reads == nil {
		d.reads = map[string]homeRead{}
	}
	maps.Copy(d.reads, reads)
	d.reading, d.readAt = false, time.Now()
}

// recentPage is the page of Home's table shown.
type recentPage struct {
	shown        []projects.Project
	total, pages int
	first        int
}

// recentPage filters the recent projects by the search, clamps the page to
// the matches and cuts it out.
func (d *dashboard) recentPage() recentPage {
	recent := recentProjects(d.projects)
	if q := strings.ToLower(strings.TrimSpace(d.search)); q != "" {
		recent = slices.DeleteFunc(recent, func(p projects.Project) bool {
			return !strings.Contains(strings.ToLower(p.Name+"\n"+p.Path), q)
		})
	}
	pages := (len(recent) + homePageSize - 1) / homePageSize
	d.page = max(0, min(d.page, pages-1))
	first := d.page * homePageSize
	return recentPage{recent[first:min(first+homePageSize, len(recent))], len(recent), pages, first}
}

// projectsSection is the header of Home's projects and their table, a page at
// a time.
func (w *editorWindow) projectsSection() {
	p, d, c := appPalette(), w.dash, ui.Current()
	page := live(d.recentPage)
	searching := func() bool { return strings.TrimSpace(d.search) != "" }
	ui.Column().Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			sectionTitle("Projects")
			homeCount(func() int { return len(d.projects) })
			ui.Spacer().Style(style.Grow(1))
			d.projectSearch()
			if !inBrowser {
				primaryButton("Add project").OnClick(w.addProject)
			}
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			ui.Show(live(func() bool { return page().total > 0 }), homeTableHeader, func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Padding(8, 12), style.Align(style.Center)).Children(func() {
					ui.Text(live(func() string { return "No projects match “" + strings.TrimSpace(d.search) + "”" })).
						Style(style.FontSize(13), style.TextColor(p.muted), style.MinWidth(0), style.SingleLine(true))
					secondaryButton("Clear search").OnClick(d.clearProjectSearch)
				})
			})
			ui.For(live(func() []projects.Project {
				shown := page().shown
				d.readRows(c, shown)
				return shown
			}), func(project projects.Project) string { return project.Path }, w.homeProjectRow)
			ui.Show(live(func() bool { return page().total > 0 && (searching() || page().pages >= 2) }), func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Padding(8, 12, 0), style.Align(style.Center)).Children(func() {
					ui.Text(live(func() string {
						pg := page()
						if searching() {
							return matchSummary(pg.total, len(d.projects))
						}
						return fmt.Sprintf("%d–%d of %d", pg.first+1, pg.first+len(pg.shown), pg.total)
					})).Style(style.FontSize(12), style.TextColor(p.tertiary), style.Grow(1))
					ui.Show(live(func() bool { return page().pages >= 2 }), func() {
						iconButton(lucide.ChevronLeft(), "Previous page").Disabled(live(func() bool { return d.page == 0 })).OnClick(func() { d.page-- })
						iconButton(lucide.ChevronRight(), "Next page").Disabled(live(func() bool { return d.page >= page().pages-1 })).OnClick(func() { d.page++ })
					})
				})
			})
		})
	})
}

// matchSummary says how many of the projects a search found.
func matchSummary(found, total int) string {
	if found == 1 {
		return fmt.Sprintf("1 of %d projects matches", total)
	}
	return fmt.Sprintf("%d of %d projects match", found, total)
}

// homeCount is the number beside a section's heading on Home.
func homeCount(n func() int) {
	ui.Text(live(func() string { return strconv.Itoa(n()) })).Style(style.FontSize(12), style.TextColor(appPalette().tertiary))
}

// focusProjectSearch takes the keyboard to Home's search, as Find asks.
func (d *dashboard) focusProjectSearch() { d.focusSearch = true }

func (d *dashboard) clearProjectSearch() { d.search, d.page = "", 0 }

func (d *dashboard) projectSearch() {
	p := appPalette()
	ui.Row().Style(style.Width(260), style.MinWidth(160), style.Height(32), style.Padding(0, 8, 0, 12), style.Gap(8), style.Align(style.Center), style.Radius(6), style.Background(p.raised),
		style.BorderWidth(1), style.BorderColor(p.raised), style.FocusWithin(style.BorderColor(p.accent))).Children(func() {
		navIcon(lucide.Search(), 14)
		query := bound(func() string { return d.search }, func(v string) { d.search, d.page = v, 0 })
		field := ui.TextInputBase(query).Placeholder("Search projects")
		field.Style(style.FontSize(13), style.Grow(1), style.MinWidth(0)).Label("Search projects").FocusRing(false)
		field.OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEscape || d.search == "" {
				return false
			}
			d.clearProjectSearch()
			changed()
			return true
		})
		ui.Watch(live(func() bool { return d.focusSearch }), func(focus, _ bool) {
			if focus {
				d.focusSearch = false
				field.Focus()
				field.SetTextSelection(0, math.MaxInt)
			}
		})
		ui.Show(live(func() bool { return d.search != "" }), func() {
			navButton(lucide.X(), "Clear search field", 20).OnClick(d.clearProjectSearch)
		}, func() {
			ui.Text(live(func() string { return commandByID("find").shortcuts()[0].String() })).Style(style.FontSize(12), style.TextColor(p.tertiary), style.NoShrink(true))
		})
	})
}

// homeColumns lays a line of the projects table out in its columns. Beside a
// wide sidebar, status and branch give way so the name stays.
func homeColumns(name, status, branch, opened func()) {
	ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(140), style.Gap(12), style.Align(style.Center), style.Overflow(style.Clip)).Children(name)
		ui.Row().Style(style.Width(180), style.Shrink(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.Overflow(style.Clip)).Children(status)
		ui.Row().Style(style.Width(140), style.Shrink(1), style.MinWidth(0), style.Gap(4), style.Align(style.Center), style.Overflow(style.Clip)).Children(branch)
		ui.Row().Style(style.Width(96), style.NoShrink(true), style.Justify(style.End)).Children(opened)
		ui.Box().Style(style.Width(24), style.NoShrink(true)) // the row's menu
	})
}

func homeTableHeader() {
	p := appPalette()
	title := func(text string) func() {
		return func() {
			components.Text(text).Style(style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true))
		}
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 12), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.strong)).Children(func() {
		homeColumns(title("Name"), title("Status"), title("Branch"), title("Last opened"))
	})
}

// homeProjectRow is a project on Home. Choosing it opens it in the sidebar, or
// shows it there.
func (w *editorWindow) homeProjectRow(project projects.Project) {
	p, d := appPalette(), w.dash
	sidebar := func() *workspace { return w.space(d.projectKey(project)) }
	menu := func(m *ui.Menu) { w.homeProjectMenu(m, project) }
	row := ui.Row().Style(style.Width(style.Fill)).Group()
	row.ContextMenu(menu)
	row.Children(func() {
		button := components.Button("", components.ButtonGhost).Label(project.Name).
			Style(style.Width(style.Fill), style.Height(homeRowHeight), style.Padding(0, 12), style.Radius(6), style.Justify(style.Start), style.TextAlign(style.Start),
				style.GroupHover(style.Background(p.raised)))
		// Read afresh: the row's reading may be old, or not in yet, and opening
		// a folder that is not set up would set it up.
		button.OnClick(func() {
			missing, bare := projectAvailability(project.Path)
			w.chooseProject(project, missing, bare)
		})
		button.Children(func() {
			homeColumns(func() {
				projectAvatar(project.Name, 28, 6, 12)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2), style.Align(style.Start)).Children(func() {
					components.Text(project.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
					components.Text(displayProjectPath(project.Path)).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true))
				})
			}, func() {
				ui.DynamicOn(live(func() homeStatus { return homeStatusOf(sidebar(), d.reads[project.Path]) }), homeStatusCell)
			}, func() {
				ui.DynamicOn(live(func() homeBranch {
					read, known := d.reads[project.Path]
					// The sidebar watches the projects it holds.
					if s := sidebar(); s != nil && s.scan.designDir != "" {
						return homeBranch{true, s.scan.branch}
					}
					return homeBranch{known, read.branch}
				}), homeBranchCell)
			}, func() {
				ui.Text(live(func() string { return lastOpened(project.Opened, time.Now()) })).Style(style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true))
			})
		})
		navButton(lucide.Ellipsis(), "Actions for "+project.Name, 24).
			Style(style.Position(style.Absolute), style.Top((homeRowHeight-24)/2), style.Right(12), style.Opacity(0), style.GroupHover(style.Opacity(1)), style.FocusVisible(style.Opacity(1))).
			PopoverMenuButton(menu)
	})
}

// homeStatusKind is the one thing a project's row says of it, the most
// pressing first.
type homeStatusKind uint8

const (
	homeQuiet homeStatusKind = iota
	homeRunning
	homeUnsaved
	homeOpen
	homeUpdates
	homeMissing
	homeBare
)

type homeStatus struct {
	kind    homeStatusKind
	updates int
}

// homeStatusOf is the status of the project read, s its place in the sidebar or
// nil. A folder that is not set up, or gone, does not count as open.
func homeStatusOf(s *workspace, read homeRead) homeStatus {
	switch {
	case s != nil && s.running():
		return homeStatus{kind: homeRunning}
	case s != nil && s.edited():
		return homeStatus{kind: homeUnsaved}
	case s != nil && !read.missing && !read.bare:
		return homeStatus{kind: homeOpen}
	case read.updates > 0:
		return homeStatus{homeUpdates, read.updates}
	case read.missing:
		return homeStatus{kind: homeMissing}
	case read.bare:
		return homeStatus{kind: homeBare}
	}
	return homeStatus{}
}

func homeStatusCell(status homeStatus) {
	p := appPalette()
	line := func(icon *ui.SVG, text string, tint, ink style.Color) {
		if icon == nil {
			components.Spinner(components.SpinnerRing).Label(text).Style(style.Width(14), style.Height(14), style.NoShrink(true))
		} else {
			components.Icon(icon).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(tint))
		}
		components.Text(text).Style(style.FontSize(12), style.TextColor(ink), style.SingleLine(true), style.MinWidth(0))
	}
	switch status.kind {
	case homeRunning:
		line(nil, "Agent running", p.accent, p.accentText)
	case homeUnsaved:
		line(lucide.CircleDot(), "Unsaved changes", p.warning, p.warning)
	case homeOpen:
		line(lucide.FolderOpen(), "Open", style.Palette.AccentHover, style.Palette.AccentHover)
	case homeUpdates:
		line(lucide.CircleArrowDown(), updateCountLabel(status.updates), p.muted, p.muted)
	case homeMissing:
		line(lucide.FolderX(), "Folder not found", p.warning, p.warning)
	case homeBare:
		line(lucide.TriangleAlert(), "Not set up", p.warning, p.warning)
	case homeQuiet:
	}
}

// homeBranch is the branch a row shows, once known.
type homeBranch struct {
	known bool
	name  string // "" outside a git repository
}

func homeBranchCell(branch homeBranch) {
	p := appPalette()
	switch {
	case !branch.known:
	case branch.name == "":
		components.Text("—").Style(style.FontSize(12), style.TextColor(p.tertiary))
	default:
		navIcon(lucide.GitBranch(), 12)
		components.Text(branch.name).Tooltip(branch.name).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.MinWidth(0))
	}
}

// lastOpened says when a project was last shown, "" when that was not recorded.
func lastOpened(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(now.Location())
	day := func(t time.Time) time.Time {
		year, month, date := t.Date()
		return time.Date(year, month, date, 0, 0, 0, 0, time.UTC)
	}
	days := int(day(now).Sub(day(t)) / (24 * time.Hour))
	switch elapsed := now.Sub(t); {
	case elapsed < time.Minute:
		return "Now"
	case elapsed < 24*time.Hour:
		return editedAgo(t, now)
	case days == 1:
		return "Yesterday"
	case days < 6:
		return fmt.Sprintf("%d days ago", days)
	case t.Year() == now.Year():
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}

// homeProjectMenu is a project row's menu.
func (w *editorWindow) homeProjectMenu(m *ui.Menu, project projects.Project) {
	d := w.dash
	missing := d.reads[project.Path].missing
	m.Item("Open").Disabled(missing).OnClick(act(func() {
		_, bare := projectAvailability(project.Path)
		w.chooseProject(project, false, bare)
	}))
	m.Item(revealLabel()).Disabled(missing).OnClick(act(func() {
		mygo.Shell.ShowItemInFolder(project.Path)
	}))
	m.Item("Project settings…").OnClick(act(func() {
		d.openProjectSettings(project)
	}))
	m.Separator()
	m.Item("Remove from Home").OnClick(act(func() {
		d.removeProject(project.Path)
	}))
}
