//go:build harness

package editor

// Seeded left-sidebar states for the mygo-mcp development harness.

import (
	"blueline/internal/ble"
	"fmt"
	"os"
	"path/filepath"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// harnessLayers builds the editor with a nested layer tree, a hidden layer and
// a selected layer.
func harnessLayers(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	doc := a.cv.Doc
	detail := ble.NewNode("detail", "frame", map[string]any{"name": "Detail", "x": 24., "y": 320., "width": 200., "height": 120.})
	doc.AddChild(doc.Find("screen"), detail)
	doc.AddChild(detail, ble.NewNode("resume-card", "rectangle", map[string]any{"name": "Resume card", "x": 8., "y": 8., "width": 80., "height": 40., "fill": "#f4f0fa"}))
	doc.AddChild(detail, ble.NewNode("note-spacing", "rectangle", map[string]any{"name": "Note: spacing", "x": 100., "y": 8., "width": 80., "height": 40., "enabled": false}))
	a.cv.InvalidateLayout()
	_ = a.cv.SelectByID([]string{"resume-card"})
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

// harnessComments builds the editor on the Comments tab with open and resolved
// comments and a layer selected. With composing set, a new comment is being
// written on it.
func harnessComments(composing bool) func(fixtures string) (view func(), cleanup func(), err error) {
	return func(fixtures string) (func(), func(), error) {
		a, cleanup, err := newHarnessEditor(fixtures)
		if err != nil {
			return nil, nil, err
		}
		cv := a.cv
		_ = cv.SelectByID([]string{"body-copy"})
		var firstErr error
		add := func(author string, text, node string) ble.Comment {
			c, err := cv.WS.AddComment(author, text, node, nil)
			if err != nil && firstErr == nil {
				firstErr = err
			}
			return c
		}
		add(ble.ByPerson, "The body copy should say how many games are in the library.", "body-copy")
		add(ble.ByAgent, "I used a literal colour for the card shadow; the system has no shadow token.", "play-card")
		add(ble.ByPerson, "Can we try the light mode for this screen?", "")
		old := add(ble.ByPerson, "Align the title with the cards.", "screen-title")
		if firstErr == nil {
			firstErr = cv.WS.SetCommentResolved(old.ID, true)
		}
		if firstErr != nil {
			cleanup()
			return nil, nil, firstErr
		}
		a.sidebarTab = "Comments"
		if composing {
			cv.startCommentDraft("body-copy", nil)
			cv.comments.draft.text = "Make the copy shorter."
		}
		return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
	}
}

// harnessAssets builds the left sidebar on its Assets tab with the project's
// own design system attached, in one state: "components", "tokens" or
// "search"; "empty" has no system and no components.
func harnessAssets(state string) func(string) (func(), func(), error) {
	return func(fixtures string) (func(), func(), error) {
		a, cleanup, err := newHarnessEditor(fixtures)
		if err != nil {
			return nil, nil, err
		}
		fail := func(err error) (func(), func(), error) {
			cleanup()
			return nil, nil, err
		}
		dir := filepath.Dir(a.nav.path)
		doc := ble.NewDocument()
		doc.SetDir(dir)
		a.cv, a.sidebarTab = a.cv.sh.newCanvas(doc), "Assets"
		if state != "empty" {
			data, err := os.ReadFile(filepath.Join(fixtures, "..", ".blueline", "Blueline.lib.ble")) //nolint:gosec // G304: reads a harness fixture file
			if err != nil {
				return fail(fmt.Errorf("read the Blueline system: %w", err))
			}
			system := filepath.Join(dir, "Blueline.lib.ble")
			if err := os.WriteFile(system, data, 0o644); err != nil { //nolint:gosec // G306: harness files are read by the spawned agent
				return fail(err)
			}
			if err := a.cv.WS.AttachDesignSystem(system); err != nil {
				return fail(err)
			}
		}
		switch state {
		case "components":
			for _, group := range []string{"Agent", "Editor shell", "Inspector", "Menus", ""} {
				a.assetsTab.flip("components:system:" + group)
			}
		case "tokens":
			a.assetsTab.tokens = true
			a.assetsTab.flip("tokens:colours:Accent")
		case "search":
			a.assetsTab.componentQuery = "tab"
		}
		view := inWindow(a.cv.sh.prefs, func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.sidebar() })
		})
		return view, cleanup, nil
	}
}
