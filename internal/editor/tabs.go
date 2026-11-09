package editor

// The designs of one project share a window's place on screen. mygo ties each
// document to a window of its own, so every design keeps one, but only the
// selected tab's window is shown: it takes the position and size of the one it
// replaces, and the others are hidden until selected.

import (
	"penpoc/internal/projects"
)

// tabSequence orders tab selections, so the most recently selected tab is
// shown again when the selected one closes.
var tabSequence int

// backgroundTabs makes designs opened while it is set (by an agent's tools)
// join their project's window without taking the selection from the tab the
// person is working in. Main thread only.
var backgroundTabs bool

// tabKeyFor names the tab group of a design: its project's folder, or "" for
// a design outside every project, which has a window of its own.
func tabKeyFor(path string) string {
	registered, err := projects.Load()
	if err != nil {
		return ""
	}
	if project := projectForDocument(registered, path); project != nil {
		return canonicalDocumentPath(project.Path)
	}
	return ""
}

// panel is the agent panel the window shows: the one shared by its tab group,
// so a running turn and the conversation follow the person between tabs.
func (a *editorApp) panel() *agentPanel {
	if a.sharedPanel != nil {
		return a.sharedPanel
	}
	return &a.agent
}

// tabPeers lists the other windows in a's tab group.
func (a *editorApp) tabPeers() []*editorApp {
	if a.tabKey == "" {
		return nil
	}
	var peers []*editorApp
	for _, other := range editorApps {
		if other != a && other.tabKey == a.tabKey {
			peers = append(peers, other)
		}
	}
	return peers
}

// selectTab shows a's window where the group's visible window is, and hides
// that one.
func (a *editorApp) selectTab() {
	if a.selecting {
		return
	}
	a.selecting = true
	defer func() { a.selecting = false }()
	var shown []*editorApp
	var current *editorApp // the selected tab, the one with the latest selection
	for _, peer := range a.tabPeers() {
		if !peer.win.IsVisible() {
			continue
		}
		shown = append(shown, peer)
		if current == nil || peer.tabOrder > current.tabOrder {
			current = peer
		}
	}
	if current != nil {
		a.win.SetBounds(current.win.Bounds())
		if current.win.IsMaximized() {
			a.win.Maximize()
		}
	}
	tabSequence++
	a.tabOrder = tabSequence
	disableWindowAnimation(a.win)
	a.win.Show()
	a.win.Focus()
	a.replacing = shown
}

// hideReplacedTabs hides the windows a replaced, once a has painted. Hiding
// them any earlier would show the desktop or a blank window between the two.
func (a *editorApp) hideReplacedTabs() {
	if len(a.replacing) == 0 {
		return
	}
	replaced := a.replacing
	a.replacing = nil
	a.win.Update(func() {
		for _, peer := range replaced {
			peer.win.Hide()
		}
	})
}

// tabFocused runs when a's window gains focus: if another tab is on screen and
// was not replaced by a, a takes its place.
func (a *editorApp) tabFocused() {
	for _, peer := range a.tabPeers() {
		if peer.win.IsVisible() && peer.tabOrder >= a.tabOrder {
			a.selectTab()
			return
		}
	}
}

// tabClosed shows the most recently selected tab of the group when the closed
// window was the one on screen.
func (a *editorApp) tabClosed() {
	var next *editorApp
	for _, peer := range a.tabPeers() {
		if peer.win.IsVisible() {
			return
		}
		if next == nil || peer.tabOrder > next.tabOrder {
			next = peer
		}
	}
	if next != nil {
		next.selectTab()
	}
}
