package editor

// An editor window holds the open designs of one or more projects. mygo shows
// the documents of a window one at a time, so the window draws the editor of
// the design it shows; the tab strip lists that project's open designs, and
// the project rail lists the window's projects. A design outside every
// project has a window of its own, without a rail.

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"blueline/internal/ble"
	"blueline/internal/projects"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// workspace is the open designs of one project in an editor window, or of one
// design outside every project.
type workspace struct {
	window *editorWindow
	key    string // the project's folder; "" for a design outside every project
	name   string // the project's name
	// tabs are the editors of the open designs, in the order they opened.
	tabs []*editorApp
	// last is the design the workspace shows when the person returns to it.
	last documentHandle
	// agent is shared by the tabs, so a running turn and the conversation
	// follow the person between them.
	agent agentPanel
}

// editorWindow is one native window and its workspaces, in the order the
// projects opened. The workspace of the design the window shows is the active
// one.
type editorWindow struct {
	win    *mygo.Window
	spaces []*workspace
	// shown is the design the window shows.
	shown func() documentHandle
	// cardKey is the project whose rail hover card is open.
	cardKey string
}

// editorWindows are the open editor windows. Main thread only.
var editorWindows = map[*mygo.Window]*editorWindow{}

// tabKeyFor names the workspace a design opens in: its project's folder and
// name, or "" for a design outside every project, which has a window of its
// own.
func tabKeyFor(path string) (key, name string) {
	registered, err := projects.Load()
	if err != nil {
		return "", ""
	}
	if project := projects.ForDocument(registered, path); project != nil {
		return ble.CanonicalDocumentPath(project.Path), project.Name
	}
	return "", ""
}

// windowForProject returns the window that opens the project at key: the one
// that has it, else a window with a rail, else nil.
func windowForProject(key string) *editorWindow {
	if key == "" {
		return nil
	}
	var railed *editorWindow
	for _, w := range editorWindows {
		if w.space(key) != nil {
			return w
		}
		if w.hasRail() {
			railed = w
		}
	}
	return railed
}

func newEditorWindow() *editorWindow {
	w := &editorWindow{}
	w.shown = func() documentHandle {
		if doc := docs.ForWindow(w.win); doc != nil {
			return doc
		}
		return nil
	}
	w.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Blueline",
		Width:     1440,
		Height:    900,
		MinWidth:  960,
		MinHeight: 620,
		Content:   ui.View(w.view),
	})
	editorWindows[w.win] = w
	w.win.OnClosed(func() {
		delete(editorWindows, w.win)
		for _, s := range w.spaces {
			s.agent.stop()
		}
	})
	// drop .ble files on an editor window to open them, or .pen files to
	// import them into its project (an already-open file is focused, not
	// opened twice).
	w.win.OnFileDrop(func(e *mygo.FileDropEvent) {
		app := w.selected()
		if app == nil {
			return
		}
		for _, p := range e.Paths {
			switch strings.ToLower(filepath.Ext(p)) {
			case ".json", ".tokens":
				app.readTokenImport(p)
			case ".ble", ".pen":
				if err := openDesignFile(app.activeProject(), p); err != nil {
					reportError(err)
				}
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
				app.cv.ImportPath(p)
			}
		}
	})
	return w
}

func (w *editorWindow) view(c *ui.Context) {
	if app := w.selected(); app != nil {
		app.view(c)
	}
}

// hasRail reports whether the window lists its projects: a window of a
// design outside every project does not.
func (w *editorWindow) hasRail() bool {
	return len(w.spaces) > 0 && w.spaces[0].key != ""
}

// space returns the workspace of the project at key, or nil.
func (w *editorWindow) space(key string) *workspace {
	for _, s := range w.spaces {
		if s.key == key {
			return s
		}
	}
	return nil
}

// openSpace returns the workspace of the project at key, adding it to the
// rail when the window has none for it. A design outside every project always
// gets a workspace of its own.
func (w *editorWindow) openSpace(key, name string) *workspace {
	if key != "" {
		if s := w.space(key); s != nil {
			return s
		}
	}
	s := &workspace{window: w, key: key, name: name}
	w.spaces = append(w.spaces, s)
	return s
}

// selected is the editor of the design the window shows, nil before its
// first design is in it.
func (w *editorWindow) selected() *editorApp {
	doc := w.shown()
	for _, s := range w.spaces {
		for _, app := range s.tabs {
			if app.doc == doc {
				return app
			}
		}
	}
	return nil
}

// active is the workspace of the design the window shows.
func (w *editorWindow) active() *workspace {
	if app := w.selected(); app != nil {
		return app.space
	}
	return nil
}

// switchTo shows the design s last showed.
func (w *editorWindow) switchTo(s *workspace) {
	if s.last != nil {
		s.last.Select()
	}
}

// switchToIndex shows the project at position i of the rail, counting from 0.
func (w *editorWindow) switchToIndex(i int) {
	if i >= 0 && i < len(w.spaces) {
		w.switchTo(w.spaces[i])
	}
}

// retitle names the window after the project and design it shows.
func (w *editorWindow) retitle() {
	if app := w.selected(); app != nil && w.hasRail() {
		w.win.SetTitle(app.space.name + " — " + app.doc.State().Name)
	}
}

// remove drops the editor of a closed design and returns the neighbour that
// takes its place in the tab strip, nil when it was the project's last
// design. The project leaves the rail then, and its agent stops.
func (s *workspace) remove(app *editorApp) *editorApp {
	i := slices.Index(s.tabs, app)
	if i < 0 {
		return nil
	}
	s.tabs = slices.Delete(s.tabs, i, i+1)
	if len(s.tabs) > 0 {
		return s.tabs[min(i, len(s.tabs)-1)]
	}
	s.agent.stop()
	s.window.spaces = slices.DeleteFunc(s.window.spaces, func(other *workspace) bool { return other == s })
	return nil
}

// allEditors are the editors of every open design.
func allEditors() []*editorApp {
	var all []*editorApp
	for _, w := range editorWindows {
		for _, s := range w.spaces {
			all = append(all, s.tabs...)
		}
	}
	return all
}

// editorFor returns the editor of the design w shows, or nil when w is not an
// editor window.
func editorFor(w *mygo.Window) *editorApp {
	if ew := editorWindows[w]; ew != nil {
		return ew.selected()
	}
	return nil
}

// panel is the agent panel the editor shows: its project's, shared by the
// tabs.
func (a *editorApp) panel() *agentPanel {
	if a.space != nil {
		return &a.space.agent
	}
	return &a.agent
}

// tabDocuments are the designs the tab strip lists: the project's open
// designs in tab order, or just this editor's own.
func (a *editorApp) tabDocuments() []documentHandle {
	if a.space == nil {
		if a.doc == nil {
			return nil
		}
		return []documentHandle{a.doc}
	}
	open := make([]documentHandle, len(a.space.tabs))
	for i, app := range a.space.tabs {
		open[i] = app.doc
	}
	return open
}

// focusProject brings forward the open project at key, showing the design it
// last showed, and reports whether it was open.
func focusProject(key string) bool {
	w := windowForProject(key)
	if w == nil {
		return false
	}
	s := w.space(key)
	if s == nil {
		return false
	}
	w.switchTo(s)
	w.win.Show()
	w.win.Focus()
	return true
}

// switchToProjectNumber shows the project at position n of the focused
// window's rail, counting from 1.
func switchToProjectNumber(n int) {
	if w := editorWindows[mygo.FocusedWindow()]; w != nil && w.hasRail() {
		w.switchToIndex(n - 1)
	}
}

// monogram is the two letters on a project's tile: the initials of its first
// two words, else its first two letters.
func monogram(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	var letters []rune
	switch {
	case len(words) >= 2:
		letters = []rune{[]rune(words[0])[0], []rune(words[1])[0]}
	case len(words) == 1:
		letters = []rune(words[0])
		letters = letters[:min(len(letters), 2)]
	}
	return strings.ToUpper(string(letters))
}
