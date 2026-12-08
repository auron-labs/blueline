package editor

import (
	"testing"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/ui"
)

// A click that takes a frame between its press and its release must still
// reach a button inside rebuilt content, which the press itself changes.
func TestRebuiltButtonClickSurvivesAFrameBetweenPressAndRelease(t *testing.T) {
	fired, label := 0, "Go"
	tt := newTester(func() {
		rebuilt(func() {
			components.Button(label, components.ButtonSecondary).OnClick(func() { fired++; label = "Went" })
		})
	}, 200, 100)
	defer tt.Close()
	r, ok := tt.Find("Go")
	if !ok {
		t.Fatalf("no button in %v", tt.Texts())
	}
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(at, 0)
	tt.Frame()
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if fired != 1 {
		t.Fatalf("clicked %d times, want 1", fired)
	}
	if !tt.HasText("Went") {
		t.Fatalf("the rebuilt content did not follow the click: %v", tt.Texts())
	}
}
