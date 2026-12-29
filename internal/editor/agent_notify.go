package editor

// Native notifications and a Dock badge bring the user back to the agent when
// the app is in the background: a question waiting for an answer, or a turn
// that has ended. Clicking a notification shows the agent it is about.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
)

// A notification's ID names what it is about: the project, or the design
// outside every project.
const (
	projectNotification = "agent-project:"
	designNotification  = "agent-design:"
)

// desktop is what the app asks of the operating system to get the person's
// attention, and the clipboard messages are copied to. Tests replace it.
type desktop struct {
	// inBackground reports whether no Blueline window has focus.
	inBackground func() bool
	// notify shows a notification without blocking the caller.
	notify func(id, title, body string)
	// raise brings the app window to the front.
	raise func(*editorWindow)
	// writeText puts text on the clipboard. Not c.WriteClipboard: on X11 that
	// does not replace data written through mygo.Clipboard (Copy as PNG /
	// HTML).
	writeText func(string)
}

func systemDesktop() desktop {
	return desktop{
		inBackground: func() bool { return mygo.FocusedWindow() == nil },
		notify: func(id, title, body string) {
			inBackground(nil, "desktop.notify", func() func() {
				if mygo.NotificationsSupported() {
					// Denied or failed notifications are not worth interrupting anyone for.
					_ = mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body}).Show()
				}
				return nil
			})
		},
		raise:     func(w *editorWindow) { w.win.Show(); w.win.Focus() },
		writeText: mygo.Clipboard.WriteText,
	}
}

// watchActivation clears the badge, the shown project's flag and the shown
// design's mark when the person comes back to the app. Only macOS reports the
// app becoming active; Windows and Linux report just the window that gains
// focus.
func (sh *shell) watchActivation() (off func()) {
	seen := func() {
		sh.clearAgentBadge()
		sh.clearSeenReply()
	}
	offActive := mygo.App.OnDidBecomeActive(seen)
	offCreated := mygo.App.OnWindowCreated(func(w *mygo.Window) { w.OnFocus(seen) })
	return func() {
		offActive()
		offCreated()
	}
}

// clearAgentBadge removes the badge once the user is back in the app.
func (sh *shell) clearAgentBadge() {
	if sh.unseenAlerts == 0 {
		return
	}
	sh.unseenAlerts = 0
	mygo.App.SetBadgeCount(0)
}

// markUnseenReply flags the project for the sidebar when the person is not
// looking at it: another project or Home is shown, or the app is in the
// background.
func (s *workspace) markUnseenReply() {
	if s == nil {
		return
	}
	if s.window.active() != s || s.window.home || s.window.sh.desktop.inBackground() {
		s.unseenReply = true
	}
}

// clearSeenReply clears the flag of the project the window shows, and the
// mark of its design, once the app is active again.
func (sh *shell) clearSeenReply() {
	if sh.window == nil || sh.window.home {
		return
	}
	if s := sh.window.active(); s != nil {
		s.unseenReply = false
	}
	sh.window.clearSeenChange()
	sh.refreshViews()
}

// markUnseenChanges marks the changed designs for the sidebar, leaving out the
// one the person is looking at.
func (s *workspace) markUnseenChanges(changes []toolhost.Change) {
	if s == nil {
		return
	}
	shown := ""
	if app := s.window.editor(); app != nil && !s.window.sh.desktop.inBackground() {
		shown = app.canonicalPath()
	}
	for _, change := range changes {
		path := docpath.Canonical(change.Path)
		if path == shown {
			continue
		}
		if s.unseenChanges == nil {
			s.unseenChanges = map[string]bool{}
		}
		s.unseenChanges[path] = true
	}
}

// unseenChange reports whether the design at path has a change the person has
// not viewed.
func (s *workspace) unseenChange(path string) bool {
	return len(s.unseenChanges) > 0 && s.unseenChanges[docpath.Canonical(path)]
}

// clearSeenChange clears the mark of the design the window shows.
func (w *editorWindow) clearSeenChange() {
	if app := w.editor(); app != nil {
		delete(app.space.unseenChanges, app.canonicalPath())
	}
}

// moveUnseenChanges keeps the marks of a design file, or of the designs in a
// folder, as it moves from one path to another.
func (s *workspace) moveUnseenChanges(from, to string) {
	from, to = docpath.Canonical(from), docpath.Canonical(to)
	for path := range maps.Clone(s.unseenChanges) {
		rest, ok := strings.CutPrefix(path, from)
		if !ok || rest != "" && !strings.HasPrefix(rest, string(filepath.Separator)) {
			continue
		}
		delete(s.unseenChanges, path)
		s.unseenChanges[to+rest] = true
	}
}

// notificationID is stable per agent panel, so a newer notification replaces
// the one it follows. It carries what a click opens rather than a lookup key,
// since a click can arrive after the app was launched again.
func (a *editorApp) notificationID() string {
	switch {
	case a.space != nil && a.space.key != "":
		return projectNotification + a.space.key
	case a.doc != nil && a.doc.Path() != "":
		return designNotification + a.doc.Path()
	}
	return fmt.Sprintf("agent-%p", a.panel()) // unsaved: there is nothing to reopen
}

// notifyAgent runs on the UI thread.
func (a *editorApp) notifyAgent(title, body string) {
	sh := a.cv.sh
	if !sh.desktop.inBackground() {
		return
	}
	sh.unseenAlerts++
	mygo.App.SetBadgeCount(sh.unseenAlerts)
	const maxBody = 160
	body = textfmt.Truncate(strings.Join(strings.Fields(body), " "), maxBody-1)
	sh.desktop.notify(a.notificationID(), title, body)
}

// openNotification runs on the UI thread when a notification is clicked: it
// brings the window to the front and shows the agent the notification is
// about, opening its project or design again when it was closed. What can no
// longer be opened leaves the window as it was.
func (sh *shell) openNotification(id string) {
	w := sh.openWindow()
	sh.desktop.raise(w)
	for _, s := range w.spaces {
		// A project stays in the sidebar without open designs.
		if s.key != "" && id == projectNotification+s.key {
			w.showAgent(s)
			return
		}
		if slices.ContainsFunc(s.editors, func(a *editorApp) bool { return a.notificationID() == id }) {
			w.showAgent(s)
			return
		}
	}
	if key, ok := strings.CutPrefix(id, projectNotification); ok {
		w.openNotifiedProject(key)
		return
	}
	path, ok := strings.CutPrefix(id, designNotification)
	if !ok {
		return
	}
	if _, err := os.Stat(path); err != nil {
		return
	}
	if _, err := sh.openProjectDesign(path); err != nil {
		reportError(err)
		return
	}
	w.leaveHome()
}

// openNotifiedProject opens the registered project at key, if its designs are
// still there. A project just opened shows its agent.
func (w *editorWindow) openNotifiedProject(key string) {
	registered, err := projects.Load()
	if err != nil {
		reportError(err)
		return
	}
	i := slices.IndexFunc(registered, func(p projects.Project) bool { return canonicalProject(p) == key })
	if i < 0 {
		return
	}
	if info, err := os.Stat(projects.DesignDir(registered[i].Path)); err != nil || !info.IsDir() {
		return
	}
	w.openProject(registered[i])
}

// showAgent shows the open project s with its agent panel, whichever panel or
// view its design was left on.
func (w *editorWindow) showAgent(s *workspace) {
	w.switchTo(s)
	for _, a := range s.editors {
		if a.doc == s.last {
			a.sidebarTab, a.cv.showLayers = "Agent", true
			a.catalogue.agentOpen = true
		}
	}
}
