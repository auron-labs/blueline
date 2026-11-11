package tools

// execute_doc.go: the inspection and structure helpers of `execute`'s `doc`
// binding: laid-out bounds, property reads, move/reparent/reorder and
// component instance overrides. Each runs inside execute's single
// validated, undoable transaction.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"slices"
	"strings"

	"github.com/dop251/goja"
)

// layoutBounds is the box of the laid-out node id names, in document
// coordinates; nil when there is none.
func layoutBounds(laid *mqt.LaidOut, id string) map[string]any {
	e := laid.Find(id)
	if e == nil {
		return nil
	}
	return session.BoxInfo(laid.Boxes[e])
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

// strokeError rejects a stroke written as a {fill, thickness} object. The
// schema's stroke is a list of fills, and such an object would save but paint
// nothing.
func strokeError(v any) error {
	for _, f := range mqt.FillList(v) {
		m, ok := f.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"fill", "thickness", "align", "join", "cap"} {
			if _, found := m[key]; found {
				return fmt.Errorf("stroke has no %q key: stroke is a colour, a $variable or a fill object such as {type: \"color\", color: \"#000000\"}; set strokeWidth, strokeAlignment, strokeLinecap and strokeLinejoin as properties of the node", key)
			}
		}
	}
	return nil
}

// textGrowths are the schema's textGrowth values.
var textGrowths = []string{"auto", "fixed-width", "fixed-width-height"}

// propError rejects a value the schema does not allow for key.
func propError(key string, v any) error {
	switch key {
	case "stroke":
		return strokeError(v)
	case "textGrowth":
		if s, ok := v.(string); !ok || !slices.Contains(textGrowths, s) {
			return fmt.Errorf("textGrowth %v is not one of %s", v, strings.Join(textGrowths, ", "))
		}
	}
	return nil
}

// textStyleProps returns the token references of the named text style of the
// design's own or attached system, qualified with the system's alias.
func textStyleProps(d *mqt.Document, name string) (map[string]any, error) {
	context := d.DesignSystemContext()
	if context == nil {
		return nil, errors.New("this design has no design system, so it has no text styles")
	}
	if context.Unavailable != "" {
		return nil, errors.New(context.Unavailable)
	}
	style, ok := context.TextStyles[name]
	if !ok {
		available := slices.Sorted(maps.Keys(context.TextStyles))
		return nil, fmt.Errorf("unknown text style %q; available: %s", name, strings.Join(available, ", "))
	}
	props := make(map[string]any, len(style.Properties))
	for property, ref := range style.Properties {
		props[property] = ref
	}
	return props, nil
}

// newNode builds a validated node of type typ. A textStyle prop names a text
// style whose token references fill in the properties the call leaves out. A frame without a layout gets
// "none" so that its children keep their own x and y; an absent layout would
// read as horizontal auto layout.
func newNode(d *mqt.Document, typ string, props map[string]any) (*mqt.Node, error) {
	for key, v := range props {
		if err := propError(key, v); err != nil {
			return nil, err
		}
	}
	if typ == "frame" {
		if _, ok := props["layout"]; !ok {
			if props == nil {
				props = map[string]any{}
			}
			props["layout"] = "none"
		}
	}
	if name, ok := props["textStyle"]; ok {
		props = maps.Clone(props)
		delete(props, "textStyle")
		styleName, isString := name.(string)
		if !isString || typ != "text" {
			return nil, errors.New("textStyle is the name of a text style and applies to text nodes only")
		}
		style, err := textStyleProps(d, styleName)
		if err != nil {
			return nil, err
		}
		for property, ref := range style {
			if _, set := props[property]; !set {
				props[property] = ref
			}
		}
	}
	return &mqt.Node{Type: typ, ID: d.NewID(typ), Props: props}, nil
}

// createFromCall implements doc.create(type, props, [parentId]).
func createFromCall(d *mqt.Document, find func(string) *mqt.Node, args []goja.Value) (*mqt.Node, error) {
	if len(args) < 2 {
		return nil, errors.New("doc.create(type, props, [parentId]) needs a type and a props object")
	}
	typ, ok := args[0].Export().(string)
	if !ok || typ == "" {
		return nil, errors.New("doc.create: type must be a non-empty string")
	}
	var props map[string]any
	if raw := args[1].Export(); raw != nil {
		if props, ok = raw.(map[string]any); !ok {
			return nil, errors.New("doc.create: props must be an object")
		}
	}
	var parent *mqt.Node
	if len(args) > 2 && args[2].Export() != nil {
		pid, ok := args[2].Export().(string)
		if !ok {
			return nil, errors.New("doc.create: parent must be a node id")
		}
		if parent = find(pid); parent == nil {
			return nil, fmt.Errorf("no node %q", pid)
		}
	}
	n, err := newNode(d, typ, props)
	if err != nil {
		return nil, err
	}
	d.AddChild(parent, n)
	return n, nil
}

// installDocHelpers adds the inspection and structure methods to doc. Layout
// reads (bounds, resizeHeight) lay the transaction's live document out with
// meas; find reads that document too; note reports the layers a helper
// read or changed, for the canvas highlight. Methods that name a missing node or
// an invalid change throw, which rolls the whole execute back.
func installDocHelpers(doc map[string]any, d *mqt.Document, meas mqt.Measurer, find func(string) *mqt.Node, note func(write bool, ids ...string)) {
	mustFind := func(id string) (*mqt.Node, error) {
		if n := find(id); n != nil {
			return n, nil
		}
		return nil, fmt.Errorf("no node %q", id)
	}
	mustParent := func(id any) (*mqt.Node, error) {
		if id == nil {
			return nil, nil
		}
		name, ok := id.(string)
		if !ok {
			return nil, errors.New("parent must be a node id or null")
		}
		return mustFind(name)
	}
	mustInstance := func(id string) (*mqt.Node, error) {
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
		f, ok := mqt.Number(v)
		if !ok || f != float64(int(f)) {
			return 0, errors.New("index must be an integer")
		}
		return int(f), nil
	}

	// applyTextStyle(id, name) binds a text node to a text style's tokens.
	doc["applyTextStyle"] = func(id, name string) ([]string, error) {
		n, err := mustFind(id)
		if err != nil {
			return nil, err
		}
		if n.Type != "text" {
			return nil, fmt.Errorf("%q is a %s node; applyTextStyle needs a text node", id, n.Type)
		}
		style, err := textStyleProps(d, name)
		if err != nil {
			return nil, err
		}
		applied := slices.Sorted(maps.Keys(style))
		for _, property := range applied {
			n.Set(property, style[property])
		}
		note(true, id)
		return applied, nil
	}

	// createTree(parentId, spec) builds spec = {type, ...props, children: [spec]}
	// under parentId (null for the top level) and returns the root's id. Child
	// x and y are relative to their parent.
	var build func(parent *mqt.Node, spec any) (*mqt.Node, error)
	build = func(parent *mqt.Node, spec any) (*mqt.Node, error) {
		m, ok := spec.(map[string]any)
		typ, _ := m["type"].(string)
		if !ok || typ == "" {
			return nil, errors.New("doc.createTree: each spec must be an object with a type")
		}
		children, _ := m["children"].([]any)
		props := maps.Clone(m)
		delete(props, "type")
		delete(props, "children")
		n, err := newNode(d, typ, props)
		if err != nil {
			return nil, err
		}
		d.AddChild(parent, n)
		note(true, n.ID)
		for _, child := range children {
			if _, err := build(n, child); err != nil {
				return nil, err
			}
		}
		return n, nil
	}
	doc["createTree"] = func(parentID, spec any) (string, error) {
		parent, err := mustParent(parentID)
		if err != nil {
			return "", err
		}
		root, err := build(parent, spec)
		if err != nil {
			return "", err
		}
		return root.ID, nil
	}

	// tree([id], [depth]) → an outline small enough to read back from a design
	// of thousands of layers: id, type, name and text content, with deeper
	// levels reduced to a childCount.
	var outline func(n *mqt.Node, depth int) map[string]any
	outline = func(n *mqt.Node, depth int) map[string]any {
		entry := map[string]any{"id": n.ID, "type": n.Type}
		if name := n.Str("name"); name != "" {
			entry["name"] = name
		}
		if n.Type == "text" {
			entry["content"] = session.Truncate(n.Str("content"), 40)
		}
		switch {
		case len(n.Children) == 0:
		case depth <= 0:
			entry["childCount"] = len(n.Children)
		default:
			children := make([]map[string]any, len(n.Children))
			for i, child := range n.Children {
				children[i] = outline(child, depth-1)
			}
			entry["children"] = children
		}
		return entry
	}
	doc["tree"] = func(id, depthArg any) (any, error) {
		depth := 2
		if depthArg != nil {
			var err error
			if depth, err = index(depthArg); err != nil {
				return nil, err
			}
		}
		parent, err := mustParent(id)
		if err != nil {
			return nil, err
		}
		if parent != nil {
			note(false, parent.ID)
			return outline(parent, depth), nil
		}
		roots := make([]map[string]any, len(d.Children))
		for i, root := range d.Children {
			roots[i] = outline(root, depth)
		}
		return roots, nil
	}

	// resizeHeight(id, height) sets a node's height and adds the same change
	// to every ancestor with a fixed height, which do not follow their content.
	doc["resizeHeight"] = func(id string, value any) ([]string, error) {
		n, err := mustFind(id)
		if err != nil {
			return nil, err
		}
		height, ok := mqt.Number(value)
		if !ok || height < 0 {
			return nil, errors.New("height must be a number of at least 0")
		}
		bounds := layoutBounds(d.Layout(meas), id)
		if bounds == nil {
			return nil, fmt.Errorf("%q has no layout", id)
		}
		delta := height - bounds["height"].(float64)
		n.Set("height", height)
		changed := []string{id}
		for parent := n.Parent(); parent != nil; parent = parent.Parent() {
			if h, ok := mqt.Number(parent.Props["height"]); ok {
				parent.Set("height", max(h+delta, 0))
				changed = append(changed, parent.ID)
			}
		}
		note(true, changed...)
		return changed, nil
	}

	// bounds(id) → {x, y, width, height} in document coordinates after
	// layout; bounds([ids]) → map by id. Unknown ids give null.
	doc["bounds"] = func(arg any) any {
		laid := d.Layout(meas)
		if ids, ok := arg.([]any); ok {
			out := map[string]any{}
			for _, v := range ids {
				if id, ok := v.(string); ok {
					note(false, id)
					out[id] = layoutBounds(laid, id)
				}
			}
			return out
		}
		id, _ := arg.(string)
		note(false, id)
		return layoutBounds(laid, id)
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
			out[k] = mqt.CloneValue(v)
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
		xf, okX := mqt.Number(x)
		yf, okY := mqt.Number(y)
		if !okX || !okY {
			return false, errors.New("move needs numeric x and y")
		}
		n.Set("x", xf)
		n.Set("y", yf)
		note(true, id)
		return true, nil
	}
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
		result, err := session.BooleanShapes(d, meas, op, ids)
		if err != nil {
			return "", err
		}
		note(true, append([]string{result.ID}, ids...)...)
		return result.ID, nil
	}
	doc["outlineStroke"] = func(id string) (string, error) {
		result, err := session.OutlineStroke(d, meas, id)
		if err != nil {
			return "", err
		}
		note(true, id, result.ID)
		return result.ID, nil
	}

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
		if err := strokeError(props["stroke"]); err != nil {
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
