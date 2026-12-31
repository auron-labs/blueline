package editor

// Blueline has one window. It holds Home and the open designs of every
// project; mygo shows the documents of a window one at a time, so the window
// draws Home or the editor of the design it shows, beside the sidebar that
// lists the window's projects and their designs. A design outside every
// project has a row of its own there.

import (
	"blueline/internal/docpath"
	"blueline/internal/imagestore"
	"blueline/internal/projects"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// workspace is a project in the sidebar and its open designs, or one design
// outside every project. A project stays in the sidebar without open designs
// until it is closed.
type workspace struct {
	window *editorWindow
	key    string // the project's folder; "" for a design outside every project
	name   string // the project's name
	// editors are those of the open designs, in the order they opened.
	editors []*editorApp
	// last is the design the workspace shows when the person returns to it,
	// nil while it has none open.
	last documentHandle
	// agent is shared by the editors, so a running turn and the conversation
	// follow the person between them.
	agent agentPanel
	// opening tells that a design of the project is being opened, the
	// project having none open.
	opening bool
	// closing tells that the project leaves the sidebar once its designs close.
	closing bool
	// unseenReply tells that the agent finished a turn while the person was not
	// looking at the project.
	unseenReply bool
	// unseenChanges are the canonical paths of the designs the agent changed
	// that the person has not viewed since.
	unseenChanges map[string]bool
	// scan is what the project's folder held when last read; watchProject
	// keeps it current until stop closes.
	scan   projectScan
	rescan chan struct{}
	stop   chan struct{}
}

// editorWindow is the native window, Home and the workspaces, in the order
// the projects opened. The workspace of the design the window shows is the
// active one.
type editorWindow struct {
	sh     *shell
	win    *mygo.Window
	dash   *dashboard
	spaces []*workspace
	// shown is the design mygo shows in the window, which stays selected
	// behind Home.
	shown func() documentHandle
	// home tells that the window shows Home in place of its design. It shows
	// Home too while it has no design.
	home bool
	// settings tells that what the window shows in place of its design is
	// Settings rather than Home. It matters only while home is true.
	settings bool
	// prefs is the state of the Settings page.
	prefs settingsPage
	// nav is the sidebar's state that is not saved.
	nav navigatorState
	// palette is the command palette.
	palette paletteState
}

// workspaceFor names the workspace a design opens in: its project's folder and
// name, or "" for a design outside every project, which has a workspace of
// its own.
func workspaceFor(path string) (key, name string) {
	registered, err := projects.Load()
	if err != nil {
		return "", ""
	}
	if project := projects.ForDocument(registered, path); project != nil {
		return docpath.Canonical(project.Path), project.Name
	}
	// A design opened from the file manager brings its project into the app.
	root, ok := projects.RootOf(path)
	if !ok {
		return "", ""
	}
	registered, i, err := projects.Register(registered, filepath.Base(root), root)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "workspaceFor", "editor", fmt.Errorf("editor: registering the project of %s: %w", path, err))
		return "", ""
	}
	return docpath.Canonical(registered[i].Path), registered[i].Name
}

// openWindow returns the window, opening it, with Home, when it is closed.
func (sh *shell) openWindow() *editorWindow {
	if sh.window != nil {
		return sh.window
	}
	w := &editorWindow{sh: sh, dash: newDashboard(sh)}
	w.shown = func() documentHandle {
		if doc := sh.docs.ForWindow(w.win); doc != nil {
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
		// The view draws the title bar, naming the project and design shown.
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       titleBarHeight,
		TrafficLightPosition: &mygo.Point{X: 16, Y: (titleBarHeight - trafficLightSize) / 2},
	})
	sh.window = w
	w.win.OnClosed(func() {
		sh.window = nil
		w.prefs.agent.closed = true
		for _, s := range w.spaces {
			s.agent.stop(sh.tools)
			s.unwatch()
		}
	})
	w.dash.attach(w.win)
	// drop .ble files on the editor to open them, or .pen files to import
	// them into its project (an already-open file is focused, not opened
	// twice).
	w.win.OnFileDrop(func(e *mygo.FileDropEvent) {
		app := w.editor()
		if app == nil {
			return
		}
		for _, p := range e.Paths {
			switch strings.ToLower(filepath.Ext(p)) {
			case ".json", ".tokens":
				app.readTokenImport(p)
			case docpath.DocumentExt, ".pen":
				if err := sh.openDesignFile(app.activeProject(), p); err != nil {
					reportError(err)
				}
			case ".svg":
				app.dropImage(p, e.X, e.Y)
			default:
				if imagestore.IsImageFile(p) {
					app.dropImage(p, e.X, e.Y)
				}
			}
		}
	})
	return w
}

// windowPage is what the window shows: an editor, or Home or Settings when
// app is nil.
type windowPage struct {
	app      *editorApp
	settings bool
}

func (w *editorWindow) page() windowPage {
	app := w.editor()
	return windowPage{app: app, settings: app == nil && w.settings}
}

func (w *editorWindow) view() {
	for i, key := range projectKeys {
		ui.Shortcut(ui.Cmd, key, act(func() { w.switchToIndex(i) }))
	}
	// A design that comes into view while the person is there has been seen.
	ui.Watch(live(w.editor), func(_, _ *editorApp) {
		if !w.sh.desktop.inBackground() {
			w.clearSeenChange()
		}
	})
	ui.Shortcut(searchKey.mods, searchKey.key, act(w.openPalette))
	c := ui.Current()
	ui.Watch(c.Modifiers, func(held, before ui.Modifiers) {
		if shiftTaps.modifiers(held, before, c.Now()) && !w.palette.open {
			w.openPalette()
			changed()
		}
	})
	// A key breaks the taps off even with nothing focused to observe it.
	ui.WatchFunc(c.KeysDown, func(_, _ []ui.Key) { shiftTaps.cancel() }, slices.Equal[[]ui.Key])
	ui.Shortcut(newDesignKey.mods, newDesignKey.key, act(w.newDesign))
	ui.Shortcut(newFolderKey.mods, newFolderKey.key, act(func() {
		if s, folder, ok := w.currentFolder(); ok {
			w.startNewFolder(s, folder)
		}
	}))
	inWindow(w.sh.prefs, func() {
		// Pressing anything but a row forgets the row new designs went to.
		ui.Row().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown {
				w.nav.focused = ""
			}
		}).Children(func() {
			ui.Show(live(w.sh.prefs.navigatorShown), w.navigator, w.navigatorRail)
			ui.Column().Style(style.Grow(1), style.MinWidth(live(w.pageMinWidth)), style.Height(style.Fill)).Children(func() {
				ui.DynamicOn(live(w.page), func(page windowPage) {
					switch {
					case page.app != nil:
						page.app.view()
					case page.settings:
						w.titleBar()
						ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(w.settingsView)
					default:
						w.titleBar()
						ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(w.homeView)
					}
				})
			})
		})
		w.dialogs()
	})()
}

// pageMinWidth is the width the sidebar leaves what is beside it: an editor's
// panels at their least and its canvas. Home and Settings fit what is left.
func (w *editorWindow) pageMinWidth() float32 {
	if w.editor() == nil {
		return 0
	}
	return sidebarSize.min + narrowCanvasWidth + inspectorSize.min
}

// dialogs are those that open whatever the window shows.
func (w *editorWindow) dialogs() {
	w.commandPalette()
	w.deleteDesignDialog()
	w.deleteFolderDialog()
	d := w.dash
	if d == nil {
		return // a window without Home, as in tests
	}
	d.projectSettingsDialog()
	d.projectLibrariesDialog()
	w.reinitDialog()
	d.systemDialog.view(func() { d.systemDialog.create(d.win, w.showDesignFile) })
}

// titleBarHeight is the height of the title row on Home, of the editor's
// header and of the sidebar's top. The window controls are centred in it, so
// they stay put when switching between views.
const titleBarHeight = 44

// trafficLightSize is the height the window controls are centred by, and
// trafficLightsRight the room they take when the window reports none.
const (
	trafficLightSize   = 12
	trafficLightsRight = 70
)

// titleBarPadding is the padding of a row in the title bar: clear of the
// window's own controls on the right, and on the left of as much of the window
// controls as reaches past beside, the width of what stands left of the row.
func titleBarPadding(beside func() float32) style.Attr {
	bar := ui.Current().TitleBar()
	return style.Dynamic(func() style.Attr {
		b := bar.Get()
		return style.Padding(0, b.Right+8, 0, max(max(b.Left, trafficLightsRight)-live(beside)(), 0)+16)
	})
}

// titleRow is the row across the top of what is beside the sidebar. It moves
// the window; its buttons keep their clicks.
func titleRow(beside func() float32) ui.Element {
	p := palette
	return ui.Row().Style(style.Width(style.Fill), style.Height(titleBarHeight), style.NoShrink(true), titleBarPadding(beside), style.Gap(8), style.Align(style.Center), style.Background(p.bg), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border)).DragWindow()
}

// titleBar is the window's title bar on Home and Settings. An editor has the
// header in its place.
func (w *editorWindow) titleBar() {
	p := palette
	prefs := w.sh.prefs
	titleRow(prefs.navigatorColumnWidth).Children(func() {
		if !w.settings {
			navIcon(lucide.House(), 14)
			components.Text("Home").Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
			return
		}
		navIcon(lucide.Settings(), 14)
		components.Text("Settings").Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
		crumbSlash()
		ui.Text(live(w.prefs.current)).Style(style.FontSize(13), style.SingleLine(true), style.MinWidth(0))
	})
}

// projectKeys switch to the first nine projects in the sidebar, with ⌘.
var projectKeys = [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}

// editor is the editor the window shows, nil while it shows Home.
func (w *editorWindow) editor() *editorApp {
	if w.home {
		return nil
	}
	return w.selected()
}

// leaveHome shows the window's design in place of Home. Showing a design
// mygo already shows behind Home selects nothing, so this is not left to the
// design's OnSelect.
func (w *editorWindow) leaveHome() {
	if w.home {
		w.home, w.settings = false, false
		w.retitle()
	}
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
// sidebar when the window has none for it. A design outside every project always
// gets a workspace of its own.
func (w *editorWindow) openSpace(key, name string) *workspace {
	if key != "" {
		if s := w.space(key); s != nil {
			return s
		}
	}
	s := &workspace{window: w, key: key, name: name}
	w.spaces = append(w.spaces, s)
	if key != "" && w.win != nil {
		s.watch(w.win)
	}
	return s
}

// selected is the editor of the design mygo shows in the window, Home or not,
// nil while it has no design.
func (w *editorWindow) selected() *editorApp {
	doc := w.shown()
	for _, s := range w.spaces {
		for _, app := range s.editors {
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

// switchTo shows the design s last showed. A project with no design open
// opens one, and the window shows it once it is in.
func (w *editorWindow) switchTo(s *workspace) {
	s.unseenReply = false
	s.remember()
	if s.last != nil {
		s.last.Select()
		w.leaveHome()
		return
	}
	if s.key == "" || s.opening {
		return
	}
	s.opening = true
	inBackground(onWindow(w.win), "editorWindow.switchTo", func() func() {
		path, err := projectDesignToOpen(s.key)
		return func() {
			s.opening = false
			if err == nil {
				_, err = w.sh.openProjectDesign(path)
			}
			if err != nil {
				reportError(err)
				return
			}
			w.leaveHome()
		}
	})
}

// openProject shows the registered project p, adding it to the sidebar.
func (w *editorWindow) openProject(p projects.Project) {
	w.switchTo(w.openSpace(canonicalProject(p), p.Name))
}

// projectDesignToOpen is the design the project at key opens with.
func projectDesignToOpen(key string) (string, error) {
	registered, err := projects.Load()
	if err != nil {
		return "", err
	}
	for _, p := range registered {
		if docpath.Canonical(p.Path) == key {
			return projects.DesignToOpen(p)
		}
	}
	return "", errors.New("the project is no longer in your projects")
}

// remember records that the person works in s now, so Home lists it first
// among the projects not open and agents outside the app default to it.
func (s *workspace) remember() {
	if s.key == "" {
		return
	}
	if err := projects.MarkOpened(s.key, time.Now()); err != nil {
		errorreport.Capture(err, "workspace.remember", "editor")
	}
	if err := projects.SaveSelected(s.key); err != nil {
		errorreport.Capture(err, "workspace.remember", "editor")
	}
}

// closeProject closes the designs of s, each saved or asked about as when
// it closes alone, and takes s out of the sidebar once they are closed.
func (w *editorWindow) closeProject(s *workspace) {
	s.closing = true
	if len(s.editors) == 0 {
		w.drop(s)
		return
	}
	for _, app := range slices.Clone(s.editors) {
		app.doc.Close()
	}
}

// drop takes s out of the sidebar and stops its agent.
func (w *editorWindow) drop(s *workspace) {
	s.agent.stop(w.sh.tools)
	s.unwatch()
	w.spaces = slices.DeleteFunc(w.spaces, func(other *workspace) bool { return other == s })
}

// switchToIndex shows the project at position i of the sidebar, counting from 0.
// A project that is not set up is asked about first, as from Home.
func (w *editorWindow) switchToIndex(i int) {
	if i < 0 || i >= len(w.spaces) {
		return
	}
	s := w.spaces[i]
	if s.last == nil && s.key != "" {
		if _, bare := projectAvailability(s.key); bare {
			if p, ok := w.registeredProject(s.key); ok {
				w.chooseProject(p, false, true)
			}
			return
		}
	}
	w.switchTo(s)
}

// retitle names the window after the project and design it shows, or the
// app on Home.
func (w *editorWindow) retitle() {
	if w.win == nil {
		return // a harness or test window
	}
	app := w.editor()
	switch {
	case app == nil:
		w.win.SetTitle("Blueline")
	case app.space.key == "":
		w.win.SetTitle(app.doc.State().Name)
	default:
		w.win.SetTitle(app.space.name + " — " + app.doc.State().Name)
	}
}

// title names the workspace: its project, or the design outside every
// project.
func (s *workspace) title() string {
	if s.key != "" || len(s.editors) == 0 {
		return s.name
	}
	name := s.editors[0].doc.State().Name
	return strings.TrimSuffix(name, filepath.Ext(name))
}

// running reports whether the project's agent is working on a turn.
func (s *workspace) running() bool { return s.agent.running }

// edited reports whether any of the project's open designs has unsaved
// changes.
func (s *workspace) edited() bool {
	return slices.ContainsFunc(s.editors, func(app *editorApp) bool { return app.doc.State().Edited })
}

// openEditor is the editor of the open design at path, or nil.
func (s *workspace) openEditor(path string) *editorApp {
	want := docpath.Canonical(path)
	for _, app := range s.editors {
		if docpath.Canonical(app.doc.Path()) == want {
			return app
		}
	}
	return nil
}

// lastEditor is the editor of the design the workspace shows, or showed last;
// nil while it has none open.
func (s *workspace) lastEditor() *editorApp {
	for _, app := range s.editors {
		if app.doc == s.last {
			return app
		}
	}
	return nil
}

// remove drops the editor of a closed design and returns the neighbour that
// takes its place in the window, nil when it was the workspace's last design.
// A project stays in the sidebar then, unless it is closing; a design outside
// every project leaves it.
func (s *workspace) remove(app *editorApp) *editorApp {
	i := slices.Index(s.editors, app)
	if i < 0 {
		return nil
	}
	s.editors = slices.Delete(s.editors, i, i+1)
	if len(s.editors) == 0 {
		s.last = nil
		s.window.sh.letGoOfProject(s.key)
		if s.key == "" || s.closing {
			s.window.drop(s)
		}
		return nil
	}
	next := s.editors[min(i, len(s.editors)-1)]
	if s.last == app.doc {
		s.last = next.doc
	}
	return next
}

// panel is the agent panel the editor shows: its project's, shared by the
// project's designs.
func (a *editorApp) panel() *agentPanel {
	if a.space != nil {
		return &a.space.agent
	}
	return &a.agent
}

// monogram is the two letters on a project's avatar: the first two letters or
// digits of its name.
func monogram(name string) string {
	var letters []rune
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letters = append(letters, r)
			if len(letters) == 2 {
				break
			}
		}
	}
	return strings.ToUpper(string(letters))
}
