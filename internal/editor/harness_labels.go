//go:build harness

package editor

import (
	"blueline/internal/ble"
	"strconv"
)

// harnessCanvasLabels builds two sections of screens and components seen at
// zoom.
func harnessCanvasLabels(zoom float64) func(fixtures string) (view func(), cleanup func(), err error) {
	return func(fixtures string) (func(), func(), error) {
		a, cleanup, err := newHarnessFillEditor(fixtures, harnessLabelsDocument, func(cv *canvas) {
			cv.zoom, cv.panX, cv.panY, cv.fitPending = zoom, 80, 110, false
		})
		if err != nil {
			return nil, nil, err
		}
		return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
	}
}

func harnessLabelsDocument(doc *ble.Document) {
	board := func(id, name string, reusable bool, x, y, w, h float64) {
		props := map[string]any{"name": name, "x": x, "y": y, "width": w, "height": h, "layout": "none", "fill": "#FFFFFF"}
		if reusable {
			props["reusable"] = true
		}
		doc.AddChild(nil, ble.NewNode(id, "frame", props))
	}
	section := func(id, name string, x, y, w, h float64, members ...any) {
		doc.AddChild(nil, ble.NewNode(id, ble.SectionType, map[string]any{
			"name": name, "x": x, "y": y, "width": w, "height": h,
			"blueline": map[string]any{"members": members},
		}))
	}
	board("states", "Agent feed / States", false, 0, 0, 800, 700)
	board("detail", "Agent feed / Run detail with every step expanded", false, 900, 0, 360, 700)
	for i, name := range []string{"Live bar", "Sub-agent lane", "Turn header", "Activity group"} {
		board("part-"+strconv.Itoa(i), "Agent feed / "+name, true, float64(330*i), 800, 280, 80)
	}
	section("feed", "Agent feed", -40, -80, 1350, 1000, "states", "detail", "part-0", "part-1", "part-2", "part-3")
	board("changed", "Concept / Open a changed design", false, 1500, 0, 1100, 700)
	section("open", "Open a changed design", 1460, -80, 1180, 820, "changed")
	board("toast", "Toast", true, 0, 1100, 280, 80)
}
