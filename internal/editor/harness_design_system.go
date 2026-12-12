package editor

// Seeded design system catalogue states for the mygo-mcp development harness.

// HarnessDesignSystem builds the editor on the fixture design system's Colours:
// as it is with "", with its agent panel open with "agent", and searched with
// "search".
func HarnessDesignSystem(state string) func(fixtures string) (view func(), cleanup func(), err error) {
	return func(fixtures string) (func(), func(), error) {
		a, cleanup, err := newHarnessEditorOn(fixtures, "romlin.lib.ble")
		if err != nil {
			return nil, nil, err
		}
		a.catalogue.section = "Colours"
		switch state {
		case "agent":
			a.catalogue.agentOpen = true
			harnessAgentOptions(a.panel())
		case "search":
			a.catalogue.query = "action"
		}
		return inWindow(a.view), cleanup, nil
	}
}
