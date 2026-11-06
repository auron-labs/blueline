package editor

// Seeded view for the Lucide icon set and the icon picker.

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

const harnessIconsNode = "icon-selected"

// harnessIconNames mixes icons the earlier 18-icon subset lacked with a
// renamed one (home), a Feather name (alert-triangle) and a name Lucide lacks.
var harnessIconNames = []string{
	"camera", "bell", "calendar", "credit-card", "shopping-cart", "user",
	"mail", "map-pin", "message-circle", "music", "phone", "wifi",
	"battery-charging", "bookmark", "cloud-upload", "code", "cpu", "database",
	"gift", "globe", "headphones", "image", "layers", "lock",
	"palette", "rocket", "shield-check", "sun", "home", "alert-triangle",
}

func harnessIconsDocument(doc *pen.Document) {
	const cell, size = 56., 28.
	for i, name := range append(harnessIconNames, "not-a-lucide-icon") {
		doc.AddChild(nil, &pen.Node{ID: fmt.Sprintf("icon-%d", i), Type: "icon", Props: map[string]any{
			"name": name, "icon": name, "library": "lucide", "fill": "#202430",
			"x": 20 + float64(i%8)*cell, "y": 20 + float64(i/8)*cell, "width": size, "height": size,
		}})
	}
	doc.AddChild(nil, &pen.Node{ID: harnessIconsNode, Type: "icon", Props: map[string]any{
		"name": "Selected icon", "icon": "arrow-right", "library": "lucide", "fill": "#E5446D",
		"x": 20., "y": 260., "width": 64., "height": 64.,
	}})
}

// HarnessIcons builds the editor on a grid of Lucide icons with an icon
// selected and "arrow" typed into the picker search.
func HarnessIcons(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessIconsDocument, func(s *session) {
		s.sel = []string{harnessIconsNode}
	})
	if err != nil {
		return nil, nil, err
	}
	a.iconQuery = "arrow"
	return a.view, cleanup, nil
}
