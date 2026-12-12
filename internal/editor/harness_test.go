package editor

import (
	"testing"
)

func TestHarnessViewsRenderSeededContent(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	cases := []struct {
		name  string
		build func(string) (func(), func(), error)
		texts []string
	}{
		{"home", HarnessHome, []string{"Projects", "blueline", "Agent running", "Unsaved changes", "Component libraries"}},
		{"home first run", HarnessHomeFirstRun, []string{"No projects yet", "Add project"}},
		{"editor", HarnessEditor, []string{"Romlin library", "Layers"}},
		{"design system", HarnessDesignSystem(""), []string{"Catalogue", "Canvas", "Colours", "Import tokens"}},
		{"design system agent", HarnessDesignSystem("agent"), []string{"Edit this system with your agent"}},
		{"design system search", HarnessDesignSystem("search"), []string{"Colours", "Components"}},
		{"sidebar", HarnessSidebar, []string{"openfactory", "OpenFactory", "Run detail", "feat/sidebar"}},
		{"command palette", HarnessCommandPalette, []string{"Open projects", "Current", "blueline", "Recent files", "tab to switch"}},
		{"agent", HarnessAgent, []string{"Agent conversations", "Worked for 48s", "Save", "GPT-6.1-Sol · Default"}},
		{"agent working", HarnessAgentWorking, []string{"Bind the card fills to palette tokens", "Editing the design", "Step 4"}},
		{"agent permission", HarnessAgentPermission, []string{"Needs you", "go test ./internal/editor/...", "Allow", "Deny", "Allow for this turn"}},
		{"agent delete", HarnessAgentDelete, []string{"Delete design", "Settings.ble", "Allow", "Deny"}},
		{"agent sidebar history", HarnessAgentSidebar("history"), []string{"Conversations", "Today", "Earlier", "Home dashboard"}},
		{"agent slash menu", HarnessAgentSidebar("skills"), []string{"Skills", "brand-voice", "Review", "Comments only", "Comments on 2 selected layers"}},
		{"agent slash menu no match", HarnessAgentSidebar("skills-none"), []string{"No skills or passes match"}},
		{"agent sidebar permission", HarnessAgentSidebar("permission"), []string{"Needs you"}},
		{"agent sidebar permissions answered", HarnessAgentSidebar("permission-done"), []string{"Allowed for this turn", "gofmt -l ."}},
		{"agent sidebar sub-agents", HarnessAgentSidebar("subagents"), []string{"3 sub-agents", "2 running", "1 done", "Welcome screen", "Add camera permission card", "4 steps", "Editing Onboarding.ble", "Label each screen"}},
		{"agent sidebar sub-agent permission", HarnessAgentSidebar("subagent-permission"), []string{"Working", "Waiting for permission to edit Blueline.lib.ble", "Needs you", "Edit a file"}},
		{"agent sidebar sub-agents done", HarnessAgentSidebar("subagents-done"), []string{"Worked for 2m 14s", "First project screen did not finish"}},
		{"agent model menu", HarnessAgentSidebar("levels"), []string{"Model", "Reasoning", "Extra high"}},
		{"agent model menu models only", HarnessAgentSidebar("models"), []string{"Model", "Haiku 5.5"}},
		{"assets components", HarnessAssets("components"), []string{"Controls", "Icon button", "Primary", "Click to place, or drag onto the canvas"}},
		{"assets tokens", HarnessAssets("tokens"), []string{"Colours", "onAccent", "This design's variables", "Showing"}},
		{"assets search", HarnessAssets("search"), []string{"Sidebar tabs", "Active"}},
		{"assets empty", HarnessAssets("empty"), []string{"No components yet", "Add starter kit"}},
		{"design check", HarnessChecks, []string{"Missing tokens", "Not using tokens", "Spills past its frame", "Suggestions"}},
		{"missing font", HarnessMissingFont, []string{"Nonexistent Sans is not installed. Showing the system font."}},
		{"inspector instance", HarnessInspector("instance"), []string{"List row", "Overrides", "Reset all overrides", "Ignore auto layout"}},
		{"fills", HarnessFills, []string{"Select fill 1, #2F2A6B", "Select fill 2, Linear gradient", "Select fill 3, Image", "Add stop", "Add fill"}},
		{"fills dragged", HarnessFillsDragged, []string{"Select fill 2, Linear gradient"}},
		{"image crop", HarnessImageCrop, []string{"Drag the image to move it, or a corner to scale it.", "Done"}},
		{"image crop dragged", HarnessImageCropDragged, []string{"Reset crop"}},
		{"effects", HarnessEffects, []string{"Select effect 1, Drop shadow", "Select effect 2, Background blur", "Effect radius", "Add effect"}},
		{"icons", HarnessIcons, []string{"Search icons", "arrow-right", "arrow-up-right"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view, cleanup, err := tc.build("../../fixtures")
			if err != nil {
				t.Fatal(err)
			}
			defer cleanup()
			tt := newTester(view, 1440, 900)
			for _, text := range tc.texts {
				if !tt.HasText(text) {
					t.Errorf("missing %q in %v", text, tt.Texts())
				}
			}
		})
	}
}

func TestHarnessDesignCheckBindsFromTheInspector(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	seedCheckFindings(a.cv.Doc)
	a.cv.InvalidateLayout()
	a.inspectorTab = "Design"
	tt := newTester(a.view, 1440, 900)
	undo := a.cv.WS.UndoDepth()

	if err := tt.Click("Bind 1 value to its token"); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.Doc.Find("copied-ink").Value("fill"); got != "$romlin:color.ink" {
		t.Errorf("fill = %v", got)
	}
	if got := a.cv.WS.UndoDepth() - undo; got != 1 {
		t.Errorf("bind added %d undo steps", got)
	}
	if tt.HasText("Not using tokens") {
		t.Errorf("list after the fix: %v", tt.Texts())
	}
}

func TestHarnessMissingFontsSectionSelectsTheirLayers(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	addMissingFontText(a.cv.Doc)
	a.cv.InvalidateLayout()
	tt := newTester(a.view, 1440, 900)
	if !tt.HasText("Missing fonts") || !tt.HasText("Nonexistent Sans · 1 layer") {
		t.Fatalf("section missing in %v", tt.Texts())
	}
	if err := tt.Click("Select layers"); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.SelectionNodes(); len(got) != 1 || got[0].Node.ID != missingFontNodeID {
		t.Errorf("selection %v", a.cv.Sel)
	}
}
