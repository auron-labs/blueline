package editor

// Seeded view for the effects inspector and blur rendering.

import (
	"maquette/internal/mqt"

	"github.com/egoist/mygo/ui"
)

const harnessEffectsNode = "glass"

func harnessEffectsDocument(doc *mqt.Document) {
	stripe := func(id string, x float64, fill string) {
		doc.AddChild(nil, &mqt.Node{ID: id, Type: "rectangle", Props: map[string]any{
			"x": x, "y": 30., "width": 60., "height": 300., "fill": fill,
		}})
	}
	for i, fill := range []string{"#FF8A5B", "#2F2A6B", "#E5446D", "#31C48D", "#2F2A6B", "#FFD166", "#3B82F6"} {
		stripe("stripe"+string(rune('a'+i)), 40+float64(i)*60, fill)
	}
	doc.AddChild(nil, &mqt.Node{ID: "orb", Type: "ellipse", Props: map[string]any{
		"name": "Soft orb", "x": 60., "y": 250., "width": 90., "height": 90., "fill": "#FFFFFF",
		"effect": map[string]any{"type": "blur", "radius": 10.},
	}})
	doc.AddChild(nil, &mqt.Node{ID: harnessEffectsNode, Type: "rectangle", Props: map[string]any{
		"name": "Glass card", "x": 120., "y": 90., "width": 220., "height": 150., "cornerRadius": 20.,
		"fill": "#FFFFFF33", "stroke": "#FFFFFF99", "strokeWidth": 1.,
		"effect": []any{
			map[string]any{"type": "shadow", "shadowType": "outer", "offset": map[string]any{"x": 0., "y": 12.}, "blur": 24., "color": "#00000066"},
			map[string]any{"type": "background_blur", "radius": 20.},
		},
	}})
}

// HarnessEffects builds the editor on a glass card with a drop shadow and a
// background blur over striped colour, next to a layer-blurred orb.
func HarnessEffects(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessEffectsDocument, func(cv *canvas) {
		cv.Sel = []string{harnessEffectsNode}
		cv.effectFocusFor(cv.FindPath(harnessEffectsNode))
		cv.effectFocus.index = 1
	})
	if err != nil {
		return nil, nil, err
	}
	return a.view, cleanup, nil
}
