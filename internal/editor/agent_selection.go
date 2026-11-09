package editor

import (
	"fmt"
	"strings"
)

// maxPromptLayers bounds how many selected layers one request lists.
const maxPromptLayers = 50

// selectedLayer is a canvas-selected layer as the agent addresses it: path is
// the node id, or "instanceId/descendant/..." inside an instance, the form the
// tools accept.
type selectedLayer struct{ path, name, kind string }

// agentSelection is the canvas selection the composer offers as context. It is
// empty once the person removed it, until the selection changes.
func (a *editorApp) agentSelection() []selectedLayer {
	if a.sess == nil || a.panel().droppedSelection == selectionKey(a.sess.sel) {
		return nil
	}
	var layers []selectedLayer
	for _, e := range a.sess.selectionNodes() {
		layers = append(layers, selectedLayer{path: a.sess.pathOf(e), name: layerName(e), kind: e.Node.Type})
	}
	return layers
}

func selectionKey(sel []string) string {
	if len(sel) == 0 {
		return ""
	}
	return strings.Join(sel, "\x00")
}

// summarizeLayers names the first layers and counts the rest.
func summarizeLayers(layers []selectedLayer) string {
	const shown = 2
	names := make([]string, 0, shown)
	for _, l := range layers[:min(shown, len(layers))] {
		names = append(names, fmt.Sprintf("%s (%s)", l.name, l.kind))
	}
	text := strings.Join(names, ", ")
	if rest := len(layers) - shown; rest > 0 {
		text += fmt.Sprintf(" +%d more", rest)
	}
	return text
}

// selectionPrompt describes the selection for one request.
func selectionPrompt(layers []selectedLayer) string {
	if len(layers) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Canvas selection in the current design when the user sent this request (only for this request; the layers they want you to work on). Use each id as nodeId or id in get_screenshot and execute:\n")
	for _, l := range layers[:min(maxPromptLayers, len(layers))] {
		fmt.Fprintf(&b, "- id %q, name %q, type %s\n", l.path, l.name, l.kind)
	}
	if extra := len(layers) - maxPromptLayers; extra > 0 {
		fmt.Fprintf(&b, "- and %d more layers\n", extra)
	}
	return b.String()
}
