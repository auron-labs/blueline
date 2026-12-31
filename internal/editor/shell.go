package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"context"

	"github.com/auron-labs/mygo"
)

// shell is the running app: what its window and every design open in it
// share. Run makes the one the app uses; tests and the harness make their own,
// which have no document service.
type shell struct {
	prefs *prefs
	docs  *mygo.Documents[*ble.Document]
	// tools serve agents' tool calls on the designs open in the window.
	tools *toolhost.Host
	// window is the app window, nil while it is closed. Main thread only.
	window *editorWindow
	// shortcutsWin is the keyboard shortcut reference, nil until it opens.
	shortcutsWin *mygo.Window
	desktop      desktop
	// runAgent runs one turn of a local agent.
	runAgent func(ctx context.Context, provider agent.Provider, req agent.Request) (string, error)
	// folded holds the titles of the inspector sections that are folded;
	// every design's inspector shares it. Main thread only.
	folded map[string]bool
	// unseenAlerts counts the agent alerts raised since the app was last
	// active. Main thread only.
	unseenAlerts int
	// designs are the designs open in canvases, for mygo to save.
	designs designTexts
	// holds are the projects the window holds.
	holds  projectHolds
	socket toolSocket
	// notice is a problem found before the window opened that the person
	// should know about, shown on Home and in each design's status message.
	notice string
}

// newShell is an app with the default preferences, kept in memory.
func newShell() *shell { return newShellWith(loadPrefs("")) }

func newShellWith(prefs *prefs) *shell {
	sh := &shell{prefs: prefs, desktop: systemDesktop(), runAgent: runAgent, folded: map[string]bool{"Selection colours": true}}
	sh.tools = toolhost.NewHost(sh)
	return sh
}

// newCanvas makes the canvas of doc in the app.
func (sh *shell) newCanvas(doc *ble.Document) *canvas { return canvasOn(sh, session.New(doc)) }

// allEditors are the editors of every open design.
func (sh *shell) allEditors() []*editorApp {
	if sh.window == nil {
		return nil
	}
	var all []*editorApp
	for _, s := range sh.window.spaces {
		all = append(all, s.editors...)
	}
	return all
}

// editorFor returns the editor w shows, or nil when w shows Home or is not
// the app window.
func (sh *shell) editorFor(w *mygo.Window) *editorApp {
	if sh.window != nil && sh.window.win == w {
		return sh.window.editor()
	}
	return nil
}

// documents lists the open designs. A shell that has not run, as in tests
// and the harness, has none.
func (sh *shell) documents() []*mygo.Document[*ble.Document] {
	if sh.docs == nil {
		return nil
	}
	return sh.docs.Documents()
}
