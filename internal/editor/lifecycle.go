package editor

// lifecycle.go wires the pen document engine to mygo's document system:
// .mqt files open in native editor windows with autosave, recovery,
// file watching and the standard File/Edit menus.

import (
	"bytes"
	"io"
	"maquette/internal/agent"
	"maquette/internal/errreport"
	"maquette/internal/history"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"maquette/internal/tools"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var docs *mygo.Documents[*mqt.Document]

func sealedSnapshot(d *mqt.Document) *mqt.Document {
	if _, err := d.SealComponentLibrary(); err != nil {
		errreport.Capture(err)
	}
	return d.Clone()
}

// docs is built before Run, which the document service allows; makeWindow
// refers to docs, so a variable initializer would be an initialization cycle.
func init() {
	docs = mygo.NewDocuments[*mqt.Document](mygo.DocumentsOptions[*mqt.Document]{
		Types: []mygo.DocumentType{
			{Name: "Maquette Design", Extensions: []string{"mqt"}},
		},
		New: func() *mqt.Document { return mqt.NewDocument() },
		Read: func(r io.Reader) (*mqt.Document, error) {
			return mqt.Parse(r, "")
		},
		Write: func(w io.Writer, d *mqt.Document) error {
			return d.Write(w)
		},
		// A component library records its revision and hash as it is written,
		// and only when its content changed; the live document keeps them too.
		Snapshot: sealedSnapshot,
		// Equal makes undoing back to the saved text clear the dirty
		// state: serialized .mqt output is deterministic.
		Equal: func(a, b *mqt.Document) bool {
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
}

func Run() error {
	loadPrefs()
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		tools.SetResourceDir(dir)
	}
	mygo.Theme.SetSource(mygo.ThemeSource(appPrefs.Appearance))

	mygo.App.SetName("Maquette")

	items := []*mygo.MenuItem{}
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleAppMenu})
	}
	items = append(items,
		&mygo.MenuItem{Role: mygo.RoleFileMenu},
		&mygo.MenuItem{Role: mygo.RoleEditMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleUndo},
			{Role: mygo.RoleRedo},
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleCut},
			{Role: mygo.RoleCopy},
			{Role: mygo.RolePaste},
			{Role: mygo.RoleDelete},
			{Role: mygo.RoleSelectAll},
			{Type: mygo.MenuItemSeparator},
			menuItem("copyAsPNG"), menuItem("copyAsHTML"), menuItem("copyAsReact"), menuItem("copyAsTailwindReact"),
			{Type: mygo.MenuItemSeparator},
			menuItem("union"), menuItem("subtract"), menuItem("intersect"), menuItem("exclude"),
			menuItem("outlineStroke"),
			{Type: mygo.MenuItemSeparator},
			captureMenuItem(),
		}},
		&mygo.MenuItem{Label: "Window", Submenu: []*mygo.MenuItem{
			menuItem("dashboard"), menuItem("settings"), menuItem("browser"),
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleMinimize},
			{Role: mygo.RoleZoom},
			{Role: mygo.RoleClose},
		}},
	)
	mygo.App.SetMenu(mygo.NewMenu(items))

	// the tool bus serves every open document's session on the
	// app socket, keyed by filePath.
	if _, err := tools.ServeSocket(appTools, tools.AppSocketPath()); err != nil {
		errreport.Capture(err)
	}

	mygo.App.WhenReady(openDashboard)
	return mygo.App.Run()
}

func commandFromMenu(w *mygo.Window, command func(*canvas)) {
	if app := editorApps[w]; app != nil {
		command(app.cv)
		w.Invalidate()
	}
}

// editorApps maps each editor window to its app, for menu commands that
// arrive with only the focused window. Main thread only. Open editors are
// also registered with appTools, keyed by the design's path.
var editorApps = map[*mygo.Window]*editorApp{}

func registerEditor(w *mygo.Window, app *editorApp, path string) {
	editorApps[w] = app
	appTools.RegisterSession("", path, app.cv.Session)
}

func moveEditor(app *editorApp, from, to string) {
	appTools.RegisterSession(from, to, app.cv.Session)
}

func unregisterEditor(w *mygo.Window, app *editorApp, path string) {
	delete(editorApps, w)
	appTools.UnregisterSession(path, app.cv.Session)
}

var appTools = tools.NewHost(appEnv{})

// appEnv is the tool environment of the running editor: designs open in
// windows, and the UI thread owns the tool host's state.
type appEnv struct{}

func (appEnv) Serve(offUI bool, run func()) {
	if offUI {
		run()
		return
	}
	mygo.RunOnMain(run)
}

func (appEnv) OnMain(fn func()) { mygo.RunOnMain(fn) }

func (appEnv) RecordVersion(path string, data []byte, reason history.Reason) {
	recordVersion(path, data, reason)
}

func (appEnv) OpenBrowser(s *session.Session) (tools.BrowserPage, error) {
	for _, app := range editorApps {
		if app.cv.Session == s {
			return app.openBrowser()
		}
	}
	return nil, tools.ErrNoBrowser
}

func (appEnv) OpenDesign(path string) (string, error)       { return openDesignAsTab(path) }
func (appEnv) RenameDesign(from, to string) (string, error) { return renameProjectDesign(from, to) }
func (appEnv) CloseDesign(path string)                      { closeProjectDesign(path) }
func (appEnv) ActiveProject() *projects.Project             { return focusedProject() }
func (appEnv) RegisteredProjects() ([]projects.Project, error) {
	return projects.Load()
}
func (appEnv) AskUser(p agent.Permission) (agent.Decision, error) { return askInDialog(p) }

// focusedProject is the project of the focused editor window's design, else
// the project selected on the dashboard.
func focusedProject() *projects.Project {
	registered, err := projects.Load()
	if err != nil {
		return nil
	}
	if doc := docs.ForWindow(mygo.FocusedWindow()); doc != nil {
		if p := projects.ForDocument(registered, doc.Path()); p != nil {
			return p
		}
	}
	if i := projects.LoadSelected(registered); i >= 0 {
		return &registered[i]
	}
	return nil
}

func makeWindow(doc *mygo.Document[*mqt.Document]) *mygo.Window {
	app := &editorApp{doc: doc, tabKey: tabKeyFor(doc.Path())}
	peers := app.tabPeers()
	if len(peers) > 0 {
		app.sharedPanel = peers[0].panel()
	}
	app.cv = openCanvas(doc)
	registeredPath := doc.Path()
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     "Maquette",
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
	registerEditor(w, app, registeredPath)
	app.cv.Redraw = w.Invalidate
	app.cv.runOnMain = w.Update
	app.cv.loadMissingFonts()
	app.startNavigation()
	if app.sharedPanel == nil {
		app.refreshAgentProviders()
	}
	off := doc.OnStateChange(func(st mygo.DocumentState) {
		if registeredPath != st.Path {
			moveEditor(app, registeredPath, st.Path)
			registeredPath = st.Path
		}
	})
	stopVersions := trackVersions(doc)
	w.OnClosed(func() {
		unregisterEditor(w, app, registeredPath)
		off()
		stopVersions()
		app.nav.close()
		app.cancelAgent()
		app.tabClosed()
	})
	// A tab brought forward by other means, as opening its design again does,
	// takes the place of the one shown.
	w.OnFocus(app.tabFocused)
	// drop .mqt files on an editor window to open them, or .pen files to import
	// them into its project (an
	// already-open file is focused, not opened twice).
	w.OnFileDrop(func(e *mygo.FileDropEvent) {
		for _, p := range e.Paths {
			ext := strings.ToLower(filepath.Ext(p))
			switch ext {
			case ".json", ".tokens":
				app.readTokenImport(p)
			case ".mqt", ".pen":
				if err := openDesignFile(app.activeProject(), p); err != nil {
					reportError(err)
				}
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
				if app.cv != nil {
					app.cv.ImportPath(p)
				}
			}
		}
	})
	if len(peers) > 0 && !backgroundTabs {
		app.selectTab()
	}
	return w
}
