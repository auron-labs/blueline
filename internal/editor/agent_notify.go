package editor

// Native notifications and a Dock badge bring the user back to the agent when
// the app is in the background: a question waiting for an answer, or a turn
// that has ended. Clicking a notification shows the agent it is about.

import (
	"blueline/internal/projects"
	"fmt"
	"os"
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

// Seams for tests. appInBackground reports whether no Blueline window has
// focus; sendNotification shows a notification without blocking the caller;
// setBadge shows a count on the app icon; raiseWindow brings the app window to
// the front.
var (
	raiseWindow      = func(w *editorWindow) { w.win.Show(); w.win.Focus() }
	setBadge         = mygo.App.SetBadgeCount
	appInBackground  = func() bool { return mygo.FocusedWindow() == nil }
	sendNotification = func(id, title, body string) {
		go func() {
			if !mygo.NotificationsSupported() {
				return
			}
			// Denied or failed notifications are not worth interrupting anyone for.
			_ = mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body}).Show()
		}()
	}
)

// unseenAgentAlerts counts the alerts raised since the app was last active. It
// is only touched on the UI thread.
var unseenAgentAlerts int

// clearAgentBadge removes the badge once the user is back in the app.
func clearAgentBadge() {
	if unseenAgentAlerts == 0 {
		return
	}
	unseenAgentAlerts = 0
	setBadge(0)
}

// markUnseenReply flags the project for the sidebar when the person is not
// looking at it: another project or Home is shown, or the app is in the
// background.
func (s *workspace) markUnseenReply() {
	if s == nil {
		return
	}
	if s.window.active() != s || s.window.home || appInBackground() {
		s.unseenReply = true
	}
}

// clearSeenReply clears the flag of the project the window shows once the
// app is active again.
func clearSeenReply() {
	if appWindow == nil || appWindow.home {
		return
	}
	if s := appWindow.active(); s != nil {
		s.unseenReply = false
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
	if !appInBackground() {
		return
	}
	unseenAgentAlerts++
	setBadge(unseenAgentAlerts)
	const maxBody = 160
	body = strings.Join(strings.Fields(body), " ")
	if r := []rune(body); len(r) > maxBody {
		body = string(r[:maxBody-1]) + "…"
	}
	sendNotification(a.notificationID(), title, body)
}

// openNotification runs on the UI thread when a notification is clicked: it
// brings the window to the front and shows the agent the notification is
// about, opening its project or design again when it was closed. What can no
// longer be opened leaves the window as it was.
func openNotification(id string) {
	w := openAppWindow()
	raiseWindow(w)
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
	if _, err := openProjectDesign(path); err != nil {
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
			a.catalogue.view = 1 // a design system's catalogue has no sidebar
		}
	}
}
