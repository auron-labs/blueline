package editor

// The designs of a project open as tabs of one window. mygo shows the
// documents of a window one at a time; the window draws the editor of the
// design it shows, and the tab strip lists the project's other open designs.

import (
	"path/filepath"
	"slices"
	"strings"

	"blueline/internal/ble"
	"blueline/internal/projects"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// projectWindow is the window of a project's open designs, or of one design
// outside every project.
type projectWindow struct {
	win *mygo.Window
	key string // the project's folder; "" for a design outside every project
	// tabs are the editors of the open designs, in the order they opened.
	tabs []*editorApp
	// agent is shared by the tabs, so a running turn and the conversation
	// follow the person between them.
	agent agentPanel
}

// editorWindows are the open editor windows. Main thread only.
var editorWindows = map[*mygo.Window]*projectWindow{}

// tabKeyFor names the window a design opens in: its project's folder, or ""
// for a design outside every project, which has a window of its own.
func tabKeyFor(path string) string {
	registered, err := projects.Load()
	if err != nil {
		return ""
	}
	if project := projects.ForDocument(registered, path); project != nil {
		return ble.CanonicalDocumentPath(project.Path)
	}
	return ""
}

// projectWindowFor returns the open window of the project at key, or nil.
func projectWindowFor(key string) *projectWindow {
	if key == "" {
		return nil
	}
	for _, pw := range editorWindows {
		if pw.key == key {
			return pw
		}
	}
	return nil
}

func newProjectWindow(key string) *projectWindow {
	pw := &projectWindow{key: key}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     "Blueline",
		Width:     1440,
		Height:    900,
		MinWidth:  960,
		MinHeight: 620,
		Content:   ui.View(pw.view),
	})
	pw.win = w
	editorWindows[w] = pw
	w.OnClosed(func() {
		delete(editorWindows, w)
		pw.agent.stop()
	})
	// drop .ble files on an editor window to open them, or .pen files to
	// import them into its project (an already-open file is focused, not
	// opened twice).
	w.OnFileDrop(func(e *mygo.FileDropEvent) {
		app := pw.selected()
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
	return pw
}

func (pw *projectWindow) view(c *ui.Context) {
	if app := pw.selected(); app != nil {
		app.view(c)
	}
}

// selected is the editor of the design the window shows, nil before its
// first design is in it.
func (pw *projectWindow) selected() *editorApp {
	doc := docs.ForWindow(pw.win)
	for _, app := range pw.tabs {
		if app.doc == doc {
			return app
		}
	}
	return nil
}

func (pw *projectWindow) remove(app *editorApp) {
	pw.tabs = slices.DeleteFunc(pw.tabs, func(other *editorApp) bool { return other == app })
}

// editorFor returns the editor of the design w shows, or nil when w is not an
// editor window.
func editorFor(w *mygo.Window) *editorApp {
	if pw := editorWindows[w]; pw != nil {
		return pw.selected()
	}
	return nil
}

// panel is the agent panel the editor shows: its window's, shared by the tabs.
func (a *editorApp) panel() *agentPanel {
	if a.window != nil {
		return &a.window.agent
	}
	return &a.agent
}

// tabDocuments are the designs the tab strip lists: the window's open
// designs in tab order, or just this editor's own.
func (a *editorApp) tabDocuments() []documentHandle {
	if a.window == nil {
		if a.doc == nil {
			return nil
		}
		return []documentHandle{a.doc}
	}
	open := make([]documentHandle, len(a.window.tabs))
	for i, app := range a.window.tabs {
		open[i] = app.doc
	}
	return open
}

// focusProject brings forward the open window of the project at key, and
// reports whether there was one.
func focusProject(key string) bool {
	pw := projectWindowFor(key)
	if pw == nil {
		return false
	}
	pw.win.Show()
	pw.win.Focus()
	return true
}
