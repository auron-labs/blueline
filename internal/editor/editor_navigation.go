package editor

import (
	"blueline/internal/ble"
	"blueline/internal/errreport"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// editorNavigation holds disk discoveries; builders only read this snapshot.
type editorNavigation struct {
	projects       []projects.Project
	projectsLoaded bool
	current        *projects.Project
	designs        []projects.Design
	err            error
	path           string
	documentPath   string
	switcher       bool
	renaming       string // path of the open design whose file is being renamed
	renameName     string
	focus          string // desired focus, for the rename field
	folded         bool   // the sidebar's designs list is hidden
	creating       bool
	closed         bool
	refresh        chan string
	stop           chan struct{}
	off            func()
}

type navSnapshot struct {
	projects       []projects.Project
	current        *projects.Project
	designs        []projects.Design
	err            error
	path           string
	documentPath   string
	projectsLoaded bool
}

func (a *editorApp) startNavigation() {
	n := &a.nav
	n.refresh, n.stop = make(chan string, 1), make(chan struct{})
	n.off = a.doc.OnStateChange(func(st mygo.DocumentState) { a.refreshNavigation(st.Path) })
	a.refreshNavigation(a.doc.Path())
	go func() {
		defer errreport.Recover()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		path := ""
		var last *navSnapshot
		for {
			forced := false
			select {
			case <-n.stop:
				return
			case path = <-n.refresh:
				forced = true
			case <-ticker.C:
			}
			registered, err := projects.Load()
			projectsLoaded := err == nil
			p := projects.ForDocument(registered, path)
			var designs []projects.Design
			if err == nil && p != nil {
				designs, err = projects.DiscoverDesigns(*p)
			}
			resolvedPath := path
			documentPath := ble.CanonicalDocumentPath(path)
			if p != nil {
				if rel, err := filepath.Rel(ble.CanonicalDocumentPath(projects.DesignDir(p.Path)), documentPath); err == nil {
					documentPath = filepath.Join(p.Path, ".blueline", rel)
				}
			}
			snap := &navSnapshot{registered, p, designs, err, resolvedPath, documentPath, projectsLoaded}
			// Periodic ticks redraw only when discovery found something new.
			if !forced && last != nil && reflect.DeepEqual(snap, last) {
				continue
			}
			last = snap
			a.win.Update(func() {
				if n.closed || a.doc.Path() != resolvedPath {
					return
				}
				n.projects, n.current, n.designs, n.err, n.path = registered, p, designs, err, resolvedPath
				n.documentPath = documentPath
				n.projectsLoaded = projectsLoaded
			})
		}
	}()
}

func (a *editorApp) refreshNavigation(path string) {
	if a.nav.closed || a.nav.refresh == nil {
		return
	}
	select {
	case <-a.nav.refresh:
	default:
	}
	a.nav.refresh <- path
}

func (n *editorNavigation) close() {
	if n.closed {
		return
	}
	n.closed = true
	if n.off != nil {
		n.off()
	}
	if n.stop != nil {
		close(n.stop)
	}
}

func (a *editorApp) activeProject() *projects.Project {
	if a.doc != nil && a.doc.Path() == a.nav.path {
		return a.nav.current
	}
	return nil
}

// documentbar is the bar above the editor: the way home and the project
// switcher (which the project rail replaces), and a tab for each open design
// of the project.
func (a *editorApp) documentbar(c *ui.Context) {
	p := appPalette(c)
	ui.Row(c).FillWidth().Height(40).Padding(0, 16).Gap(8).AlignItems(ui.Center).
		Background(p.panel).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		if a.space == nil || !a.space.window.hasRail() {
			components.IconButton(c, lucide.House(), "Home", components.IconButtonPlain).Size(28, 28).OnClick(openDashboard)
			a.projectSwitcher(c)
			ui.Column(c).Width(1).Height(16).Background(p.border)
		}
		ui.ScrollHorizontal(c).Grow(1).Height(32).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				open := a.tabDocuments()
				for _, doc := range open {
					a.designTab(c, doc)
				}
				components.IconButton(c, lucide.Plus(), "New or open design", components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
					if m.Item("New design").Chosen() {
						a.newNavigationDocument()
					}
					var closed []projects.Design
					if a.activeProject() != nil {
						for _, design := range a.nav.designs {
							if !slices.ContainsFunc(open, func(doc documentHandle) bool {
								return ble.CanonicalDocumentPath(doc.Path()) == ble.CanonicalDocumentPath(design.Path)
							}) {
								closed = append(closed, design)
							}
						}
					}
					if len(closed) > 0 {
						m.Separator()
					}
					for _, design := range closed {
						if m.Item(filepath.Base(design.Path)).Chosen() {
							a.openNavigationDocument(design.Path)
						}
					}
					m.Separator()
					if m.Item("Open file…").Chosen() {
						if _, err := docs.OpenDialog(); err != nil && !errors.Is(err, mygo.ErrCanceled) {
							reportError(err)
						}
					}
				})
			})
		})
		if a.doc != nil {
			components.IconButton(c, lucide.Clock(), "Browse Versions…", components.IconButtonPlain).Size(28, 28).
				Disabled(a.doc.Path() == "").OnClick(a.openVersionBrowser)
		}
	})
}

// designTab is one open design's tab. Double-clicking it, or choosing Rename
// from its menu, renames the design's file.
func (a *editorApp) designTab(c *ui.Context, doc documentHandle) {
	p := appPalette(c)
	st := doc.State()
	// The active tab's frame holds its close button too.
	frame := ui.Row(c.Key(fmt.Sprintf("document-%p", doc))).AlignItems(ui.Center).Radius(6).Border(1, p.bg.Alpha(0))
	if doc == a.doc {
		frame.Background(p.raised).Border(1, p.border)
	}
	frame.Children(func() {
		variant := components.ButtonGhost
		label := st.Name
		if st.Edited {
			label += " •"
		}
		tab := components.Button(c, label, variant).FontSize(12).Height(26).Padding(4, 8).Tooltip(st.Path)
		startRename := func() {
			if st.Path == "" {
				// An unsaved draft is named by saving it.
				if err := doc.Rename(""); err != nil && !errors.Is(err, mygo.ErrCanceled) {
					reportError(err)
				}
				return
			}
			a.nav.renaming, a.nav.renameName, a.nav.focus = st.Path, st.Name, "rename"
		}
		if tab.Clicked() {
			doc.Select()
		}
		if tab.DoubleClicked() {
			startRename()
		}
		tab.ContextMenu(func(m *ui.Menu) {
			if m.Item("Rename…").Chosen() {
				startRename()
			}
			if m.Item("Close").Chosen() {
				doc.Close()
			}
		})
		renaming := st.Path != "" && a.nav.renaming == st.Path
		components.Popover(c, tab, &renaming, func(panel ui.Element) {
			panel.Width(280).Padding(8).Gap(6).Background(p.raised).Children(func() {
				components.Text(c, "Rename file").FontSize(11).TextColor(p.muted)
				input := ui.TextInput(c.Key("rename"), &a.nav.renameName).FillWidth().Label("File name").FocusBind(&a.nav.focus, "rename")
				if input.Submitted() {
					a.renameDesign(doc, a.nav.renameName)
					renaming = false
				}
			})
		})
		if !renaming && a.nav.renaming == st.Path {
			a.nav.renaming = ""
		}
		components.IconButton(c, lucide.X(), "Close "+st.Name, components.IconButtonCompact).OnClick(doc.Close)
	})
}

// renameDesign renames the design's file to name, keeping the .ble extension.
func (a *editorApp) renameDesign(doc documentHandle, name string) {
	name = strings.TrimSpace(name)
	if name == "" || name == doc.State().Name {
		return
	}
	if !strings.HasSuffix(name, ".ble") {
		name += ".ble"
	}
	if _, err := renameOpenDesign(doc, name); err != nil {
		reportError(err)
	}
}

// projectSwitcher is the chip that opens the project menu.
func (a *editorApp) projectSwitcher(c *ui.Context) {
	p := appPalette(c)
	name := "Document"
	if current := a.activeProject(); current != nil {
		name = current.Name
	}
	anchor := components.Button(c, "", components.ButtonGhost).Label("Switch project").Padding(5, 8)
	anchor.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			components.Icon(c, lucide.Folder()).Size(14, 14).TextColor(p.accent)
			components.Text(c, name).FontSize(12)
			components.Icon(c, lucide.ChevronDown()).Size(12, 12)
		})
	})
	anchor.OnClick(func() { a.nav.switcher = !a.nav.switcher })
	a.projectMenu(c, anchor)
}

// projectMenu is the panel of the registered projects, anchored to anchor.
func (a *editorApp) projectMenu(c *ui.Context, anchor ui.Element) {
	p := appPalette(c)
	components.Popover(c, anchor, &a.nav.switcher, func(panel ui.Element) {
		panel.Width(340).Padding(8, 0).Gap(8).Background(p.panel).Children(func() {
			components.Text(c, "SWITCH PROJECT").FontSize(12).TextColor(p.muted).Padding(0, 16)
			ui.Scroll(c).MaxHeight(300).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					for _, project := range a.nav.projects {
						components.Button(c.Key(project.Path), "", components.ButtonGhost).FillWidth().Height(44).Padding(8, 16).Radius(0).Justify(ui.Start).TextAlign(ui.Start).Label(project.Name).Children(func() {
							ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
								components.Icon(c, lucide.Folder()).Size(16, 16)
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									components.Text(c, project.Name).FontSize(12)
									components.Text(c, project.Path).FontSize(12).TextColor(p.muted).SingleLine()
								})
								if active := a.activeProject(); active != nil && active.Path == project.Path {
									components.Icon(c, lucide.Check()).Size(14, 14).TextColor(p.accent)
								}
							})
						}).OnClick(func() { a.showProjectDashboard(project.Path, false) })
					}
				})
			})
			ui.Column(c).Height(1).FillWidth().Background(p.border)
			components.Button(c, "All projects", components.ButtonGhost).FillWidth().Height(28).Padding(0, 16).Radius(0).FontSize(12).Justify(ui.Start).TextAlign(ui.Start).OnClick(func() { a.showProjectDashboard("", false) })
			components.Button(c, "Add project…", components.ButtonGhost).FillWidth().Height(28).Padding(0, 16).Radius(0).FontSize(12).Justify(ui.Start).TextAlign(ui.Start).OnClick(func() { a.showProjectDashboard("", true) })
		})
	})
}

func (a *editorApp) showProjectDashboard(path string, adding bool) {
	a.nav.switcher = false
	openDashboard()
	dash.documents = false
	if a.nav.projectsLoaded {
		dash.projects = append([]projects.Project(nil), a.nav.projects...)
	}
	dash.selectProject(-1)
	if path != "" {
		for i, p := range dash.projects {
			if p.Path == path {
				dash.selectProject(i)
				break
			}
		}
	}
	if adding {
		dash.beginAddProject()
	}
	dash.win.Invalidate()
}

func (a *editorApp) newNavigationDocument() {
	if a.nav.creating {
		return
	}
	p := a.activeProject()
	if p == nil {
		docs.New()
		return
	}
	a.nav.creating = true
	project := *p
	go func() {
		defer errreport.Recover()
		path, err := projects.CreateDesign(project)
		a.win.Update(func() {
			if a.nav.closed {
				return
			}
			a.nav.creating = false
			if err != nil {
				reportError(err)
				return
			}
			a.openNavigationDocument(path)
			a.refreshNavigation(a.doc.Path())
		})
	}()
}

func (a *editorApp) openNavigationDocument(path string) {
	if _, err := openProjectDesign(path); err != nil {
		reportError(err)
		return
	}
	a.refreshNavigation(a.doc.Path())
}

// openProjectDesign opens a project design in its editor window and returns
// the path its tool session is registered under.
func openProjectDesign(path string) (string, error) {
	doc, err := docs.Open(path)
	if err != nil {
		return "", err
	}
	addRecent(path)
	if err := projects.RememberDesign(path); err != nil {
		reportError(err)
	}
	return doc.Path(), nil
}

// openDesignAsTab opens a design for an agent's tool: it joins its project's
// tabs without taking the selection from the design being worked on, and an
// open design stays where it is.
func openDesignAsTab(path string) (string, error) {
	want := ble.CanonicalDocumentPath(path)
	for _, doc := range docs.Documents() {
		if ble.CanonicalDocumentPath(doc.Path()) == want {
			return doc.Path(), nil
		}
	}
	var shown *editorApp
	key, _ := tabKeyFor(path)
	if w := windowForProject(key); w != nil {
		shown = w.selected()
	}
	opened, err := openProjectDesign(path)
	if shown != nil {
		shown.doc.Select()
	}
	return opened, err
}

// closeProjectDesign closes a design's tab for good: its unsaved edits are
// dropped rather than kept as a recovery copy.
func closeProjectDesign(path string) {
	want := ble.CanonicalDocumentPath(path)
	for _, doc := range docs.Documents() {
		if ble.CanonicalDocumentPath(doc.Path()) != want {
			continue
		}
		doc.SetEdited(false)
		doc.Close()
	}
}

// renameProjectDesign renames a design's file through its editor window,
// opening the design first when it is closed. The window, its history and the
// project's last design follow the new path.
func renameProjectDesign(from, to string) (string, error) {
	doc, err := docs.Open(from)
	if err != nil {
		return "", err
	}
	return renameOpenDesign(doc, filepath.Base(to))
}

func renameOpenDesign(doc documentHandle, name string) (string, error) {
	from := doc.Path()
	if err := doc.Rename(name); err != nil {
		return "", err
	}
	if err := projects.RenameRememberedDesign(from, doc.Path()); err != nil {
		reportError(err)
	}
	return doc.Path(), nil
}

func (a *editorApp) projectNavigation(c *ui.Context) {
	p := appPalette(c)
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(2).AlignItems(ui.Center).Children(func() {
			fold, foldLabel := lucide.ChevronDown(), "Hide project designs"
			if a.nav.folded {
				fold, foldLabel = lucide.ChevronRight(), "Show project designs"
			}
			components.IconButton(c, fold, foldLabel, components.IconButtonCompact).OnClick(func() { a.nav.folded = !a.nav.folded })
			components.Text(c, "Project designs").FontSize(12).Grow(1)
			components.IconButton(c, lucide.Plus(), "New project design", components.IconButtonCompact).Disabled(a.nav.creating).OnClick(a.newNavigationDocument)
			components.IconButton(c, lucide.Ellipsis(), "Project actions", components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("New design system").Disabled(a.activeProject() == nil).Chosen() {
					if p := a.activeProject(); p != nil {
						a.systemDialog = newSystemDocumentDialog(*p)
					}
				}
				if m.Item("All projects").Chosen() {
					a.showProjectDashboard("", false)
				}
				if m.Item("Open document…").Chosen() {
					if err := openDesignDialog(a.win, a.activeProject()); err != nil {
						reportError(err)
					}
				}
			})
		})
		if a.nav.folded {
			return
		}
		if a.nav.err != nil {
			components.Text(c, a.nav.err.Error()).FontSize(11).TextColor(p.muted).Wrap()
		} else if a.activeProject() == nil {
			components.Text(c, "This document is outside a registered project.").FontSize(11).TextColor(p.muted).Wrap()
		} else if len(a.nav.designs) == 0 {
			components.Text(c, "No designs yet").FontSize(11).TextColor(p.muted)
		}
		designs := a.nav.designs
		if a.activeProject() == nil {
			designs = nil
		}
		linked, _ := a.linkedSystem()
		if len(designs) > 0 {
			ui.Scroll(c).MaxHeight(navListHeight(designs)).FillWidth().Children(func() {
				ui.Column(c).Gap(1).FillWidth().Children(func() {
					for _, system := range []bool{false, true} {
						if system && slices.ContainsFunc(designs, func(d projects.Design) bool { return d.System }) {
							components.Text(c, "Design systems").FontSize(11).TextColor(p.muted)
						}
						for _, design := range designs {
							if design.System != system {
								continue
							}
							variant := components.ButtonGhost
							if design.Path == a.nav.documentPath {
								variant = components.ButtonSecondary
							}
							components.Button(c.Key(design.Path), "", variant).FillWidth().Height(26).Padding(0, 8).TextAlign(ui.Start).Label(filepath.Base(design.Path)).Children(func() {
								ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
									components.Icon(c, lucide.FilePen()).Size(14, 14)
									components.Text(c, filepath.Base(design.Path)).FontSize(12).SingleLine().Grow(1)
									if design.System && linked != "" && ble.CanonicalDocumentPath(design.Path) == linked {
										components.Text(c, "Linked").FontSize(11).TextColor(p.accent)
									}
								})
							}).OnClick(func() { a.openNavigationDocument(design.Path) })
						}
					}
				})
			})
		}
	})
}

const (
	navRowHeight    = 27 // a 26pt design row plus the 1pt gap
	navHeaderHeight = 16 // the "Design systems" heading
	navMaxRows      = 8
)

// navListHeight is the height of the project designs list: all of it up to
// navMaxRows rows, always a whole number of rows so none is cut in half.
func navListHeight(designs []projects.Design) float32 {
	rows := min(len(designs), navMaxRows)
	h := float32(rows*navRowHeight - 1)
	if slices.ContainsFunc(designs, func(d projects.Design) bool { return d.System }) {
		h += navHeaderHeight
	}
	return h
}

// projectFolder is the folder the footer opens: the project's, else the open
// document's. It is empty for a document that is not saved.
func (a *editorApp) projectFolder() string {
	if current := a.activeProject(); current != nil {
		return current.Path
	}
	if a.doc != nil && a.doc.Path() != "" {
		return filepath.Dir(a.doc.Path())
	}
	return ""
}

func (a *editorApp) openProjectFolder() {
	if path := a.projectFolder(); path != "" {
		if err := mygo.Shell.OpenPath(path); err != nil {
			reportError(err)
		}
	}
}

func (a *editorApp) projectFooter(c *ui.Context) {
	p := appPalette(c)
	ui.Row(c).FillWidth().Height(42).Padding(8, 12).AlignItems(ui.Center).Border(1, p.border).BorderWidth(1, 0, 0, 0).Children(func() {
		label := "Open project folder"
		if a.activeProject() == nil {
			label = "Open document folder"
		}
		components.Button(c, label, components.ButtonGhost).FontSize(11).FillWidth().Justify(ui.Start).TextAlign(ui.Start).Disabled(a.projectFolder() == "").OnClick(a.openProjectFolder)
	})
}

func documentStateStatus(st mygo.DocumentState, p *projects.Project) string {
	state := "Saved"
	switch {
	case st.Conflict:
		state = "Conflict"
	case st.Deleted:
		state = "Missing"
	case st.Edited:
		state = "Edited"
	case st.Path == "":
		state = "Unsaved draft"
	case st.ReadOnly:
		state = "Read only"
	}
	path := st.Path
	if path == "" {
		return state
	}
	if p != nil {
		if rel, err := filepath.Rel(p.Path, path); err == nil {
			path = filepath.Join(filepath.Base(p.Path), rel)
		}
	}
	return state + " · " + filepath.ToSlash(path)
}

func (a *editorApp) documentStatus() string {
	if a.doc == nil {
		return "Unsaved draft"
	}
	st := a.doc.State()
	if st.Path == a.nav.path {
		st.Path = a.nav.documentPath
	}
	return documentStateStatus(st, a.activeProject())
}
