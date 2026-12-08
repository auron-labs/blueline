package editor

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
	renaming       string // path of the open design whose file is being renamed
	renameName     string
	deleteOpen     bool // the delete confirmation is showing
	deleteDoc      documentHandle
	folded         bool // the sidebar's designs list is hidden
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
		defer errorreport.RecoverAndRepanicWithTags("editorApp.startNavigation", "editor")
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
				// Only the design the window shows needs to watch for
				// changes on disk; a hidden tab's own changes force their
				// refresh, and it catches up on the first tick after it
				// is shown again.
				if docs.ForWindow(a.win) != a.doc {
					continue
				}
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
			update(a.win, func() {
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

// newTabMenu is the tab bar's + menu: a new design, the project's designs that
// are not open, and opening or importing from elsewhere.
func (a *editorApp) newTabMenu(m *ui.Menu, open []documentHandle) {
	m.Item("New design").Shortcut(ui.Cmd, ui.KeyN).OnClick(act(a.newNavigationDocument))
	m.Separator()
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
		m.Item("Open existing").Disabled(true)
	}
	for _, design := range closed {
		m.Item(filepath.Base(design.Path)).OnClick(act(func() {
			a.openNavigationDocument(design.Path)
		}))
	}
	if len(closed) > 0 {
		m.Separator()
	}
	m.Item("Browse…").Shortcut(ui.Cmd, ui.KeyO).OnClick(act(func() {
		if err := openDesignDialog(a.win, a.activeProject()); err != nil {
			reportError(err)
		}
	}))
	m.Submenu("Import…", a.importMenu)
}

// tabStripKey changes when a tab is added, removed, renamed or edited, or
// when the active tab changes: the tab strip is made again then.
func (a *editorApp) tabStripKey() string {
	var key strings.Builder
	for _, doc := range a.tabDocuments() {
		st := doc.State()
		fmt.Fprintf(&key, "%p|%s|%s|%t|%t;", doc, st.Path, st.Name, st.Edited, doc == a.doc)
	}
	return key.String()
}

// designTab is one open design's tab. Double-clicking it, or choosing Rename
// from its menu, renames the design's file.
func (a *editorApp) designTab(doc documentHandle) {
	p := appPalette()
	st := doc.State()
	active := doc == a.doc
	// The active tab's fill holds its close button too.
	frame := ui.Row().Key(fmt.Sprintf("document-%p", doc)).Group().Style(s.Height(28), s.Gap(0), s.Align(s.Center), s.Radius(6), s.Padding(0, 4, 0, 0))
	color, weight := p.muted, 400
	if active {
		frame.Style(s.Background(p.raised))
		color, weight = p.text, 500
	}
	frame.Children(func() {
		label := st.Name
		if st.Edited {
			label += " •"
		}
		tab := components.Button(label, components.ButtonGhost).Style(s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(color), s.Height(28), s.Padding(0, 4, 0, 12), s.Background(s.Transparent)).Tooltip(st.Path)
		startRename := func() {
			if st.Path == "" {
				// An unsaved draft is named by saving it.
				if err := doc.Rename(""); err != nil && !errors.Is(err, mygo.ErrCanceled) {
					reportError(err)
				}
				return
			}
			a.nav.renaming, a.nav.renameName = st.Path, st.Name
			changed()
		}
		tab.OnClick(doc.Select)
		tab.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
				startRename()
			}
		})
		tab.ContextMenu(func(m *ui.Menu) {
			m.Item("Rename…").OnClick(act(startRename))
			m.Item("Delete…").Disabled(st.Path == "").OnClick(act(func() {
				a.nav.deleteOpen, a.nav.deleteDoc = true, doc
			}))
			m.Separator()
			m.Item("Close").OnClick(act(doc.Close))
		})
		renaming := bound(func() bool { return st.Path != "" && a.nav.renaming == st.Path }, func(open bool) {
			if !open && a.nav.renaming == st.Path {
				a.nav.renaming = ""
			}
		})
		components.Popover(tab, renaming, func(panel ui.Element) {
			observeChanges(panel)
			panel.Style(s.Width(280), s.Padding(8), s.Gap(6), s.Background(p.raised)).Children(func() {
				components.Text("Rename file").Style(s.FontSize(11), s.TextColor(p.muted))
				text := bound(func() string { return a.nav.renameName }, func(v string) { a.nav.renameName = v })
				ui.TextInput(text).OnSubmit(func() {
					a.renameDesign(doc, a.nav.renameName)
					renaming.Set(false)
				}).Key("rename").Style(s.Width(s.Fill)).Label("File name").AutoFocus()
			})
		})
		closeButton := components.IconButton(lucide.X(), "Close "+st.Name, components.IconButtonCompact).Style(s.Width(20), s.Height(20), s.TextColor(p.tertiary)).OnClick(doc.Close)
		if !active {
			closeButton.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)))
		}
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

// deleteDesignDialog confirms deleting the file of the design whose tab asked.
func (a *editorApp) deleteDesignDialog() {
	p := appPalette()
	open := bound(func() bool { return a.nav.deleteOpen }, func(v bool) {
		a.nav.deleteOpen = v
		if !v {
			a.nav.deleteDoc = nil
		}
	})
	components.Dialog(open, components.DialogOptions{Label: "Confirm design deletion"}, func(panel ui.Element) {
		observeChanges(panel)
		doc := a.nav.deleteDoc
		if doc == nil {
			return
		}
		panel.Style(s.Width(440), s.Padding(28), s.Gap(16), s.Background(p.panel), s.Radius(12))
		panel.Children(func() {
			components.Text("Delete "+doc.State().Name+"?").Style(s.FontWeight(s.Bold), s.FontSize(20))
			components.Text("This deletes the file from the project. A final version stays in its version history.").Style(s.TextColor(p.muted), s.FontSize(13))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(10)).Children(func() {
				components.Button("Cancel", components.ButtonSecondary).OnClick(func() { open.Set(false) })
				components.Button("Delete file", components.ButtonPrimary).OnClick(func() {
					open.Set(false)
					if err := a.deleteDesign(doc); err != nil {
						reportError(err)
					}
				})
			})
		})
	})
}

// deleteDesign deletes a design's file as the agent's delete_design tool
// does: a final version, including unsaved edits, stays in its history, and
// its tab closes without keeping a recovery copy.
func (a *editorApp) deleteDesign(doc documentHandle) error {
	path := doc.Path()
	var data []byte
	var err error
	if open := a.tabApp(doc); open != nil {
		data, err = open.cv.Doc.Bytes()
	} else {
		data, err = os.ReadFile(path) //nolint:gosec // G304: reads a design the navigation entry names
	}
	if err != nil {
		return fmt.Errorf("keep a final version of %s: %w", filepath.Base(path), err)
	}
	recordVersion(path, data, history.BeforeDelete)
	closeProjectDesign(path)
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("delete file: %w", err)
	}
	return nil
}

// tabApp is the editor of doc's tab, nil when the tab strip has none.
func (a *editorApp) tabApp(doc documentHandle) *editorApp {
	if a.space != nil {
		for _, app := range a.space.tabs {
			if app.doc == doc {
				return app
			}
		}
	}
	if a.doc == doc && a.cv != nil {
		return a
	}
	return nil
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
		defer errorreport.RecoverAndRepanicWithTags("editorApp.newNavigationDocument", "editor")
		path, err := projects.CreateDesign(project)
		update(a.win, func() {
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
	key, _ := tabKeyFor(path)
	if err := holdProject(key); err != nil {
		return "", err
	}
	doc, err := docs.Open(path)
	if err != nil {
		if err = offerRepair(path, err); err == nil {
			doc, err = docs.Open(path)
		}
		if err != nil {
			letGoOfProject(key)
			return "", fmt.Errorf("open design %s: %w", path, err)
		}
	}
	if err := projects.RememberDesign(path); err != nil {
		reportError(err)
	}
	return doc.Path(), nil
}

// openDesignAsTab opens a design for an agent's tool: it joins its project's
// tabs without taking the selection from the design being worked on, or the
// window from Home, and an open design stays where it is.
func openDesignAsTab(path string) (string, error) {
	want := ble.CanonicalDocumentPath(path)
	for _, doc := range docs.Documents() {
		if ble.CanonicalDocumentPath(doc.Path()) == want {
			return doc.Path(), nil
		}
	}
	w := appWindow
	var shown *editorApp
	home := false
	if w != nil {
		shown, home = w.selected(), w.editor() == nil
	}
	opened, err := openProjectDesign(path)
	if shown != nil {
		shown.doc.Select()
	}
	if home {
		w.home = true
		w.retitle()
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
		return "", fmt.Errorf("open design %s: %w", from, err)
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

// projectNavigation keeps the column, with its menu and list scroll, until
// what it shows changes.
func (a *editorApp) projectNavigation() {
	ui.DynamicOn(live(a.navigationKey), func(string) { a.navigationColumn() })
}

func (a *editorApp) navigationKey() string {
	linked, _ := a.linkedSystem()
	var key strings.Builder
	fmt.Fprint(&key, a.nav.folded, a.nav.creating, a.nav.err, a.activeProject() != nil, a.nav.documentPath, linked)
	for _, d := range a.nav.designs {
		fmt.Fprint(&key, "|", d.Path, d.System)
	}
	return key.String()
}

func (a *editorApp) navigationColumn() {
	p := appPalette()
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(2), s.Align(s.Center)).Children(func() {
			fold, foldLabel := lucide.ChevronDown(), "Hide project designs"
			if a.nav.folded {
				fold, foldLabel = lucide.ChevronRight(), "Show project designs"
			}
			components.IconButton(fold, foldLabel, components.IconButtonCompact).OnClick(func() { a.nav.folded = !a.nav.folded })
			components.Text("Project designs").Style(s.FontSize(12), s.Grow(1))
			components.IconButton(lucide.Plus(), "New project design", components.IconButtonCompact).Disabled(a.nav.creating).OnClick(a.newNavigationDocument)
			components.IconButton(lucide.Ellipsis(), "Project actions", components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
				m.Item("New design system").Disabled(a.activeProject() == nil).OnClick(act(func() {
					if p := a.activeProject(); p != nil {
						a.systemDialog = newSystemDocumentDialog(*p)
					}
				}))
				m.Item("All projects").OnClick(act(openDashboard))
				m.Item("Open document…").OnClick(act(func() {
					if err := openDesignDialog(a.win, a.activeProject()); err != nil {
						reportError(err)
					}
				}))
			})
		})
		if a.nav.folded {
			return
		}
		switch {
		case a.nav.err != nil:
			components.Text(a.nav.err.Error()).Style(s.FontSize(11), s.TextColor(p.muted))
		case a.activeProject() == nil:
			components.Text("This document is outside a registered project.").Style(s.FontSize(11), s.TextColor(p.muted))
		case len(a.nav.designs) == 0:
			components.Text("No designs yet").Style(s.FontSize(11), s.TextColor(p.muted))
		}
		designs := a.nav.designs
		if a.activeProject() == nil {
			designs = nil
		}
		linked, _ := a.linkedSystem()
		if len(designs) > 0 {
			ui.ScrollView().Style(s.MaxHeight(navListHeight(designs)), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Gap(1), s.Width(s.Fill)).Children(func() {
					for _, system := range []bool{false, true} {
						if system && slices.ContainsFunc(designs, func(d projects.Design) bool { return d.System }) {
							components.Text("Design systems").Style(s.FontSize(11), s.TextColor(p.muted))
						}
						for _, design := range designs {
							if design.System != system {
								continue
							}
							variant := components.ButtonGhost
							if design.Path == a.nav.documentPath {
								variant = components.ButtonSecondary
							}
							components.Button("", variant).Key(design.Path).Style(s.Width(s.Fill), s.Height(26), s.Padding(0, 8), s.TextAlign(s.Start)).Label(filepath.Base(design.Path)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
									components.Icon(lucide.FilePen()).Style(s.Width(14), s.Height(14))
									components.Text(filepath.Base(design.Path)).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1))
									if design.System && linked != "" && ble.CanonicalDocumentPath(design.Path) == linked {
										components.Text("Linked").Style(s.FontSize(11), s.TextColor(p.accent))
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

func (a *editorApp) projectFooter() {
	p := appPalette()
	ui.Row().Style(s.Width(s.Fill), s.Height(42), s.Padding(8, 12), s.Align(s.Center), s.BorderWidth(1), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.border)).Children(func() {
		label := "Open project folder"
		if a.activeProject() == nil {
			label = "Open document folder"
		}
		components.Button(label, components.ButtonGhost).Style(s.FontSize(11), s.Width(s.Fill), s.Justify(s.Start), s.TextAlign(s.Start)).Disabled(a.projectFolder() == "").OnClick(a.openProjectFolder)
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
