package editor

// lifecycle.go wires the pen document engine to mygo's document system:
// .ble files open as tabs of their project in the app window, with autosave,
// recovery, file watching and the standard File/Edit menus.

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/errreport"
	"blueline/internal/history"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

var docs *mygo.Documents[*ble.Document]

func sealedSnapshot(d *ble.Document) *ble.Document {
	if _, err := d.SealComponentLibrary(); err != nil {
		errreport.Capture(err)
	}
	return d.Clone()
}

// docs is built before Run, which the document service allows; makeWindow
// refers to docs, so a variable initializer would be an initialization cycle.
func init() {
	docs = mygo.NewDocuments[*ble.Document](mygo.DocumentsOptions[*ble.Document]{
		Types: []mygo.DocumentType{
			{Name: "Blueline Design", Extensions: []string{"ble"}},
		},
		New: func() *ble.Document { return ble.NewDocument() },
		Read: func(r io.Reader) (*ble.Document, error) {
			return ble.Parse(r, "")
		},
		Write: func(w io.Writer, d *ble.Document) error {
			return d.Write(w)
		},
		// A component library records its revision and hash as it is written,
		// and only when its content changed; the live document keeps them too.
		Snapshot: sealedSnapshot,
		// Equal makes undoing back to the saved text clear the dirty
		// state: serialized .ble output is deterministic.
		Equal: func(a, b *ble.Document) bool {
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
		// Home is the launch surface, not an empty document, and shows in
		// the window once its last design closes.
		NoUntitled: true,
		KeepWindow: true,
	})
}

// startupNotice is a problem found before the window opened that the person
// should know about, shown on Home and in each design's status message.
var startupNotice string

// Run opens the app. notice, when set, is shown to the person on Home and in
// each design's status message.
func Run(notice string) error {
	startupNotice = notice
	loadPrefs()
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		toolhost.SetResourceDir(dir)
	}
	mygo.Theme.SetSource(mygo.ThemeSource(appPrefs.Appearance))

	mygo.App.SetName("Blueline")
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
			menuItem("home"), menuItem("settings"), menuItem("browser"),
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleMinimize},
			{Role: mygo.RoleZoom},
		}},
	)
	mygo.App.SetMenu(mygo.NewMenu(items))

	serveToolSocket()

	mygo.App.OnDidBecomeActive(func() {
		clearAgentBadge()
		clearSeenReply()
	})
	// Designs restored or opened at launch arrive after the window, and
	// show in place of Home.
	mygo.App.WhenReady(func() { openAppWindow() })
	err := mygo.App.Run()
	agent.CloseAllSessions()
	return err
}

// toolSocketClaim keeps the app's claim on the tool socket for the life of the
// process; the lock lives only as long as the claim does.
var toolSocketClaim atomic.Pointer[toolbus.Claim]

// serveToolSocket serves every open document's session on the shared tool
// socket, keyed by filePath. A background daemon holding it is asked to save
// and leave first. The window waits for that at most toolSocketWait; after
// that the claim is retried in the background, with calls still reaching the
// daemon meanwhile, until the app owns the socket or another app does.
func serveToolSocket() {
	sock := toolbus.AppSocketPath()
	handler := toolbus.HostHandler(appTools)
	ctl := toolbus.Control{Owner: toolbus.OwnerApp}
	claim := func(wait time.Duration) (done bool) {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		c, err := toolbus.Takeover(ctx, sock, handler, ctl)
		switch {
		case err == nil:
			toolSocketClaim.Store(c)
			return true
		case errors.Is(err, toolbus.ErrHeld):
			return false
		case errors.Is(err, toolbus.ErrOwnedByApp):
			return true
		}
		errreport.Capture(err)
		return true
	}
	if claim(toolSocketWait) {
		return
	}
	go func() {
		defer errreport.Recover()
		for {
			if claim(toolSocketWait) {
				return
			}
		}
	}()
}

const toolSocketWait = 3 * time.Second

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
	for _, app := range allEditors() {
		if app.cv.Session == s {
			return app.openBrowser()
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

// focusedProject is the project of the design the focused window shows, else
// the project selected on Home.
func focusedProject() *projects.Project {
	registered, err := projects.Load()
	if err != nil {
		return nil
	}
	if app := editorFor(mygo.FocusedWindow()); app != nil {
		if p := projects.ForDocument(registered, app.doc.Path()); p != nil {
			return p
		}
	}
	if i := projects.LoadSelected(registered); i >= 0 {
		return &registered[i]
	}
	return nil
}

// makeWindow opens doc as a tab of its project's workspace in the app
// window, which it opens when it is closed.
func makeWindow(doc *mygo.Document[*ble.Document]) *mygo.Window {
	key, name := tabKeyFor(doc.Path())
	w := openAppWindow()
	s := w.openSpace(key, name)
	s.closing = false
	s.remember()
	app := &editorApp{doc: doc, space: s, win: w.win}
	app.cv = openCanvas(doc)
	s.tabs = append(s.tabs, app)
	registeredPath := doc.Path()
	registerEditor(app, registeredPath)
	app.cv.Redraw = w.win.Invalidate
	app.cv.runOnMain = w.win.Update
	app.cv.loadMissingFonts()
	app.startNavigation()
	if len(s.tabs) == 1 {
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
		w.retitle()
		w.win.Invalidate() // the tab strip shows the name and edited marker
	})
	stopVersions := trackVersions(doc)
	doc.OnSelect(func() {
		s.last, w.home = doc, false
		app.refreshNavigation(doc.Path())
		w.retitle()
		w.win.Invalidate()
	})
	dir := app.cv.Doc.Dir()
	doc.OnClosed(func() {
		unregisterEditor(app, registeredPath)
		shown := w.shown() == nil // mygo has let go of the closed design it showed
		// mygo shows another design next, which may belong to another
		// project and would become that project's last. The person stays in
		// this project, or goes Home after its last design, or stays on Home.
		lasts := map[*workspace]documentHandle{}
		for _, other := range w.spaces {
			lasts[other] = other.last
		}
		next, home := s.remove(app), w.home
		if shown {
			w.win.Update(func() {
				for other, last := range lasts {
					if other != s {
						other.last = last
					}
				}
				if next == nil {
					home = true
				} else if w.active() != s {
					next.doc.Select()
				}
				w.home = home
				w.retitle()
			})
		}
		pruneImages(dir)
		off()
		stopVersions()
		app.nav.close()
		w.win.Invalidate()
	})
	return w.win
}

// pruneImages deletes the stored images in dir that no design there uses any
// more, after a design has saved or closed. Open designs count with their
// unsaved edits, and keep what was deleted so undoing back to a layer that
// uses it stores the image again.
func pruneImages(dir string) {
	if dir == "" {
		return
	}
	var open [][]byte
	var sessions []*session.Session
	for _, app := range allEditors() {
		if app.cv.Doc.Dir() != dir {
			continue
		}
		data, err := app.cv.Doc.Bytes()
		if err != nil {
			errreport.Capture(err) // an unreadable design might use anything
			return
		}
		open = append(open, data)
		sessions = append(sessions, app.cv.Session)
	}
	go func() {
		defer errreport.Recover()
		removed, err := session.PruneImages(dir, open...)
		if err != nil {
			errreport.Capture(err)
		}
		if len(removed) == 0 {
			return
		}
		mygo.RunOnMain(func() {
			for _, s := range sessions {
				s.KeepPruned(removed)
			}
		})
	}()
}
