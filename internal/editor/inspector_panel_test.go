package editor

import "testing"

func TestInspectorTabsLeaveEditorSettings(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	a.inspectorTab, a.inspectorSettings = "Project", true
	settle(tt)
	if !tt.HasText("Editor settings") {
		t.Fatalf("settings hidden behind the Project tab: %v", tt.Texts())
	}
	if err := tt.Click("Project"); err != nil {
		t.Fatal(err)
	}
	if a.inspectorSettings || !tt.HasText("Project designs") {
		t.Fatalf("Project tab did not replace the settings: %v", tt.Texts())
	}
}
