//go:build harness

package editor

// Seeded design system catalogue states for the mygo-mcp development harness.

// harnessDesignSystem builds the editor on the fixture design system's Colours:
// as it is with "", with its agent panel open with "agent", searched with
// "search", with a colour selected with "token", naming a new colour with
// "new-colour"; on Spacing and shape with a radius token selected with
// "spacing", on Typography or Components with a text style or component
// selected with "text-style" or "component", and on its Overview with
// "overview" or, editing the guidance, "guidance".
func harnessDesignSystem(state string) func(fixtures string) (view func(), cleanup func(), err error) {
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
		case "token":
			a.selectItem(kindToken, "color.action.primary")
		case "new-colour":
			a.selectItem(kindToken, "color.action.primary")
			a.startNewToken("color")
		case "spacing":
			a.catalogue.section = "Spacing and shape"
			a.selectItem(kindToken, "radius.md")
		case "text-style":
			a.catalogue.section = "Typography"
			a.selectItem(kindTextStyle, "body")
		case "component":
			a.catalogue.section = "Components"
			a.selectItem(kindComponent, "button-primary")
		case "overview":
			a.catalogue.section = "Overview"
		case "guidance":
			a.catalogue.section = "Overview"
			a.catalogue.editingGuidance = true
			a.catalogue.guidance = a.cv.Doc.DesignSystem().Overview
		}
		return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
	}
}
