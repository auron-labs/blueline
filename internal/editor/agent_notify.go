package editor

// Native notifications bring the user back to the agent when the app is in the
// background: a question waiting for an answer, or a turn that has ended.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
)

// Seams for tests. appInBackground reports whether no Maquette window has
// focus; sendNotification shows a notification without blocking the caller.
var (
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

// notifyAgent runs on the UI thread. The ID is stable per panel, so a newer
// notification replaces the one it follows.
func (p *agentPanel) notifyAgent(title, body string) {
	if !appInBackground() {
		return
	}
	const maxBody = 160
	body = strings.Join(strings.Fields(body), " ")
	if r := []rune(body); len(r) > maxBody {
		body = string(r[:maxBody-1]) + "…"
	}
	sendNotification(fmt.Sprintf("agent-%p", p), title, body)
}
