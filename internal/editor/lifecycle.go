package editor

// lifecycle.go wires the .ble document engine to mygo's document system:
// .ble files open in their project's workspace in the app window, with autosave,
// recovery, file watching and the standard File/Edit menus.

import (
	"blueline/internal/agent"
	"blueline/internal/applog"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/history"
	"blueline/internal/implementation"
	"blueline/internal/pagecapture"
	"blueline/internal/projects"
	"blueline/internal/render"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

// openDocuments makes the document service of the app, before it runs.
func (sh *shell) openDocuments() {
	sh.docs = mygo.NewDocuments[*ble.Document](mygo.DocumentsOptions[*ble.Document]{
		Types: []mygo.DocumentType{
			{Name: "Blueline Design", Extensions: []string{"ble"}},
		},
		New:   ble.NewDocument,
		Read:  readDesign,
		Write: writeDesign,
		// A component library records its revision and hash as it is written,
		// and only when its content changed; the live document keeps them too.
		Snapshot: sh.designs.sealedSnapshot,
		// Equal makes undoing back to the saved text clear the dirty state.
		Equal:    sh.designs.documentsEqual,
		Window:   sh.makeWindow,
		Autosave: mygo.AutosaveInPlace,
		// Home is the launch surface, not an empty document, and shows in
		// the window once its last design closes.
		NoUntitled: true,
		KeepWindow: true,
	})
}

// Run opens the app. notice, when set, is shown to the person on Home and in
// each design's status message.
func Run(notice string) error {
	file, err := prefsPath()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "Run", "editor", err)
	}
	sh := newShellWith(loadPrefs(file))
	sh.notice = notice
	sh.openDocuments()
	applog.SetDebug(sh.prefs.DebugLogging)
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		toolhost.SetResourceDir(dir)
	}
	mygo.Theme.SetSource(mygo.ThemeSource(sh.prefs.Appearance))

	mygo.App.SetName("Blueline")
	// On Linux and Windows, opening a design from the file manager starts the
	// app again; the running app opens it instead.
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	mygo.App.OnSecondInstance(func([]string, string) { sh.showAppWindow() })
	// mygo's document flow keeps the app running on macOS after its last
	// window closes and, with NoUntitled, opens nothing on a Dock click.
	mygo.App.OnActivate(sh.reactivate)
	sh.setAppMenu()

	startToolHost(sh)

	sh.watchActivation()
	// The click that launched the app arrives before it is ready for windows.
	mygo.App.OnNotificationClick(func(id string) {
		mygo.App.WhenReady(func() { sh.openNotification(id) })
	})
	// Designs restored or opened at launch arrive after the window, and
	// show in place of Home.
	mygo.App.WhenReady(func() {
		sh.openWindow()
		sh.registerGlobalShortcuts()
	})
	err = mygo.App.Run()
	agent.CloseAllSessions()
	conversationFiles.wait()
	if err != nil {
		return fmt.Errorf("run app: %w", err)
	}
	return nil
}

func (sh *shell) showAppWindow() {
	w := sh.openWindow()
	w.win.Show()
	w.win.Focus()
}

// reactivate answers a click on the Dock icon. hasVisibleWindows counts every
// window, such as the keyboard shortcuts one, so it cannot tell alone whether
// the app window is open.
func (sh *shell) reactivate(hasVisibleWindows bool) {
	if sh.window == nil || !hasVisibleWindows {
		sh.showAppWindow()
	}
}

// setAppMenu installs the application menu, with the shortcuts chosen in
// Settings.
func (sh *shell) setAppMenu() {
	items := []*mygo.MenuItem{}
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleAppMenu})
	}
	items = append(items,
		&mygo.MenuItem{Role: mygo.RoleFileMenu, Submenu: sh.fileMenu()},
		&mygo.MenuItem{Role: mygo.RoleEditMenu, Submenu: []*mygo.MenuItem{
			sh.roleItem(mygo.RoleUndo, "undo"),
			sh.roleItem(mygo.RoleRedo, "redo"),
			sh.menuItem("compareBefore"),
			{Type: mygo.MenuItemSeparator},
			sh.roleItem(mygo.RoleCut, "cut"),
			sh.roleItem(mygo.RoleCopy, "copy"),
			sh.roleItem(mygo.RolePaste, "paste"),
			{Role: mygo.RoleDelete},
			sh.roleItem(mygo.RoleSelectAll, "selectAll"),
			{Type: mygo.MenuItemSeparator},
			sh.menuItem("find"),
			{Type: mygo.MenuItemSeparator},
			sh.menuItem("copyAsPNG"), sh.menuItem("copyAsHTML"), sh.menuItem("copyAsReact"), sh.menuItem("copyAsTailwindReact"),
			{Type: mygo.MenuItemSeparator},
			sh.menuItem("union"), sh.menuItem("subtract"), sh.menuItem("intersect"), sh.menuItem("exclude"),
			sh.menuItem("outlineStroke"),
			{Type: mygo.MenuItemSeparator},
			sh.captureMenuItem(),
		}},
		&mygo.MenuItem{Label: "Window", Submenu: []*mygo.MenuItem{
			sh.menuItem("home"), sh.menuItem("settings"), sh.menuItem("browser"), sh.menuItem("leftPanel"),
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleMinimize},
			{Role: mygo.RoleZoom},
		}},
	)
	mygo.App.SetMenu(mygo.NewMenu(items))
}

// roleItem is a standard Edit menu item, with the shortcut chosen in Settings
// for the command it sends, if any, in place of the system's.
func (sh *shell) roleItem(role mygo.MenuRole, id string) *mygo.MenuItem {
	return &mygo.MenuItem{Role: role, Accelerator: sh.prefs.Shortcuts[id]}
}

// newItem is File > New, in place of mygo's: in the app window it makes the
// design in the current project folder.
func (sh *shell) newItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "New", Accelerator: newDesignKey.accelerator(), Click: func(_ *mygo.MenuItem, win *mygo.Window) {
		if sh.window != nil && sh.window.win == win {
			update(win, sh.window.newDesign)
			return
		}
		inBackground(nil, "newItem", func() func() {
			sh.docs.New()
			return nil
		})
	}}
}

// fileMenu is mygo's File menu for documents, with New making designs in the
// current project folder and Close closing the design shown rather than its
// project's window.
func (sh *shell) fileMenu() []*mygo.MenuItem {
	if runtime.GOOS == "darwin" {
		return []*mygo.MenuItem{
			sh.newItem(),
			{Role: mygo.RoleOpen},
			{Role: mygo.RoleOpenRecent},
			{Type: mygo.MenuItemSeparator},
			sh.menuItem("closeTab"), closeWindowItem(),
			{Role: mygo.RoleSave},
			{Role: mygo.RoleDuplicate},
			{Role: mygo.RoleRename},
			{Role: mygo.RoleMoveTo},
			{Role: mygo.RoleRevert},
		}
	}
	return []*mygo.MenuItem{
		sh.newItem(),
		{Role: mygo.RoleOpen},
		{Role: mygo.RoleOpenRecent},
		{Type: mygo.MenuItemSeparator},
		{Role: mygo.RoleSave},
		{Role: mygo.RoleSaveAs},
		{Role: mygo.RoleRevert},
		{Type: mygo.MenuItemSeparator},
		sh.menuItem("closeTab"), closeWindowItem(),
		{Type: mygo.MenuItemSeparator},
		{Role: mygo.RoleQuit},
	}
}

func closeWindowItem() *mygo.MenuItem {
	return &mygo.MenuItem{Role: mygo.RoleClose, Label: "Close Window", Accelerator: closeWindowKey.accelerator()}
}

func (sh *shell) commandFromMenu(w *mygo.Window, command func(*canvas)) {
	if app := sh.editorFor(w); app != nil {
		update(w, func() { command(app.cv) })
	}
}

// The shell is the tool environment of the running editor (toolhost.Env):
// designs open in its window, and the UI thread owns the tool host's state.

func (sh *shell) Serve(offUI bool, run func()) {
	if offUI {
		run()
		return
	}
	sh.OnMain(run)
}

func (sh *shell) OnMain(fn func()) {
	mygo.RunOnMain(func() {
		fn()
		sh.refreshViews()
	})
}

// refreshViews tells the app window that state changed outside its input,
// as an edit of the tool host does.
func (sh *shell) refreshViews() {
	if sh.window != nil {
		update(sh.window.win, func() {})
	}
}

func (*shell) RecordVersion(path string, data []byte, reason history.Reason) {
	recordVersion(path, data, reason)
}

func (sh *shell) OpenBrowser(s *session.Session) (pagecapture.Page, error) {
	for _, app := range sh.allEditors() {
		if app.cv.Session == s {
			return app.openBrowser()
		}
	}
	return nil, toolhost.ErrNoBrowser
}

func (*shell) RegisteredProjects() ([]projects.Project, error) {
	return projects.Load()
}

func (*shell) AskUser(p agent.Permission) (agent.Decision, error) { return askInDialog(p) }

// ActiveProject is the project of the design the focused window shows, else
// the project selected on Home.
func (sh *shell) ActiveProject() *projects.Project {
	registered, err := projects.Load()
	if err != nil {
		return nil
	}
	if app := sh.editorFor(mygo.FocusedWindow()); app != nil {
		if p := projects.ForDocument(registered, app.doc.Path()); p != nil {
			return p
		}
	}
	if i := projects.LoadSelected(registered); i >= 0 {
		return &registered[i]
	}
	return nil
}

// makeWindow opens doc in its project's workspace in the app window, which it
// opens when it is closed.
func (sh *shell) makeWindow(doc *mygo.Document[*ble.Document]) *mygo.Window {
	key, name := workspaceFor(doc.Path())
	w := sh.openWindow()
	// Designs reach here from mygo's own Open and Open Recent too, which do
	// not ask whether another session holds the project first.
	if err := sh.holdProject(key); err != nil {
		reportError(err)
		update(w.win, func() { doc.Close() })
		return w.win
	}
	s := w.openSpace(key, name)
	s.closing = false
	s.remember()
	app := &editorApp{doc: doc, space: s, win: w.win}
	app.cv = sh.openCanvas(doc)
	s.editors = append(s.editors, app)
	// Open editors are registered with the tool host, keyed by the design's path.
	registeredPath := doc.Path()
	sh.tools.RegisterSession("", registeredPath, app.cv.Session)
	app.cv.Redraw = sh.refreshViews
	app.cv.runOnMain = onWindow(w.win)
	app.cv.loadMissingFonts()
	app.cv.loadIconifyIcons()
	app.startNavigation()
	if len(s.editors) == 1 {
		app.refreshAgentProviders()
	}
	off := doc.OnStateChange(func(st mygo.DocumentState) {
		if registeredPath != st.Path {
			from := registeredPath
			registeredPath = st.Path
			sh.tools.RegisterSession(from, st.Path, app.cv.Session)
			if from != "" {
				sh.followDesignMove(doc, from, st)
				s.moveUnseenChanges(from, st.Path)
			}
		}
		w.retitle()
		sh.refreshViews() // the sidebar shows the name and edited marker
	})
	stopVersions := sh.trackVersions(doc)
	doc.OnSelect(func() {
		s.last, w.home, w.settings = doc, false, false
		app.refreshNavigation(doc.Path())
		w.retitle()
		sh.refreshViews()
	})
	dir := app.cv.Doc.Dir()
	doc.OnClosed(func() {
		sh.tools.UnregisterSession(registeredPath, app.cv.Session)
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
			update(w.win, func() {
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
		sh.pruneImages(dir)
		off()
		stopVersions()
		app.nav.close()
		sh.refreshViews()
	})
	return w.win
}

// followDesignMove keeps what names a design right after its file moved.
func (sh *shell) followDesignMove(doc *mygo.Document[*ble.Document], from string, st mygo.DocumentState) {
	if err := projects.RenameRememberedDesign(from, st.Path); err != nil {
		reportError(err)
	}
	root, inProject := projects.RootOf(st.Path)
	// A source that is still there was copied, and keeps its links.
	if _, err := os.Stat(from); inProject && errors.Is(err, fs.ErrNotExist) {
		was, wasErr := implementation.DesignRel(root, from)
		now, nowErr := implementation.DesignRel(root, st.Path)
		if wasErr == nil && nowErr == nil {
			if err := implementation.Rename(root, was, now); err != nil {
				reportError(err)
			}
		}
	}
	// Designs name an art file by its file name, so a rename alone breaks them.
	if filepath.Dir(from) == filepath.Dir(st.Path) && !docpath.IsArt(st.Path) {
		return
	}
	// Relative references changed meaning. They are rewritten on disk, which
	// documents then read again, so those rewritten must not be newer in
	// memory: this design, and for a design system or art file the designs that
	// import it.
	system := docpath.IsLibrary(st.Path) || docpath.IsArt(st.Path)
	for _, open := range sh.documents() {
		importer := system && inProject && (projects.Project{Path: root}).Contains(open.Path())
		if (open != doc && !importer) || !open.State().Edited {
			continue
		}
		if err := open.Save(); err != nil {
			reportError(err)
			return
		}
	}
	if err := projects.FollowMovedDesign(from, st.Path); err != nil {
		reportError(err)
	}
}

// pruneImages deletes the stored images in dir that no design there uses any
// more, after a design has saved or closed. Open designs count with their
// unsaved edits, and keep what was deleted so undoing back to a layer that
// uses it stores the image again.
func (sh *shell) pruneImages(dir string) {
	if dir == "" {
		return
	}
	var open [][]byte
	var sessions []*session.Session
	for _, app := range sh.allEditors() {
		// A design in another folder may use an image stored here, but only
		// the designs beside it can store a pruned one again.
		open = append(open, app.cv.WS.Commit())
		if app.cv.Doc.Dir() == dir {
			sessions = append(sessions, app.cv.Session)
		}
	}
	inBackground(mygo.RunOnMain, "pruneImages", func() func() {
		removed, err := session.PruneImages(dir, open...)
		// Deleting a folder closes its designs, whose folder may then be gone.
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errorreport.Capture(err, "pruneImages", "editor")
		}
		if len(removed) == 0 {
			return nil
		}
		return func() {
			for _, s := range sessions {
				s.KeepPruned(removed)
			}
		}
	})
}

func canvasAfterEdit(cv *canvas, changed func()) func() {
	return func() {
		cv.clearOutlines()
		changed()
		cv.loadMissingFonts()
		cv.loadIconifyIcons()
		cv.warnOfRemovedArtboards()
	}
}

func (sh *shell) openCanvas(doc *mygo.Document[*ble.Document]) *canvas {
	s := sh.newCanvas(designContent(doc))
	s.Status = sh.notice
	if p := doc.Path(); p != "" {
		s.Doc.SetDir(filepath.Dir(p))
		s.LoadDocumentFonts()
		s.openHistory(doc, p)
		// Text is measured without the window, so the first layout is the one
		// the canvas paints and not one with estimated text sizes.
		s.UseMeasurer(render.Measurer{})
		s.reportMissingFiles()
	}
	if p := doc.Path(); p != "" && s.Doc.DesignSystem() != nil {
		s.systemSavedPath = docpath.Canonical(p)
		var err error
		s.systemSavedBytes, err = os.ReadFile(p) //nolint:gosec // G304: reads a design-system file inside the project
		if err != nil {
			slog.Warn("design system: read saved file", "path", p, "error", err)
		}
	}
	sh.designs.trackCommittedText(s.WS)
	sh.trackUndoHistory(s.WS, doc)
	doc.OnClosed(func() { sh.designs.forget(s.WS.Doc) })
	s.path = doc.Path
	s.warnOfRemovedArtboards() // notes the artboards the file opens with
	s.Save = doc.Save
	s.AfterEdit = canvasAfterEdit(s, doc.Changed)
	s.AfterReload = s.loadMissingFonts
	doc.OnStateChange(func(st mygo.DocumentState) {
		s.WS.Dirty = st.Edited
		if st.Path != "" {
			s.Doc.SetDir(filepath.Dir(st.Path))
		}
		s.refreshSavedSystem(st.Path, st.Conflict, st.Deleted)
	})
	doc.OnReload(func() {
		previous := s.Doc
		sh.designs.forget(s.Doc)
		s.Doc = doc.Content()
		s.Doc.KeepView(previous)
		s.WS.Doc = s.Doc
		s.WS.ClearHistory()
		sh.designs.trackCommittedText(s.WS)
		if p := doc.Path(); p != "" {
			s.Doc.SetDir(filepath.Dir(p))
		}
		s.LoadDocumentFonts()
		s.loadMissingFonts()
		s.loadIconifyIcons()
		s.InvalidateLayout()
		s.DropStaleViews()
		sh.tools.LibraryReplaced(doc.Path(), s.Session)
	})
	return s
}
