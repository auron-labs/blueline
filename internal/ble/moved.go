package ble

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
)

// MovedOnly reports whether the change OnChange last announced did nothing to
// layer but move it: only the numbers of its own x and y changed. Whatever
// does not depend on where the layer is, such as its design check findings,
// still holds.
func (w *Workspace) MovedOnly(layer *Node) bool { return w.moved[layer] }

// movedOnly reports whether a top-level layer's text changed from before to
// after only in the numbers of the layer's own x and y.
func movedOnly(before, after []byte) bool {
	hb, tb := splitHead(before)
	ha, ta := splitHead(after)
	if !bytes.Equal(tb, ta) {
		return false
	}
	pb, ok := headProps(hb)
	if !ok {
		return false
	}
	pa, ok := headProps(ha)
	if !ok {
		return false
	}
	for _, key := range [...]string{"x", "y"} {
		vb, inBefore := pb[key]
		va, inAfter := pa[key]
		if inBefore != inAfter {
			return false
		}
		if _, ok := vb.(json.Number); inBefore && !ok {
			return false
		}
		if _, ok := va.(json.Number); inAfter && !ok {
			return false
		}
		delete(pb, key)
		delete(pa, key)
	}
	return reflect.DeepEqual(pb, pa)
}

// splitHead splits a layer's text after its own line: writeNodeLine starts
// each node's line with a newline, so the layer's line ends where its first
// child's begins.
func splitHead(text []byte) (head, rest []byte) {
	if len(text) == 0 {
		return text, nil
	}
	if i := bytes.IndexByte(text[1:], '\n'); i >= 0 {
		return text[:i+1], text[i+1:]
	}
	return text, nil
}

// headProps decodes a layer's own line: its id, type and properties.
func headProps(head []byte) (map[string]any, bool) {
	head = bytes.TrimSpace(head)
	if open, ok := bytes.CutSuffix(head, []byte(`,"children":[`)); ok {
		// A copy: head is the committed text, which must not change.
		head = append(slices.Clip(open), '}')
	}
	dec := json.NewDecoder(bytes.NewReader(head))
	dec.UseNumber()
	var props map[string]any
	if err := dec.Decode(&props); err != nil || dec.More() {
		return nil, false
	}
	return props, true
}

// movedLayers is the layers of edited that the edit from before to after
// only moved.
func movedLayers(before, after *docText, edited []*Node) map[*Node]bool {
	var moved map[*Node]bool
	for _, n := range edited {
		old, text := before.chunkFor(n), after.chunkFor(n)
		// A layer whose text is unchanged is edited for a component it uses.
		if old == nil || text == nil || bytes.Equal(old, text) || !movedOnly(old, text) {
			continue
		}
		if moved == nil {
			moved = map[*Node]bool{}
		}
		moved[n] = true
	}
	return moved
}

// chunkFor is layer's text in t, nil when t has no such layer.
func (t *docText) chunkFor(layer *Node) []byte {
	if i := slices.Index(t.layers, layer); i >= 0 {
		return t.chunks[i]
	}
	return nil
}
