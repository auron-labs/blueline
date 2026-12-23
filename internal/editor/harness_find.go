//go:build harness

package editor

import (
	"blueline/internal/ble"
	"strconv"
)

// harnessFind builds three screens with find open on them and its matches
// listed.
func harnessFind(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessFindDocument, func(cv *canvas) {
		cv.zoom, cv.panX, cv.panY = 0.8, 72, 110
		cv.find = findState{open: true, listed: true, query: "failed", current: 2, focus: 1}
	})
	if err != nil {
		return nil, nil, err
	}
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

func harnessFindDocument(doc *ble.Document) {
	for i, screen := range []struct {
		name string
		rows [][3]string // title, subtitle, status
	}{
		{"Home", [][3]string{{"nightly-ingest", "Finished 06:10", "Passed"}, {"billing-sync", "Stopped at step 4 of 7", "Failed"}}},
		{"Runs", [][3]string{{"deploy-preview #412", "Started 2 min ago", "Running"}, {"billing-sync", "Timeout calling Stripe", "Failed"}}},
		{"Run detail", [][3]string{{"billing-sync", "Failed at 14:22", "Failed"}, {"Charge cards", "Timeout after 30s", "Failed"}}},
	} {
		id := "find-screen-" + strconv.Itoa(i)
		frame := ble.NewNode(id, "frame", map[string]any{
			"name": screen.name, "x": float64(260 * i), "y": 0., "width": 220., "height": 400., "layout": "none", "fill": "#FFFFFF",
		})
		text := func(id, name string, x, y, size float64, color, content string) {
			frame.AppendChild(ble.NewNode(id, "text", map[string]any{"name": name, "x": x, "y": y, "fontSize": size, "fill": color, "content": content}))
		}
		text(id+"-title", "Title", 16, 32, 18, "#111111", screen.name)
		for j, row := range screen.rows {
			rowID, y := id+"-"+strconv.Itoa(j), float64(72+48*j)
			text(rowID+"-name", "Run title", 16, y, 12, "#111111", row[0])
			text(rowID+"-subtitle", "Run subtitle", 16, y+18, 11, "#6B7280", row[1])
			text(rowID+"-status", "Run status", 160, y, 11, "#B42318", row[2])
		}
		doc.AddChild(nil, frame)
	}
}
