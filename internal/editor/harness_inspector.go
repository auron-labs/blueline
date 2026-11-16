package editor

// Seeded inspector, settings and shortcut views for the mygo-mcp development
// harness.

import (
	"blueline/internal/agent"

	"github.com/egoist/mygo/ui"
)

// HarnessInspector builds the editor with the right panel on one of its states:
// "design" has a frame selected and its sections but Layout folded, "project" is the Project tab and "settings"
// the editor settings.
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
			for _, title := range []string{"Appearance", "Fill", "Stroke", "Effects", "Selection colors"} {
				collapsedSections[title] = true
			}
		case "project":
			a.inspectorTab = "Project"
		case "settings":
			a.inspectorSettings = true
		}
		return a.view, cleanup, nil
	}
}

// HarnessSettings builds the Settings window's content with a discovered agent
// and a command line tool that needs updating.
func HarnessSettings() (view func(*ui.Context), cleanup func(), err error) {
	appPrefs.Appearance = "dark"
	s := &settingsWindow{}
	s.agent.providers = []agent.Provider{{Name: "Claude Agent ACP"}}
	s.agent.provider = "Claude Agent ACP"
	s.agent.options = agent.Options{DefaultModel: "sonnet", Models: []agent.Choice{{ID: "sonnet", Name: "Sonnet 5.5"}}}
	s.cli.checked = true
	s.cli.status = InstallStatus{State: Mismatched, Ours: "0.9.0", Theirs: "0.8.1"}
	return s.view, func() {}, nil
}

// HarnessShortcuts builds the keyboard shortcut window's content.
func HarnessShortcuts() (view func(*ui.Context), cleanup func(), err error) {
	appPrefs.Appearance = "dark"
	rows := shortcutRows(shortcutReference)
	return func(c *ui.Context) { shortcutsView(c, rows, func() {}) }, func() {}, nil
}
