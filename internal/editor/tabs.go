package editor

// Blueline has one window. It holds Home and the open designs of every
// project; mygo shows the documents of a window one at a time, so the window
// draws Home or the editor of the design it shows. The tab strip lists that
// project's open designs, and the project rail lists the window's projects. A
// design outside every project has a tile of its own on the rail.

import (
	"blueline/internal/ble"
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
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// workspace is a project on the rail and its open designs, or one design
// outside every project. A project stays on the rail without open designs
// until it is closed.
type workspace struct {
	window *editorWindow
	key    string // the project's folder; "" for a design outside every project
	name   string // the project's name
	// tabs are the editors of the open designs, in the order they opened.
	tabs []*editorApp
	// last is the design the workspace shows when the person returns to it,
	// nil while it has none open.
	last documentHandle
	// agent is shared by the tabs, so a running turn and the conversation
	// follow the person between them.
	agent agentPanel
	// opening tells that a design of the project is being opened, the
	// project having none open.
	opening bool
	// closing tells that the project leaves the rail once its designs close.
	closing bool
	// unseenReply tells that the agent finished a turn while the person was not
	// looking at the project.
	unseenReply bool
}

// editorWindow is the native window, Home and the workspaces, in the order
// the projects opened. The workspace of the design the window shows is the
// active one.
type editorWindow struct {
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
	// card is the workspace whose rail hover card is open.
	card *workspace
}

// appWindow is the window, nil while it is closed. Main thread only.
var appWindow *editorWindow

// tabKeyFor names the workspace a design opens in: its project's folder and
// name, or "" for a design outside every project, which has a workspace of
// its own.
func tabKeyFor(path string) (key, name string) {
	registered, err := projects.Load()
	if err != nil {
		return "", ""
	}
	if project := projects.ForDocument(registered, path); project != nil {
		return ble.CanonicalDocumentPath(project.Path), project.Name
	}
	// A design opened from the file manager brings its project into the app.
	root, ok := projects.RootOf(path)
	if !ok {
		return "", ""
	}
	registered, i, err := projects.Register(registered, filepath.Base(root), root)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "tabKeyFor", "editor", fmt.Errorf("editor: registering the project of %s: %w", path, err))
		return "", ""
	}
	return ble.CanonicalDocumentPath(registered[i].Path), registered[i].Name
}

// openAppWindow returns the window, opening it, with Home, when it is closed.
func openAppWindow() *editorWindow {
	if appWindow != nil {
		return appWindow
	}
	w := &editorWindow{dash: newDashboard()}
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
		// The view draws the title bar, naming the project and design shown.
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       titleBarHeight,
		TrafficLightPosition: &mygo.Point{X: 16, Y: (titleBarHeight - trafficLightSize) / 2},
	})
	appWindow = w
	w.win.OnClosed(func() {
		appWindow = nil
		w.prefs.agent.closed = true
		for _, s := range w.spaces {
			s.agent.stop()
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
			case ".ble", ".pen":
				if err := openDesignFile(app.activeProject(), p); err != nil {
					reportError(err)
				}
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
				app.dropImage(p, e.X, e.Y)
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
	inWindow(func() {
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
	})()
}

// titleBarHeight is the height of the title row on Home and of the editor's
// header. The window controls are centred in it, and being the same in both
// views they stay put when switching between them.
const titleBarHeight = 44

// trafficLightSize is the height the window controls are centred by, and
// trafficLightsRight the room they take when the window reports none.
const (
	trafficLightSize   = 12
	trafficLightsRight = 70
)

// titleBarPadding is the padding of a row in the title bar: clear of the
// window controls on the left, and of the window's own controls on the right.
func titleBarPadding() style.Attr {
	bar := ui.Current().TitleBar()
	return style.Dynamic(func() style.Attr {
		b := bar.Get()
		return style.Padding(0, b.Right+12, 0, max(b.Left, trafficLightsRight)+16)
	})
}

// titleBar is the window's title bar on Home and Settings, beside the window
// controls. An editor has the header in its place.
func (w *editorWindow) titleBar() {
	p := appPalette()
	ui.Row().Style(style.Width(style.Fill), style.Height(titleBarHeight), titleBarPadding(), style.Gap(6), style.Align(style.Center), style.Background(p.bg)).DragWindow().Children(func() {
		ui.Box().Style(style.Width(8), style.Height(8), style.Radius(2), style.Background(p.tertiary))
		components.Text("Blueline").Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
		components.Text("/").Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.tertiary))
		page := "Home"
		if w.settings {
			page = "Settings"
		}
		components.Text(page).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.muted), style.SingleLine(true), style.MinWidth(0))
	})
}

// projectKeys switch to the first nine projects on the rail, with ⌘.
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

// selected is the editor of the design mygo shows in the window, Home or not,
// nil while it has no design.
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
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorWindow.switchTo", "editor")
		path, err := projectDesignToOpen(s.key)
		update(w.win, func() {
			s.opening = false
			if err == nil {
				_, err = openProjectDesign(path)
			}
			if err != nil {
				reportError(err)
				return
			}
			w.leaveHome()
		})
	}()
}

// openProject shows the registered project p, adding it to the rail.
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
		if ble.CanonicalDocumentPath(p.Path) == key {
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
// its tab closes, and takes s off the rail once they are closed.
func (w *editorWindow) closeProject(s *workspace) {
	s.closing = true
	if len(s.tabs) == 0 {
		w.drop(s)
		return
	}
	for _, app := range slices.Clone(s.tabs) {
		app.doc.Close()
	}
}

// drop takes s off the rail and stops its agent.
func (w *editorWindow) drop(s *workspace) {
	s.agent.stop()
	w.spaces = slices.DeleteFunc(w.spaces, func(other *workspace) bool { return other == s })
	if w.card == s {
		w.card = nil
	}
}

// switchToIndex shows the project at position i of the rail, counting from 0.
func (w *editorWindow) switchToIndex(i int) {
	if i >= 0 && i < len(w.spaces) {
		w.switchTo(w.spaces[i])
	}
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

// title names the workspace on the rail: its project, or the design outside
// every project.
func (s *workspace) title() string {
	if s.key != "" || len(s.tabs) == 0 {
		return s.name
	}
	name := s.tabs[0].doc.State().Name
	return strings.TrimSuffix(name, filepath.Ext(name))
}

// remove drops the editor of a closed design and returns the neighbour that
// takes its place in the tab strip, nil when it was the workspace's last
// design. A project stays on the rail then, unless it is closing; a design
// outside every project leaves it.
func (s *workspace) remove(app *editorApp) *editorApp {
	i := slices.Index(s.tabs, app)
	if i < 0 {
		return nil
	}
	s.tabs = slices.Delete(s.tabs, i, i+1)
	if len(s.tabs) == 0 {
		s.last = nil
		letGoOfProject(s.key)
		if s.key == "" || s.closing {
			s.window.drop(s)
		}
		return nil
	}
	next := s.tabs[min(i, len(s.tabs)-1)]
	if s.last == app.doc {
		s.last = next.doc
	}
	return next
}

// allEditors are the editors of every open design.
func allEditors() []*editorApp {
	if appWindow == nil {
		return nil
	}
	var all []*editorApp
	for _, s := range appWindow.spaces {
		all = append(all, s.tabs...)
	}
	return all
}

// editorFor returns the editor w shows, or nil when w shows Home or is not
// the app window.
func editorFor(w *mygo.Window) *editorApp {
	if appWindow != nil && appWindow.win == w {
		return appWindow.editor()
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

// monogram is the two letters on a project's tile: the first two letters or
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
