package editor

import (
	"blueline/internal/ble"
	"slices"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func labelsCanvas(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"states","type":"frame","name":"Agent feed / States","x":40,"y":120,"width":400,"height":600},
		{"id":"long","type":"frame","name":"Agent feed / Every failure the run can report","x":600,"y":120,"width":100,"height":600},
		{"id":"under","type":"frame","name":"Underneath","x":40,"y":120,"width":400,"height":600},
		{"id":"bar","type":"frame","reusable":true,"name":"Agent feed / Live bar","x":40,"y":800,"width":300,"height":60},
		{"id":"turn","type":"frame","reusable":true,"name":"Agent feed / Turn header","x":600,"y":800,"width":300,"height":60},
		{"id":"loose","type":"frame","reusable":true,"name":"Toast","x":2000,"y":800,"width":300,"height":60},
		{"id":"sec","type":"section","name":"Agent feed","x":0,"y":40,"width":1000,"height":900,
			"blueline":{"members":["states","long","under","bar","turn"]}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cv := newCanvas(doc)
	cv.panX, cv.panY = 20, 60
	return cv
}

func labelTexts(cv *canvas) []string {
	labels := cv.canvasLabels(ui.Rect{W: 4000, H: 2000}, newCanvasInk())
	texts := make([]string, 0, len(labels))
	for _, l := range labels {
		texts = append(texts, l.text)
	}
	return texts
}

func TestCanvasNamesLayersByZoom(t *testing.T) {
	cv := labelsCanvas(t)
	for _, tc := range []struct {
		zoom float64
		want []string // one ending in "…" is the start of a name cut short
	}{
		// Only sections are titled.
		{0.1, []string{"Agent feed"}},
		// Screens whose names fit, and components counted by section.
		{0.25, []string{"Agent feed", "States", "◆ 2 components", "◆ 1 component"}},
		// Every name, without the section's; "Underneath" would cover "States".
		{1, []string{"Agent feed", "States", "Every…", "◆ Live bar", "◆ Turn header", "◆ Toast"}},
	} {
		cv.zoom = tc.zoom
		matches := func(got, want string) bool {
			start, cut := strings.CutSuffix(want, "…")
			return got == want || cut && strings.HasPrefix(got, start) && strings.HasSuffix(got, "…")
		}
		if got := labelTexts(cv); !slices.EqualFunc(got, tc.want, matches) {
			t.Errorf("zoom %v: labels %q, want %q", tc.zoom, got, tc.want)
		}
	}
}

func TestCanvasAlwaysNamesTheSelectionAndTheHoveredLayer(t *testing.T) {
	cv := labelsCanvas(t)
	cv.zoom = 0.1
	cv.Sel, cv.layerHover = []string{"under"}, "bar"
	got := labelTexts(cv)
	for _, want := range []string{"Underneath", "◆ Live bar"} {
		if !slices.Contains(got, want) {
			t.Errorf("labels %q lack %q", got, want)
		}
	}
}

func TestCanvasKeepsTheChangedMarkWithItsScreen(t *testing.T) {
	cv := labelsCanvas(t)
	cv.zoom = 1
	cv.outlineChanged([]string{"states"})
	if got := labelTexts(cv); !slices.Contains(got, changedWord) || !slices.Contains(got, "States") {
		t.Errorf("labels %q, want the screen's name beside %q", got, changedWord)
	}
}

func TestCanvasNamesOfSeveralSelectedLayersDoNotOverlap(t *testing.T) {
	cv := labelsCanvas(t)
	cv.zoom = 1
	cv.Sel = []string{"states", "under"} // one on top of the other
	got := labelTexts(cv)
	if !slices.Contains(got, "States") || slices.Contains(got, "Underneath") {
		t.Errorf("labels %q, want only the first of the two names", got)
	}
}

func TestPressesGoToTheSectionTitleAsDrawn(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"shot","type":"frame","name":"Shot","x":40,"y":120,"width":4000,"height":3000},
		{"id":"under","type":"section","name":"Left out","x":0,"y":40,"width":4080,"height":3120},
		{"id":"top","type":"section","name":"Drawn","x":0,"y":40,"width":4080,"height":3120,
			"blueline":{"members":["shot"]}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cv := newCanvas(doc)
	cv.viewW, cv.viewH = 800, 600
	cv.zoom, cv.panX, cv.panY = 0.05, 100, 100 // the title reaches down over the screen
	title := cv.sectionLabel(doc.Section("top")).at
	at := ble.Point{X: float64(title.X) + 4, Y: float64(title.Y+title.H) - 2}
	if cv.hit(cv.toDoc(at)) == nil {
		t.Fatal("no screen under the title")
	}
	cv.press(at, ui.InputEvent{Clicks: 1})
	cv.drop(at, ui.InputEvent{})
	if !slices.Equal(cv.Sel, []string{"top"}) {
		t.Errorf("selected %q, want the titled section", cv.Sel)
	}
	// Past the drawn title, where the longer one left out would reach.
	cv.Sel = nil
	long := cv.sectionLabel(doc.Section("under")).at
	if long.W <= title.W {
		t.Fatalf("left-out title %v not wider than %v", long.W, title.W)
	}
	if n := cv.titleAt(ble.Point{X: float64(long.X+long.W) - 1, Y: float64(long.Y) + 4}); n != nil {
		t.Errorf("a title left out takes presses: %q", n.Name())
	}
}
