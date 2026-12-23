//go:build harness

package editor

// Seeded view for icon nodes and the icon picker.

import (
	"blueline/internal/ble"
	"fmt"
)

const harnessIconsNode = "icon-selected"

// harnessIconNames mixes icons with a renamed one (home), a Feather name
// (alert-triangle) and a name Lucide lacks.
var harnessIconNames = []string{
	"camera", "bell", "calendar", "credit-card", "shopping-cart", "user",
	"mail", "map-pin", "message-circle", "music", "phone", "wifi",
	"battery-charging", "bookmark", "cloud-upload", "code", "cpu", "database",
	"gift", "globe", "headphones", "image", "layers", "lock",
	"palette", "rocket", "shield-check", "sun", "home", "alert-triangle",
}

func harnessIconsDocument(doc *ble.Document) {
	const cell, size = 56., 28.
	for i, name := range append(harnessIconNames, "not-a-lucide-icon") {
		doc.AddChild(nil, ble.NewNode(fmt.Sprintf("icon-%d", i), "icon", map[string]any{
			"name": name, "icon": name, "library": "lucide", "fill": "#202430",
			"x": 20 + float64(i%8)*cell, "y": 20 + float64(i/8)*cell, "width": size, "height": size,
		}))
	}
	doc.AddChild(nil, ble.NewNode(harnessIconsNode, "icon", map[string]any{
		"name": "Selected icon", "icon": "arrow-right", "library": "lucide", "fill": "#E5446D",
		"x": 20., "y": 260., "width": 64., "height": 64.,
	}))
}

// harnessIcons builds the editor on a grid of Lucide icons with an icon
// selected and "arrow" typed into the picker search. The search results are
// fixed so the view does not need the network; icon artwork is drawn only when
// it is already loaded.
func harnessIcons(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessIconsDocument, func(cv *canvas) {
		cv.Sel = []string{harnessIconsNode}
	})
	if err != nil {
		return nil, nil, err
	}
	a.iconQuery = "arrow"
	a.iconSearch = iconSearch{key: "lucide:arrow", names: []string{
		"arrow-right", "arrow-left", "arrow-up", "arrow-down", "arrow-up-right", "arrow-down-left",
	}}
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}
