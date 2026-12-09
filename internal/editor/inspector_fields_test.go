package editor

import (
	"testing"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func TestNumberCellAppliesTypedValuesInRangeAndSteps(t *testing.T) {
	value := 5.0
	tt := newTester(func() {
		applyAppearance()
		ui.Column().Style(s.Width(240)).Children(func() {
			fieldRow(func() {
				numberCell("n", "Amount", func() float64 { return value }, func(v float64) { value = v }, numberOptions{Name: "Amount field", Hi: 10, Step: 2}, nil)
			})
		})
	}, 300, 80)
	typeInto(t, tt, "Amount field", "7")
	if value != 7 {
		t.Fatalf("typed 7: value = %v", value)
	}
	typeInto(t, tt, "Amount field", "70")
	if value != 7 {
		t.Fatalf("typed an out-of-range 70: value = %v, want it left at 7", value)
	}
	typeInto(t, tt, "Amount field", "7")
	tt.Key(0, ui.KeyUp)
	settle(tt)
	if value != 9 {
		t.Fatalf("Up arrow: value = %v, want 9", value)
	}
	tt.Key(0, ui.KeyUp)
	settle(tt)
	if value != 10 {
		t.Fatalf("Up arrow at the limit: value = %v, want 10", value)
	}
}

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
