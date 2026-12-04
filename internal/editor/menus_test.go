package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestZoomMenuIsDrawnInTheWindowAndDismissesOnOutsideClick(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	if err := tt.Click("Zoom level"); err != nil {
		t.Fatal(err)
	}
	// A native menu's items are not among the window's texts.
	if !tt.HasText("Zoom to fit") {
		t.Fatalf("zoom menu should be drawn in the window, not native: texts %v", tt.Texts())
	}
	tt.ClickAt(700, 450)
	if tt.HasText("Zoom to fit") {
		t.Fatal("an outside click left the zoom menu open")
	}

	a.cv.zoom = 2
	if err := tt.Click("Zoom level"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Zoom to 100%"); err != nil {
		t.Fatal(err)
	}
	if a.cv.zoom != 1 || tt.HasText("Zoom to fit") {
		t.Fatalf("choosing Zoom to 100%% left zoom %v, menu open %v", a.cv.zoom, tt.HasText("Zoom to fit"))
	}
}

func TestCanvasThemeSelectSwitchesToDark(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	a.cv.Doc.Themes = map[string][]string{"mode": {"Light", "Dark"}}
	a.cv.InvalidateLayout()
	if err := tt.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Tokens"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Canvas theme mode"); err != nil {
		t.Fatal(err)
	}
	if tt.Menu() != nil {
		t.Fatal("canvas theme options should be drawn in the window, not native")
	}
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.Doc.DefaultTheme()["mode"]; got != "Dark" {
		t.Fatalf("canvas mode = %q, want Dark", got)
	}
	tt.Key(0, ui.KeyEscape)
}
