package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHarnessViewsRenderSeededContent(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	cases := []struct {
		name  string
		build func(string) (func(*ui.Context), func(), error)
		texts []string
	}{
		{"dashboard", HarnessDashboard, []string{"Romlin", "Resume design", "romlin.lib.mqt", "Missing fonts: Nonexistent Sans"}},
		{"editor", HarnessEditor, []string{"romlin.mqt", "Romlin library", "LAYERS"}},
		{"agent", HarnessAgent, []string{"Agent conversations", "Create the settings design with the Romlin system", "Save", "Model", "Effort"}},
		{"agent working", HarnessAgentWorking, []string{"Bind the card fills to palette tokens", "Get app state"}},
		{"agent permission", HarnessAgentPermission, []string{"The agent needs your OK", "Run rm -rf build", "Allow once", "Deny", "Always allow for this turn"}},
		{"agent delete", HarnessAgentDelete, []string{"Delete design", "Settings.mqt", "Allow once", "Deny"}},
		{"design check", HarnessChecks, []string{"DESIGN CHECK · 2", "Fill #f4f0fa matches $romlin:color.ink", "Bind to token"}},
		{"missing font", HarnessMissingFont, []string{"Nonexistent Sans is not installed. Showing the system font."}},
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
			tt := ui.NewTester(view, 1440, 900)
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
	tt := ui.NewTester(a.view, 1440, 900)
	undo := a.cv.WS.UndoDepth()

	if err := tt.Click("Bind to token"); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.Doc.Find("copied-ink").Props["fill"]; got != "$romlin:color.ink" {
		t.Errorf("fill = %v", got)
	}
	if got := a.cv.WS.UndoDepth() - undo; got != 1 {
		t.Errorf("bind added %d undo steps", got)
	}
	if !tt.HasText("DESIGN CHECK · 1") || tt.HasText("Bind to token") {
		t.Errorf("list after the fix: %v", tt.Texts())
	}
}

func TestHarnessMissingFontsSectionSelectsTheirLayers(t *testing.T) {
	if !fontAvailable("DejaVu Sans") {
		t.Skip("the harness fixtures use DejaVu Sans, which is not installed here, so other layers also count as missing a font")
	}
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
	tt := ui.NewTester(a.view, 1440, 900)
	if !tt.HasText("MISSING FONTS") || !tt.HasText("Nonexistent Sans · 1 layer") {
		t.Fatalf("section missing in %v", tt.Texts())
	}
	if err := tt.Click("Select layers"); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.SelectionNodes(); len(got) != 1 || got[0].Node.ID != missingFontNodeID {
		t.Errorf("selection %v", a.cv.Sel)
	}
}
