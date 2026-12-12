package editor

// Seeded inspector, settings and shortcut views for the mygo-mcp development
// harness.

import (
	"blueline/internal/agent"
	"path/filepath"
)

// HarnessInspector builds the editor with the right panel on one of its states:
// "design" is the Properties tab with a frame selected and its sections but
// Position and size and Auto layout folded, "issues" the Design tab, "project" the Project tab and
// "settings" the editor settings.
func HarnessInspector(state string) func(fixtures string) (view func(), cleanup func(), err error) {
	return func(fixtures string) (func(), func(), error) {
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
		case "settings":
			a.inspectorSettings = true
		}
		return inWindow(a.view), cleanup, nil
	}
}

// HarnessSettings builds the Settings page with a discovered agent
// and a command line tool that needs updating.
func HarnessSettings() (view func(), cleanup func(), err error) {
	appPrefs.Appearance = "dark"
	w := &editorWindow{dash: &dashboard{}, home: true, settings: true, shown: func() documentHandle { return nil }}
	w.prefs.agent.providers = []agent.Provider{{Name: "Claude Agent ACP"}}
	w.prefs.agent.provider = "Claude Agent ACP"
	w.prefs.agent.options = agent.Options{DefaultModel: "sonnet", Models: []agent.Choice{{ID: "sonnet", Name: "Sonnet 5.5"}}}
	w.dash.cli.checked = true
	w.dash.cli.status = InstallStatus{State: Mismatched, Ours: "0.9.0", Theirs: "0.8.1"}
	return w.view, func() {}, nil
}

// HarnessProjectSettings builds Home with a project's settings open.
func HarnessProjectSettings() (view func(), cleanup func(), err error) {
	appPrefs.Appearance = "dark"
	d := &dashboard{
		settings: true, settingsPath: filepath.Join(string(filepath.Separator), "Users", "you", "Code", "budgetfly"),
		projectName: "budgetfly", tracking: true, uiPaths: "src/components\nsrc/screens\nsrc/theme.ts",
		projectPrompt: "Amounts are in AUD with two decimals. Keep copy in sentence case and use the budgetfly system for every new screen.",
	}
	w := &editorWindow{dash: d, home: true, shown: func() documentHandle { return nil }}
	return w.view, func() {}, nil
}

// HarnessShortcuts builds the keyboard shortcut window's content.
func HarnessShortcuts() (view func(), cleanup func(), err error) {
	appPrefs.Appearance = "dark"
	rows := shortcutRows(shortcutReference())
	return func() { shortcutsView(rows, func() {}) }, func() {}, nil
}
