package editor

import (
	"testing"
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
	tt.ClickAt(pt(700, 450))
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
	settle(tt)
	if err := tt.Click("Theme mode: Light"); err != nil {
		t.Fatal(err)
	}
	if err := chooseItem(tt, "Dark"); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.Doc.DefaultTheme()["mode"]; got != "Dark" {
		t.Fatalf("canvas mode = %q, want Dark", got)
	}
}
