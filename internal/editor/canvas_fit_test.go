package editor

import (
	"blueline/internal/ble"
	"testing"
)

// A design opened empty fits the screens an agent adds out of sight, and
// leaves the view alone when they land where the person is looking.
func TestEmptyDesignFitsContentAddedLater(t *testing.T) {
	for name, c := range map[string]struct {
		x, y  float64
		moves bool
	}{
		"out of sight": {5296, 4177, true},
		"in view":      {0, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			before := appPrefs
			t.Cleanup(func() { appPrefs = before })
			s := newCanvas(ble.NewDocument())
			a := &editorApp{doc: &harnessDocument{}, cv: s}
			s.showLayers, s.showInspector = false, false
			tt := newTester(a.view, 1200, 800)
			settle(tt)
			zoom, panX, panY := s.zoom, s.panX, s.panY

			err := s.WS.EditSimple("Add screen", func(d *ble.Document) {
				d.AddChild(nil, ble.NewNode("screen", "frame", map[string]any{
					"name": "Overview", "layout": "none", "x": c.x, "y": c.y, "width": 1440., "height": 900.,
				}))
			})
			if err != nil {
				t.Fatal(err)
			}
			settle(tt)
			moved := s.zoom != zoom || s.panX != panX || s.panY != panY
			if moved != c.moves {
				t.Fatalf("view moved = %v, want %v (zoom %v, pan %v,%v)", moved, c.moves, s.zoom, s.panX, s.panY)
			}
			if box := s.scrRect(ble.Rect{X: c.x, Y: c.y, W: 1440, H: 900}); box.X+box.W <= 0 || box.Y+box.H <= 0 || float64(box.X) >= s.viewW || float64(box.Y) >= s.viewH {
				t.Fatalf("screen at %v is out of view %vx%v", box, s.viewW, s.viewH)
			}
		})
	}
}
