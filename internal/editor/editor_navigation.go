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

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
	focus          string // desired focus, for the rename field
	deleteOpen     bool   // the delete confirmation is showing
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

// newTabMenu is the tab bar's + menu: a new design, the project's designs that
// are not open, and opening or importing from elsewhere.
func (a *editorApp) newTabMenu(m *ui.Menu, open []documentHandle) {
	if m.Item("New design").Shortcut(ui.Cmd, ui.KeyN).Chosen() {
		a.newNavigationDocument()
	}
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
		if m.Item(filepath.Base(design.Path)).Chosen() {
			a.openNavigationDocument(design.Path)
		}
	}
	if len(closed) > 0 {
		m.Separator()
	}
	if m.Item("Browse…").Shortcut(ui.Cmd, ui.KeyO).Chosen() {
		if err := openDesignDialog(a.win, a.activeProject()); err != nil {
			reportError(err)
		}
	}
	m.Submenu("Import…", a.importMenu)
}

// designTab is one open design's tab. Double-clicking it, or choosing Rename
// from its menu, renames the design's file.
func (a *editorApp) designTab(c *ui.Context, doc documentHandle) {
	p := appPalette(c)
	st := doc.State()
	// The active tab's fill holds its close button too.
	frame := ui.Row(c.Key(fmt.Sprintf("document-%p", doc))).Height(28).Gap(0).AlignItems(ui.Center).Radius(6).Padding(0, 4, 0, 0)
	color, weight := p.muted, 400
	if doc == a.doc {
		frame.Background(p.raised)
		color, weight = p.text, 500
	}
	frame.Children(func() {
		label := st.Name
		if st.Edited {
			label += " •"
		}
		tab := components.Button(c, label, components.ButtonGhost).FontSize(13).FontWeight(weight).TextColor(color).
			Height(28).Padding(0, 4, 0, 12).Background(ui.Color{}).Tooltip(st.Path)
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
			if m.Item("Delete…").Disabled(st.Path == "").Chosen() {
				a.nav.deleteOpen, a.nav.deleteDoc = true, doc
			}
			m.Separator()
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
		if doc == a.doc || frame.Hovered() {
			components.IconButton(c, lucide.X(), "Close "+st.Name, components.IconButtonCompact).Size(20, 20).TextColor(p.tertiary).OnClick(doc.Close)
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
func (a *editorApp) deleteDesignDialog(c *ui.Context) {
	if a.nav.deleteDoc == nil {
		return
	}
	p := appPalette(c)
	doc := a.nav.deleteDoc
	components.Dialog(c, &a.nav.deleteOpen, components.DialogOptions{Label: "Confirm design deletion"}, func(panel ui.Element) {
		panel.Width(440).Padding(28).Gap(16).Background(p.panel).Radius(12)
		components.Text(c, "Delete "+doc.State().Name+"?").Bold().FontSize(20).Wrap()
		components.Text(c, "This deletes the file from the project. A final version stays in its version history.").Wrap().TextColor(p.muted).FontSize(13)
		ui.Row(c).FillWidth().Justify(ui.End).Gap(10).Children(func() {
			components.Button(c, "Cancel", components.ButtonSecondary).OnClick(func() { a.nav.deleteOpen = false })
			components.Button(c, "Delete file", components.ButtonPrimary).OnClick(func() {
				a.nav.deleteOpen = false
				if err := a.deleteDesign(doc); err != nil {
					reportError(err)
				}
			})
		})
	})
	if !a.nav.deleteOpen {
		a.nav.deleteDoc = nil
	}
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
					openDashboard()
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
		switch {
		case a.nav.err != nil:
			components.Text(c, a.nav.err.Error()).FontSize(11).TextColor(p.muted).Wrap()
		case a.activeProject() == nil:
			components.Text(c, "This document is outside a registered project.").FontSize(11).TextColor(p.muted).Wrap()
		case len(a.nav.designs) == 0:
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
