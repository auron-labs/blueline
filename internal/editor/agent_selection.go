package editor

import (
	"blueline/internal/toolhost"
	"fmt"
	"strings"
)

// agentSelection is the canvas selection the composer offers as context. It is
// empty once the person removed it, until the selection changes.
func (a *editorApp) agentSelection() []toolhost.Layer {
	if a.cv == nil || a.panel().droppedSelection == selectionKey(a.cv.Sel) {
		return nil
	}
	var layers []toolhost.Layer
	for _, e := range a.cv.SelectionNodes() {
		layers = append(layers, toolhost.Layer{ID: e.Path(), Name: e.Name(), Kind: e.Node.Type})
	}
	return layers
}

func selectionKey(sel []string) string {
	if len(sel) == 0 {
		return ""
	}
	return strings.Join(sel, "\x00")
}

func summarizeLayers(layers []toolhost.Layer) string {
	const shown = 2
	names := make([]string, 0, shown)
	for _, l := range layers[:min(shown, len(layers))] {
		names = append(names, fmt.Sprintf("%s (%s)", l.Name, l.Kind))
	}
	text := strings.Join(names, ", ")
	if rest := len(layers) - shown; rest > 0 {
		text += fmt.Sprintf(" +%d more", rest)
	}
	return text
}
