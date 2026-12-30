//go:build harness

package editor

import (
	"testing"
)

func TestHarnessViewsRenderSeededContent(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	fixtures := map[string]HarnessFixture{}
	for _, f := range HarnessFixtures() {
		fixtures[f.Name] = f
	}
	cases := []struct {
		name  string
		texts []string
	}{
		{"Home", []string{"Projects", "blueline", "Agent running", "Unsaved changes", "Component libraries"}},
		{"Home first run", []string{"No projects yet", "Add project"}},
		{"Editor", []string{"Romlin library", "Layers"}},
		{"Design system", []string{"Catalogue", "Canvas", "Colours", "Import tokens"}},
		{"Design system agent", []string{"Edit this system with your agent"}},
		{"Design system search", []string{"Colours", "Components"}},
		{"Sidebar", []string{"openfactory", "OpenFactory", "Run detail", "feat/sidebar"}},
		{"Command palette", []string{"Open projects", "Current", "blueline", "Recent files", "tab to switch"}},
		{"Agent panel", []string{"Agent conversations", "Worked for 48s", "Save", "GPT-6.1-Sol · Default"}},
		{"Agent working", []string{"I'll check the project and its design system first.", "Editing the design", "Working for 4m 12s"}},
		{"Agent permission", []string{"Needs you", "go test ./internal/editor/...", "Allow", "Deny", "Allow for this turn"}},
		{"Agent delete", []string{"Delete design", "Settings.ble", "Allow", "Deny"}},
		{"Agent sidebar history", []string{"Conversations", "Today", "Earlier", "Home dashboard"}},
		{"Agent slash menu", []string{"Skills", "brand-voice", "Review", "Comments only", "Comments on 2 selected layers"}},
		{"Agent slash menu no match", []string{"No skills or passes match"}},
		{"Agent sidebar permission", []string{"Needs you"}},
		{"Agent sidebar permissions answered", []string{"Allowed for this turn", "gofmt -l ."}},
		{"Agent sidebar sub-agents", []string{"3 sub-agents", "2 running", "1 done", "Welcome screen", "Add camera permission card", "4 steps", "Editing Onboarding.ble"}},
		{"Agent sidebar sub-agent permission", []string{"Working", "Waiting for permission to edit Blueline.lib.ble", "Needs you", "Edit a file"}},
		{"Agent sidebar sub-agents done", []string{"Worked for 2m 14s", "First project screen did not finish"}},
		{"Agent model menu levels", []string{"Model", "Reasoning", "Extra high"}},
		{"Agent model menu models", []string{"Model", "Haiku 5.5"}},
		{"Assets components", []string{"Controls", "Icon button", "Primary", "Click to place, or drag onto the canvas"}},
		{"Assets tokens", []string{"Colours", "onAccent", "This design's variables", "Showing"}},
		{"Assets search", []string{"Sidebar tabs", "Active"}},
		{"Assets empty", []string{"No components yet", "Add starter kit"}},
		{"Design check", []string{"Missing tokens", "Not using tokens", "Spills past its frame", "Suggestions"}},
		{"Missing font", []string{"Nonexistent Sans is not installed. Showing the system font."}},
		{"Inspector instance", []string{"List row", "Overrides", "Reset all overrides", "Ignore auto layout"}},
		{"Fills", []string{"Select fill 1, #2F2A6B", "Select fill 2, Linear gradient", "Select fill 3, Image", "Add stop", "Add fill"}},
		{"Fills dragged", []string{"Select fill 2, Linear gradient"}},
		{"Image crop", []string{"Drag the image to move it, or a corner to scale it.", "Done"}},
		{"Image crop dragged", []string{"Reset crop"}},
		{"Effects", []string{"Select effect 1, Drop shadow", "Select effect 2, Background blur", "Effect radius", "Add effect"}},
		{"Icons", []string{"Search icons", "arrow-right", "arrow-up-right"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, ok := fixtures[tc.name]
			if !ok {
				t.Fatalf("no fixture named %q", tc.name)
			}
			view, cleanup, err := f.Build("../../fixtures")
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
