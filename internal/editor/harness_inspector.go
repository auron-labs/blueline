//go:build harness

package editor

// Seeded inspector, settings and shortcut views for the mygo-mcp development
// harness.

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"path/filepath"
)

// harnessInspector builds the editor with the right panel on one of its states:
// "design" is the Properties tab with a frame selected, "instance" the same tab
// with a component instance that overrides its layers, "issues" the Design tab,
// "project" the Project tab and "settings" the editor settings. "nothing" is the
// Properties tab with nothing selected, "unlinked" the same with no design
// system and "switch" with a change of system awaiting confirmation.
func harnessInspector(state string) func(fixtures string) (view func(), cleanup func(), err error) {
	return func(fixtures string) (func(), func(), error) {
		a, cleanup, err := newHarnessEditor(fixtures)
		if err != nil {
			return nil, nil, err
		}
		switch state {
		case "design":
			_ = a.cv.SelectByID([]string{"screen"})
		case "instance":
			seedInstance(a.cv.Doc)
			a.cv.InvalidateLayout()
			_ = a.cv.SelectByID([]string{"list-instance"})
		case "issues":
			seedCheckFindings(a.cv.Doc)
			a.cv.InvalidateLayout()
			a.inspectorTab = "Design"
		case "project":
			a.inspectorTab = "Project"
		case "settings":
			a.inspectorSettings = true
		case "unlinked":
			a.detachDesignSystem()
		case "switch":
			a.useDesignSystem(systemChoice{look: "Switchboard"})
		}
		return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
	}
}

// seedInstance adds a component and, in an auto layout frame, an instance of it
// with its text changed and a layer hidden.
func seedInstance(doc *ble.Document) {
	row := ble.NewNode("list-row", "frame", map[string]any{
		"name": "List row", "reusable": true, "x": -700., "y": 0., "width": 280., "height": 48.,
		"layout": "horizontal", "alignItems": "center", "gap": 8., "padding": 12., "fill": "#242031",
	})
	row.AppendChild(ble.NewNode("row-title", "text", map[string]any{"name": "Title", "content": "Library", "fill": "#f4f0fa"}))
	row.AppendChild(ble.NewNode("row-badge", "rectangle", map[string]any{"name": "Badge", "width": 24., "height": 16., "fill": "#8b7cf6"}))
	doc.AddChild(nil, row)
	list := ble.NewNode("list", "frame", map[string]any{
		"name": "Body", "x": -700., "y": 80., "width": 312., "height": 200., "layout": "vertical", "padding": 16.,
	})
	list.AppendChild(ble.NewNode("list-instance", "ref", map[string]any{
		"name": "Sidebar row", "ref": "list-row", "width": "fill_container",
		"descendants": map[string]any{
			"row-title": map[string]any{"content": "Recently played"},
			"row-badge": map[string]any{"enabled": false},
		},
	}))
	doc.AddChild(nil, list)
}

// harnessSettings builds the Settings page with a discovered agent
// and a command line tool that needs updating.
func harnessSettings(string) (view func(), cleanup func(), err error) {
	sh := harnessShell()
	w := &editorWindow{sh: sh, dash: &dashboard{sh: sh}, home: true, settings: true, shown: func() documentHandle { return nil }}
	w.prefs.agent.providers = []agent.Provider{{Name: "Claude Agent ACP"}}
	w.prefs.agent.provider = "Claude Agent ACP"
	w.prefs.agent.options = agent.Options{DefaultModel: "sonnet", Models: []agent.Choice{{ID: "sonnet", Name: "Sonnet 5.5"}}}
	w.dash.cli.checked = true
	w.dash.cli.status = InstallStatus{State: Mismatched, Ours: "blueline-cli 0.4.0", Theirs: "blueline-cli 0.1.0"}
	return w.view, func() {}, nil
}

// harnessProjectSettings builds Home with a project's settings open.
func harnessProjectSettings(string) (view func(), cleanup func(), err error) {
	sh := harnessShell()
	d := &dashboard{
		sh: sh, settings: true, settingsPath: filepath.Join(string(filepath.Separator), "Users", "you", "Code", "budgetfly"),
		projectName: "budgetfly", tracking: true, uiPaths: "src/components\nsrc/screens\nsrc/theme.ts",
		projectPrompt: "Amounts are in AUD with two decimals. Keep copy in sentence case and use the budgetfly system for every new screen.",
	}
	w := &editorWindow{sh: sh, dash: d, home: true, shown: func() documentHandle { return nil }}
	return w.view, func() {}, nil
}

// harnessShortcuts builds the keyboard shortcut window's content.
func harnessShortcuts(string) (view func(), cleanup func(), err error) {
	sh := harnessShell()
	rows := shortcutRows(sh.prefs.shortcutReference())
	return func() { shortcutsView(sh.prefs.Appearance, rows, func() {}) }, func() {}, nil
}
