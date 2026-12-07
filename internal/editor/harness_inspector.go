package editor

// Seeded inspector, settings and shortcut views for the mygo-mcp development
// harness.

import (
	"blueline/internal/agent"
	"blueline/internal/todos"

	"github.com/auron-labs/mygo/ui"
)

// HarnessInspector builds the editor with the right panel on one of its states:
// "design" is the Properties tab with a frame selected and its sections but
// Position and size and Auto layout folded, "issues" the Design tab, "project" the Project tab, "todos" the
// To Dos tab with a few tasks and "settings" the editor settings.
func HarnessInspector(state string) func(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	return func(fixtures string) (func(*ui.Context), func(), error) {
		a, cleanup, err := newHarnessEditor(fixtures)
		if err != nil {
			return nil, nil, err
		}
		switch state {
		case "design":
			a.cv.selectNodes([]string{"screen"})
			// The fold state is process-wide, so serve this fixture on its own.
			for _, title := range []string{"Appearance", "Fill & stroke", "Metadata", "Effects", "Selection colors"} {
				collapsedSections[title] = true
			}
		case "issues":
			seedCheckFindings(a.cv.Doc)
			a.cv.InvalidateLayout()
			a.inspectorTab = "Design"
		case "project":
			a.inspectorTab = "Project"
		case "todos":
			a.inspectorTab = "To Dos"
			for _, task := range [][2]string{{"Replace placeholder hero image", "Home · Hero"}, {"Confirm empty state copy", "Project · Sidebar"}, {"Add dark mode variant", "Settings"}, {"Align toolbar spacing", "Editor window"}} {
				added, err := todos.Add(a.nav.current.Path, task[0], task[1])
				if err != nil {
					cleanup()
					return nil, nil, err
				}
				if added.ID == "t4" {
					done := true
					if _, err := todos.Update(a.nav.current.Path, added.ID, todos.Change{Done: &done}); err != nil {
						cleanup()
						return nil, nil, err
					}
				}
			}
		case "settings":
			a.inspectorSettings = true
		}
		return a.view, cleanup, nil
	}
}

// HarnessSettings builds the Settings page with a discovered agent
// and a command line tool that needs updating.
func HarnessSettings() (view func(*ui.Context), cleanup func(), err error) {
	appPrefs.Appearance = "dark"
	w := &editorWindow{dash: &dashboard{}, home: true, settings: true}
	w.prefs.agent.providers = []agent.Provider{{Name: "Claude Agent ACP"}}
	w.prefs.agent.provider = "Claude Agent ACP"
	w.prefs.agent.options = agent.Options{DefaultModel: "sonnet", Models: []agent.Choice{{ID: "sonnet", Name: "Sonnet 5.5"}}}
	w.dash.cli.checked = true
	w.dash.cli.status = InstallStatus{State: Mismatched, Ours: "0.9.0", Theirs: "0.8.1"}
	return func(c *ui.Context) { applyAppearance(c); w.settingsView(c) }, func() {}, nil
}

// HarnessShortcuts builds the keyboard shortcut window's content.
func HarnessShortcuts() (view func(*ui.Context), cleanup func(), err error) {
	appPrefs.Appearance = "dark"
	rows := shortcutRows(shortcutReference())
	return func(c *ui.Context) { shortcutsView(c, rows, func() {}) }, func() {}, nil
}
