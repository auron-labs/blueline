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
		{"dashboard", HarnessDashboard, []string{"Romlin", "Resume design", "romlin.lib.pen"}},
		{"editor", HarnessEditor, []string{"romlin.pen", "Romlin library", "LAYERS"}},
		{"agent", HarnessAgent, []string{"Conversation 1", "The Continue button now uses palette.accent.\nApplied as one undo step."}},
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
