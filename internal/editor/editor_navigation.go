package editor

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"fmt"
	"path/filepath"
	"reflect"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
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
	go func() { //nolint:gocritic // runs for the window's life and posts each refresh itself
		defer errorreport.RecoverAndRepanicWithTags("editorApp.startNavigation", "editor")
		watched, watch := "", projects.NewWatch("")
		defer func() { watch.Close() }()
		path := ""
		var last *navSnapshot
		for {
			forced := false
			select {
			case <-n.stop:
				return
			case path = <-n.refresh:
				forced = true
			case <-watch.C:
				// On a timer, only the design the window shows needs to
				// read again; a hidden tab's own changes force their
				// refresh, and it catches up on the first tick after it
				// is shown again.
				if watch.Polling() && a.cv.sh.docs.ForWindow(a.win) != a.doc {
					continue
				}
			}
			registered, err := projects.Load()
			projectsLoaded := err == nil
			p := projects.ForDocument(registered, path)
			root := ""
			if p != nil {
				root = p.Path
			}
			// Watched before it is read, so nothing falls in between.
			if root != watched {
				watch.Close()
				watched, watch = root, projects.NewWatch(root)
			}
			var designs []projects.Design
			if err == nil && p != nil {
				designs, err = projects.DiscoverDesigns(*p)
			}
			resolvedPath := path
			documentPath := docpath.Canonical(path)
			if p != nil {
				if rel, err := filepath.Rel(docpath.Canonical(projects.DesignDir(p.Path)), documentPath); err == nil {
					documentPath = filepath.Join(projects.DesignDir(p.Path), rel)
				}
			}
			snap := &navSnapshot{registered, p, designs, err, resolvedPath, documentPath, projectsLoaded}
			// Signals from disk redraw only when discovery found something new.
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

// activeProject is the design's project, nil when it is in none or that is not
// known yet (see projectKnown).
func (a *editorApp) activeProject() *projects.Project {
	if a.doc != nil && a.projectKnown() {
		return a.nav.current
	}
	return nil
}

// projectKnown reports whether the navigation has looked up the project of the
// design at its current path. It does so in the background once the design
// opens or moves.
func (a *editorApp) projectKnown() bool {
	return a.doc == nil || a.doc.Path() == a.nav.path
}

func (a *editorApp) newNavigationDocument() {
	if a.activeProject() == nil {
		a.cv.sh.docs.New()
		return
	}
	a.newNavigationFile(projects.CreateDesignIn)
}

// newNavigationArt adds an art file to the open design's project and opens it.
func (a *editorApp) newNavigationArt() {
	a.newNavigationFile(func(p projects.Project, folder, name string) (string, error) {
		return projects.CreateArt(p, folder, name, "")
	})
}

func (a *editorApp) newNavigationFile(create func(p projects.Project, folder, name string) (string, error)) {
	p := a.activeProject()
	if a.nav.creating || p == nil {
		return
	}
	a.nav.creating = true
	project := *p
	inBackground(onWindow(a.win), "editorApp.newNavigationFile", func() func() {
		path, err := create(project, "", "Untitled")
		return func() {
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
		}
	})
}

func (a *editorApp) openNavigationDocument(path string) {
	if _, err := a.cv.sh.openProjectDesign(path); err != nil {
		reportError(err)
		return
	}
	a.refreshNavigation(a.doc.Path())
}

// openProjectDesign opens a project design in its editor window and returns
// the path its tool session is registered under.
func (sh *shell) openProjectDesign(path string) (string, error) {
	doc, err := sh.openHeld(path)
	if err != nil {
		return "", err
	}
	if err := projects.RememberDesign(path); err != nil {
		reportError(err)
	}
	return doc.Path(), nil
}

// OpenDesign opens a design without taking the selection from the design
// being worked on, or the window from Home or Settings, as an agent's tool
// does. An open design stays where it is.
func (sh *shell) OpenDesign(path string) (string, error) {
	want := docpath.Canonical(path)
	for _, doc := range sh.documents() {
		if docpath.Canonical(doc.Path()) == want {
			return doc.Path(), nil
		}
	}
	w := sh.window
	var shown *editorApp
	home, settings := false, false
	if w != nil {
		shown, home, settings = w.selected(), w.editor() == nil, w.settings
	}
	opened, err := sh.openProjectDesign(path)
	if shown != nil {
		shown.doc.Select()
	}
	if home {
		w.home, w.settings = true, settings
		w.retitle()
	}
	return opened, err
}

// CloseDesign closes a design for good: its unsaved edits are dropped rather
// than kept as a recovery copy.
func (sh *shell) CloseDesign(path string) {
	want := docpath.Canonical(path)
	for _, doc := range sh.documents() {
		if docpath.Canonical(doc.Path()) != want {
			continue
		}
		doc.SetEdited(false)
		doc.Close()
	}
}

// RenameDesign renames a design's file through its editor window, opening
// the design first when it is closed. The window, its history and the
// project's last design follow the new path.
func (sh *shell) RenameDesign(from, to string) (string, error) {
	doc, err := sh.docs.Open(from)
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

// projectFolder is the folder the Project tab opens: the project's, else the
// open document's. It is empty for a document that is not saved.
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
