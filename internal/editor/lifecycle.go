package editor

// lifecycle.go wires the pen document engine to mygo's document system:
// .pen files open in native editor windows with autosave, recovery,
// file watching and the standard File/Edit menus.

import (
	"bytes"
	"io"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"penpoc/internal/history"
	"penpoc/internal/pen"
)

var docs *mygo.Documents[*pen.Document]

func Run() error {
	loadPrefs()
	mygo.Theme.SetSource(mygo.ThemeSource(appPrefs.Appearance))
	migrateLegacyStore()

	docs = mygo.NewDocuments[*pen.Document](mygo.DocumentsOptions[*pen.Document]{
		Types: []mygo.DocumentType{
			{Name: "Pen Document", Extensions: []string{"pen"}},
		},
		New: func() *pen.Document { return pen.NewDocument() },
		Read: func(r io.Reader) (*pen.Document, error) {
			return pen.Parse(r, "")
		},
		Write: func(w io.Writer, d *pen.Document) error {
			return d.Write(w)
		},
		Snapshot: func(d *pen.Document) *pen.Document { return d.Clone() },
		// Equal makes undoing back to the saved text clear the dirty
		// state: serialized .pen output is deterministic.
		Equal: func(a, b *pen.Document) bool {
			var ba, bb bytes.Buffer
			if a != nil {
				_ = a.Write(&ba)
			}
			if b != nil {
				_ = b.Write(&bb)
			}
			return bytes.Equal(ba.Bytes(), bb.Bytes())
		},
		Window:   makeWindow,
		Autosave: mygo.AutosaveInPlace,
		// The dashboard is the launch surface, not an empty document.
		NoUntitled: true,
	})

	mygo.App.SetName("Penpoc")

	items := []*mygo.MenuItem{}
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleAppMenu})
	}
	items = append(items,
		&mygo.MenuItem{Role: mygo.RoleFileMenu},
		&mygo.MenuItem{Role: mygo.RoleEditMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleUndo}, {Role: mygo.RoleRedo},
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleCut}, {Role: mygo.RoleCopy}, {Role: mygo.RolePaste},
			{Role: mygo.RoleDelete}, {Role: mygo.RoleSelectAll},
			{Type: mygo.MenuItemSeparator},
			{Label: "Copy as PNG", Accelerator: "CmdOrCtrl+Shift+C",
				Click: func(_ *mygo.MenuItem, w *mygo.Window) { commandFromMenu(w, (*session).copyAsPNG) }},
			{Label: "Copy as HTML", Accelerator: "CmdOrCtrl+Alt+C",
				Click: func(_ *mygo.MenuItem, w *mygo.Window) { commandFromMenu(w, (*session).copyAsHTML) }},
			{Label: "Copy as React", Accelerator: "Alt+R",
				Click: func(_ *mygo.MenuItem, w *mygo.Window) {
					commandFromMenu(w, func(s *session) { s.copyAsReact(htmlReact) })
				}},
			{Label: "Copy as Tailwind React", Accelerator: "Alt+T",
				Click: func(_ *mygo.MenuItem, w *mygo.Window) {
					commandFromMenu(w, func(s *session) { s.copyAsReact(htmlReactTailwind) })
				}},
			{Type: mygo.MenuItemSeparator},
			{Label: "Union", Click: shapeCommand("union")},
			{Label: "Subtract", Click: shapeCommand("subtract")},
			{Label: "Intersect", Click: shapeCommand("intersect")},
			{Label: "Exclude", Click: shapeCommand("exclude")},
			{Label: "Outline Stroke",
				Click: func(_ *mygo.MenuItem, w *mygo.Window) { commandFromMenu(w, (*session).outlineSelection) }},
		}},
		&mygo.MenuItem{Label: "Window", Submenu: []*mygo.MenuItem{
			{Label: "Dashboard", Accelerator: "CmdOrCtrl+Shift+D",
				Click: func(*mygo.MenuItem, *mygo.Window) { openDashboard() }},
			{Label: "Settings…", Accelerator: "CmdOrCtrl+,",
				Click: func(*mygo.MenuItem, *mygo.Window) { openSettings() }},
			{Label: "Browser", Accelerator: "CmdOrCtrl+Shift+B",
				Click: func(_ *mygo.MenuItem, w *mygo.Window) {
					if app := editorApps[w]; app != nil {
						app.toggleBrowser()
						w.Invalidate()
					}
				}},
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleMinimize}, {Role: mygo.RoleZoom}, {Role: mygo.RoleClose},
		}},
	)
	mygo.App.SetMenu(mygo.NewMenu(items))

	// MCP-02: the tool bus serves every open document's session on the
	// app socket, filePath-keyed like the reference pencil-<app>.sock.
	appTools.dispatch = mygo.RunOnMain
	appTools.recordVersion = func(path string, data []byte, reason history.Reason) { recordVersion(path, data, reason) }
	appTools.openDesign = openDesignAsTab
	appTools.renameDesign = renameProjectDesign
	appTools.activeProject = focusedProject
	appTools.closeDesign = closeProjectDesign
	appTools.askExternal = askInDialog
	serveToolSocket(appTools, appSocketPath())

	mygo.App.WhenReady(openDashboard)
	return mygo.App.Run()
}

// commandFromMenu runs a command on the focused editor window's session.
func commandFromMenu(w *mygo.Window, command func(*session)) {
	if app := editorApps[w]; app != nil {
		command(app.sess)
		w.Invalidate()
	}
}

// shapeCommand is the menu action that combines the selected shapes.
func shapeCommand(op string) func(*mygo.MenuItem, *mygo.Window) {
	return func(_ *mygo.MenuItem, w *mygo.Window) {
		commandFromMenu(w, func(s *session) { s.combineSelection(op) })
	}
}

// editorApps maps each editor window to its app, for menu commands that
// arrive with only the focused window. Main thread only.
var editorApps = map[*mygo.Window]*editorApp{}

// releaseCanvasMeasurer drops the painter a closed window left installed as
// the text measurer: it keeps the window's views, and so its document,
// reachable. Windows install their own painter every time they paint.
func releaseCanvasMeasurer() {
	if _, ok := pen.TextMeasure.(canvasMeasurer); ok {
		pen.TextMeasure = nil
	}
}

// appTools routes MCP tool calls to open document sessions.
var appTools = &toolHost{sessions: map[string]*session{}}

// makeWindow builds the editor window for one document.
func makeWindow(doc *mygo.Document[*pen.Document]) *mygo.Window {
	app := &editorApp{doc: doc, tabKey: tabKeyFor(doc.Path())}
	peers := app.tabPeers()
	if len(peers) > 0 {
		app.sharedPanel = peers[0].panel()
	}
	app.sess = openSession(doc)
	app.sess.browser = app
	registeredPath := doc.Path()
	appTools.registerSession("", registeredPath, app.sess)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     "Penpoc",
		Hidden:    len(peers) > 0, // joins the project's window as a tab
		Width:     1440,
		Height:    900,
		MinWidth:  960,
		MinHeight: 620,
		Content: ui.View(func(c *ui.Context) {
			app.view(c)
		}),
	})
	app.win = w
	editorApps[w] = app
	app.sess.invalidateFn = w.Invalidate
	app.sess.runOnMain = w.Update
	app.sess.loadMissingFonts()
	app.startNavigation()
	if app.sharedPanel == nil {
		app.refreshAgentProviders()
	}
	off := doc.OnStateChange(func(st mygo.DocumentState) {
		if registeredPath != st.Path {
			appTools.registerSession(registeredPath, st.Path, app.sess)
			registeredPath = st.Path
		}
	})
	stopVersions := trackVersions(doc)
	w.OnClosed(func() {
		delete(editorApps, w)
		releaseCanvasMeasurer()
		off()
		stopVersions()
		app.nav.close()
		app.cancelAgent()
		appTools.unregisterSession(registeredPath, app.sess)
		app.tabClosed()
	})
	// A tab brought forward by other means, as opening its design again does,
	// takes the place of the one shown.
	w.OnFocus(app.tabFocused)
	// FILE-01: drop .pen files on an editor window to open them (an
	// already-open file is focused, not opened twice).
	w.OnFileDrop(func(e *mygo.FileDropEvent) {
		for _, p := range e.Paths {
			ext := strings.ToLower(filepath.Ext(p))
			switch ext {
			case ".json", ".tokens":
				app.readTokenImport(p)
			case ".pen":
				if _, err := docs.Open(p); err != nil {
					reportError(err)
				} else {
					addRecent(p)
				}
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
				if app.sess != nil {
					app.sess.importPath(p)
				}
			}
		}
	})
	if len(peers) > 0 && !backgroundTabs {
		app.selectTab()
	}
	return w
}

func itoa(v int) string { return strconv.Itoa(v) }
