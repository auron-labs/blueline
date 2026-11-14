package editor

// lifecycle.go wires the pen document engine to mygo's document system:
// .mqt files open as tabs of their project's editor window, with autosave,
// recovery, file watching and the standard File/Edit menus.

import (
	"bytes"
	"io"
	"maquette/internal/agent"
	"maquette/internal/errreport"
	"maquette/internal/history"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"maquette/internal/toolbus"
	"maquette/internal/toolhost"
	"runtime"

	"github.com/egoist/mygo"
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
		toolhost.SetResourceDir(dir)
	}
	mygo.Theme.SetSource(mygo.ThemeSource(appPrefs.Appearance))

	mygo.App.SetName("Maquette")
	moveLegacyHistory()

	items := []*mygo.MenuItem{}
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleAppMenu})
	}
	items = append(items,
		&mygo.MenuItem{Role: mygo.RoleFileMenu, Submenu: fileMenu()},
		&mygo.MenuItem{Role: mygo.RoleEditMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleUndo},
			{Role: mygo.RoleRedo},
			menuItem("compareBefore"),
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
		}},
	)
	mygo.App.SetMenu(mygo.NewMenu(items))

	// the tool bus serves every open document's session on the
	// app socket, keyed by filePath.
	if _, err := toolbus.ServeSocket(appTools, toolbus.AppSocketPath()); err != nil {
		errreport.Capture(err)
	}

	mygo.App.OnDidBecomeActive(clearAgentBadge)
	mygo.App.WhenReady(openDashboard)
	err := mygo.App.Run()
	agent.CloseAllSessions()
	return err
}

// fileMenu is mygo's File menu for documents, with Close closing the design
// shown rather than its project's window.
func fileMenu() []*mygo.MenuItem {
	if runtime.GOOS == "darwin" {
		return []*mygo.MenuItem{
			{Role: mygo.RoleNew},
			{Role: mygo.RoleOpen},
			{Role: mygo.RoleOpenRecent},
			{Type: mygo.MenuItemSeparator},
			menuItem("closeTab"), closeWindowItem(),
			{Role: mygo.RoleSave},
			{Role: mygo.RoleDuplicate},
			{Role: mygo.RoleRename},
			{Role: mygo.RoleMoveTo},
			{Role: mygo.RoleRevert},
		}
	}
	return []*mygo.MenuItem{
		{Role: mygo.RoleNew},
		{Role: mygo.RoleOpen},
		{Role: mygo.RoleOpenRecent},
		{Type: mygo.MenuItemSeparator},
		{Role: mygo.RoleSave},
		{Role: mygo.RoleSaveAs},
		{Role: mygo.RoleRevert},
		{Type: mygo.MenuItemSeparator},
		menuItem("closeTab"), closeWindowItem(),
		{Type: mygo.MenuItemSeparator},
		{Role: mygo.RoleQuit},
	}
}

func closeWindowItem() *mygo.MenuItem {
	return &mygo.MenuItem{Role: mygo.RoleClose, Label: "Close Window", Accelerator: "Shift+CmdOrCtrl+W"}
}

func commandFromMenu(w *mygo.Window, command func(*canvas)) {
	if app := editorFor(w); app != nil {
		command(app.cv)
		w.Invalidate()
	}
}

// Open editors are registered with appTools, keyed by the design's path.

func registerEditor(app *editorApp, path string) {
	appTools.RegisterSession("", path, app.cv.Session)
}

func moveEditor(app *editorApp, from, to string) {
	appTools.RegisterSession(from, to, app.cv.Session)
}

func unregisterEditor(app *editorApp, path string) {
	appTools.UnregisterSession(path, app.cv.Session)
}

var appTools = toolhost.NewHost(appEnv{})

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

func (appEnv) OpenBrowser(s *session.Session) (toolhost.BrowserPage, error) {
	for _, pw := range editorWindows {
		for _, app := range pw.tabs {
			if app.cv.Session == s {
				return app.openBrowser()
			}
		}
	}
	return nil, toolhost.ErrNoBrowser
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

// makeWindow opens doc as a tab of its project's window, which it opens when
// the project has none.
func makeWindow(doc *mygo.Document[*mqt.Document]) *mygo.Window {
	key := tabKeyFor(doc.Path())
	pw := projectWindowFor(key)
	if pw == nil {
		pw = newProjectWindow(key)
	}
	app := &editorApp{doc: doc, window: pw, win: pw.win}
	app.cv = openCanvas(doc)
	pw.tabs = append(pw.tabs, app)
	registeredPath := doc.Path()
	registerEditor(app, registeredPath)
	app.cv.Redraw = pw.win.Invalidate
	app.cv.runOnMain = pw.win.Update
	app.cv.loadMissingFonts()
	app.startNavigation()
	if len(pw.tabs) == 1 {
		app.refreshAgentProviders()
	}
	off := doc.OnStateChange(func(st mygo.DocumentState) {
		if registeredPath != st.Path {
			moveEditor(app, registeredPath, st.Path)
			if registeredPath != "" {
				if err := projects.RenameRememberedDesign(registeredPath, st.Path); err != nil {
					reportError(err)
				}
			}
			registeredPath = st.Path
		}
		pw.win.Invalidate() // the tab strip shows the name and edited marker
	})
	stopVersions := trackVersions(doc)
	doc.OnSelect(pw.win.Invalidate)
	dir := app.cv.Doc.Dir()
	doc.OnClosed(func() {
		unregisterEditor(app, registeredPath)
		pw.remove(app)
		pruneImages(dir)
		off()
		stopVersions()
		app.nav.close()
		pw.win.Invalidate()
	})
	return pw.win
}

// pruneImages deletes the stored images in dir that no design there uses any
// more, once a design has closed. Open designs count with their unsaved edits.
func pruneImages(dir string) {
	if dir == "" {
		return
	}
	var open [][]byte
	for _, pw := range editorWindows {
		for _, app := range pw.tabs {
			if app.cv.Doc.Dir() != dir {
				continue
			}
			data, err := app.cv.Doc.Bytes()
			if err != nil {
				errreport.Capture(err) // an unreadable design might use anything
				return
			}
			open = append(open, data)
		}
	}
	go func() {
		defer errreport.Recover()
		if err := session.PruneImages(dir, open...); err != nil {
			errreport.Capture(err)
		}
	}()
}
