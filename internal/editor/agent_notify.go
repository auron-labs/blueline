package editor

// Native notifications and a Dock badge bring the user back to the agent when
// the app is in the background: a question waiting for an answer, or a turn
// that has ended.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
)

// Seams for tests. appInBackground reports whether no Blueline window has
// focus; sendNotification shows a notification without blocking the caller;
// setBadge shows a count on the app icon.
var (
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

// markUnseenReply flags the project for the rail when the person is not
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

// notifyAgent runs on the UI thread. The ID is stable per panel, so a newer
// notification replaces the one it follows.
func (p *agentPanel) notifyAgent(title, body string) {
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
	sendNotification(fmt.Sprintf("agent-%p", p), title, body)
}
