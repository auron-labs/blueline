package editor

// execute_doc.go: the inspection and structure helpers of `execute`'s `doc`
// binding: laid-out bounds, property reads, move/reparent/reorder and
// component instance overrides. Each runs inside execute's single
// validated, undoable transaction.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"penpoc/internal/pen"
)

// layoutIndex addresses the expanded (laid-out) tree by node id or by
// slash path through instances, like the editor's selection paths.
type layoutIndex struct {
	boxes map[*pen.Expanded]pen.Rect
	roots []*pen.Expanded
	paths map[string]*pen.Expanded
}

func newLayoutIndex(boxes map[*pen.Expanded]pen.Rect, roots []*pen.Expanded) *layoutIndex {
	idx := &layoutIndex{boxes: boxes, roots: roots, paths: map[string]*pen.Expanded{}}
	var walk func(e *pen.Expanded, prefix string)
	walk = func(e *pen.Expanded, prefix string) {
		path := prefix + e.Node.ID
		idx.paths[path] = e
		for _, k := range e.Children {
			walk(k, path+"/")
		}
	}
	for _, r := range roots {
		walk(r, "")
	}
	return idx
}

// find resolves id: a document node's id, or a path through an instance such
// as "card-1/nested-button/label" (the keys of its descendants map, led by the
// instance id). A path from the top-level node down also works.
func (idx *layoutIndex) find(d *pen.Document, id string) *pen.Expanded {
	head, rest, nested := strings.Cut(id, "/")
	n := d.FindLocal(head)
	if n == nil {
		return idx.paths[id]
	}
	e := idx.expandedNode(n)
	if !nested || e == nil {
		return e
	}
	for _, seg := range strings.Split(rest, "/") {
		if e = nearestDescendant(e, seg); e == nil {
			return idx.paths[id]
		}
	}
	return e
}

// expandedNode is the laid-out form of a document node; for an instance, its root.
func (idx *layoutIndex) expandedNode(n *pen.Node) *pen.Expanded {
	var hit *pen.Expanded
	var walk func(e *pen.Expanded)
	walk = func(e *pen.Expanded) {
		if hit != nil {
			return
		}
		if e.Node == n || (n.Type == "ref" && e.Ref == n && (e.Parent == nil || e.Parent.Ref != n)) {
			hit = e
			return
		}
		for _, k := range e.Children {
			walk(k)
		}
	}
	for _, r := range idx.roots {
		walk(r)
	}
	return hit
}

// nearestDescendant finds the shallowest expanded descendant with id.
func nearestDescendant(e *pen.Expanded, id string) *pen.Expanded {
	level := e.Children
	for len(level) > 0 {
		var next []*pen.Expanded
		for _, k := range level {
			if k.Node.ID == id {
				return k
			}
			next = append(next, k.Children...)
		}
		level = next
	}
	return nil
}

func (idx *layoutIndex) bounds(d *pen.Document, id string) map[string]any {
	e := idx.find(d, id)
	if e == nil {
		return nil
	}
	return boxInfo(idx.boxes[e])
}

// plainJS converts a value from the script into plain JSON data, so that
// numbers are float64 like those read from a file.
func plainJS(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(raw, &out)
	return out, err
}

// installDocHelpers adds the inspection and structure methods to doc. find
// reads the transaction's live document; note reports the layers a helper
// read or changed, for the canvas highlight. Methods that name a missing node or
// an invalid change throw, which rolls the whole execute back.
func installDocHelpers(doc map[string]any, d *pen.Document, find func(string) *pen.Node, note func(write bool, ids ...string)) {
	mustFind := func(id string) (*pen.Node, error) {
		if n := find(id); n != nil {
			return n, nil
		}
		return nil, fmt.Errorf("no node %q", id)
	}
	mustParent := func(id any) (*pen.Node, error) {
		if id == nil {
			return nil, nil
		}
		name, ok := id.(string)
		if !ok {
			return nil, errors.New("parent must be a node id or null")
		}
		return mustFind(name)
	}
	mustInstance := func(id string) (*pen.Node, error) {
		n, err := mustFind(id)
		if err != nil {
			return nil, err
		}
		if n.Type != "ref" {
			return nil, fmt.Errorf("%q is not a component instance", id)
		}
		return n, nil
	}
	index := func(v any) (int, error) {
		f, ok := pen.Number(v)
		if !ok || f != float64(int(f)) {
			return 0, errors.New("index must be an integer")
		}
		return int(f), nil
	}

	// bounds(id) → {x, y, width, height} in document coordinates after
	// layout; bounds([ids]) → map by id. Unknown ids give null.
	doc["bounds"] = func(arg any) any {
		boxes, roots := d.Layout(pen.TextMeasure)
		idx := newLayoutIndex(boxes, roots)
		if ids, ok := arg.([]any); ok {
			out := map[string]any{}
			for _, v := range ids {
				if id, ok := v.(string); ok {
					note(false, id)
					out[id] = idx.bounds(d, id)
				}
			}
			return out
		}
		id, _ := arg.(string)
		note(false, id)
		return idx.bounds(d, id)
	}
	// get(id) → the node's serialized properties plus id, type and child
	// ids; get(id, key) → one of those.
	doc["get"] = func(id string, key ...string) any {
		n := find(id)
		if n == nil {
			return nil
		}
		note(false, id)
		out := map[string]any{}
		for k, v := range n.Props {
			out[k] = pen.CloneValue(v)
		}
		out["id"], out["type"] = n.ID, n.Type
		if len(n.Children) > 0 {
			ids := make([]string, len(n.Children))
			for i, c := range n.Children {
				ids[i] = c.ID
			}
			out["children"] = ids
		}
		if len(key) > 0 {
			return out[key[0]]
		}
		return out
	}
	doc["move"] = func(id string, x, y any) (bool, error) {
		n, err := mustFind(id)
		if err != nil {
			return false, err
		}
		xf, okX := pen.Number(x)
		yf, okY := pen.Number(y)
		if !okX || !okY {
			return false, errors.New("move needs numeric x and y")
		}
		n.Set("x", xf)
		n.Set("y", yf)
		note(true, id)
		return true, nil
	}
	// reparent(id, parentId|null, [index]) appends by default.
	doc["reparent"] = func(id string, parentID any, at ...any) (bool, error) {
		n, err := mustFind(id)
		if err != nil {
			return false, err
		}
		parent, err := mustParent(parentID)
		if err != nil {
			return false, err
		}
		pos := len(d.Children)
		if parent != nil {
			pos = len(parent.Children)
		}
		if len(at) > 0 && at[0] != nil {
			if pos, err = index(at[0]); err != nil {
				return false, err
			}
		}
		note(true, id)
		return true, d.MoveNode(n, parent, pos)
	}
	// reorder(id, index) moves a node within its parent.
	doc["reorder"] = func(id string, at any) (bool, error) {
		n, err := mustFind(id)
		if err != nil {
			return false, err
		}
		pos, err := index(at)
		if err != nil {
			return false, err
		}
		note(true, id)
		return true, d.MoveNode(n, n.Parent(), pos)
	}

	// boolean(op, ids) merges shapes into one path layer and returns its id;
	// outlineStroke(id) turns a shape's stroke into a filled path layer.
	doc["boolean"] = func(op string, ids []string) (string, error) {
		result, err := booleanShapes(d, op, ids)
		if err != nil {
			return "", err
		}
		note(true, append([]string{result.ID}, ids...)...)
		return result.ID, nil
	}
	doc["outlineStroke"] = func(id string) (string, error) {
		result, err := outlineStroke(d, id)
		if err != nil {
			return "", err
		}
		note(true, id, result.ID)
		return result.ID, nil
	}

	// descendants(refId) lists the paths inside an instance that overrides can address.
	doc["descendants"] = func(refID string) ([]map[string]any, error) {
		ref, err := mustInstance(refID)
		if err != nil {
			return nil, err
		}
		list, err := d.InstanceDescendants(ref)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, len(list))
		for i, item := range list {
			out[i] = map[string]any{"path": item.Path, "type": item.Type}
			if item.Name != "" {
				out[i]["name"] = item.Name
			}
		}
		return out, nil
	}
	doc["override"] = func(refID, path string) (map[string]any, error) {
		ref, err := mustInstance(refID)
		if err != nil {
			return nil, err
		}
		return ref.Override(path), nil
	}
	doc["setOverride"] = func(refID, path string, props map[string]any) (bool, error) {
		ref, err := mustInstance(refID)
		if err != nil {
			return false, err
		}
		plain, err := plainJS(props)
		if err != nil {
			return false, err
		}
		spec, _ := plain.(map[string]any)
		note(true, refID)
		return true, d.SetOverride(ref, path, spec)
	}
	doc["clearOverride"] = func(refID, path string, keys ...string) (bool, error) {
		ref, err := mustInstance(refID)
		if err != nil {
			return false, err
		}
		note(true, refID)
		return d.ClearOverride(ref, path, keys...), nil
	}
}
