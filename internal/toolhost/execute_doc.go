package toolhost

// execute_doc.go: the inspection and structure helpers of `execute`'s `doc`
// binding: laid-out bounds, property reads, move/reparent/reorder and
// component instance overrides. Each runs inside execute's single
// validated, undoable transaction.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// layoutBounds is the box of the laid-out node id names, in document
// coordinates; nil when there is none.
func layoutBounds(laid *ble.LaidOut, id string) map[string]any {
	e := laid.Find(id)
	if e == nil {
		return nil
	}
	return session.BoxInfo(laid.Boxes.At(e))
}

// plainJS converts a value from the script into plain JSON data, so that
// numbers are float64 like those read from a file.
func plainJS(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("not plain data: %w", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("not plain data: %w", err)
	}
	return out, nil
}

// scriptValue copies a stored property value for a script. A design read from
// a file keeps its numbers as json.Number, which a script would otherwise see
// as strings, so `doc.get(id, "y") + 10` would concatenate.
func scriptValue(v any) any {
	switch t := v.(type) {
	case json.Number:
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, x := range t {
			m[k] = scriptValue(x)
		}
		return m
	case []any:
		s := make([]any, len(t))
		for i, x := range t {
			s[i] = scriptValue(x)
		}
		return s
	}
	return v
}

// strokeError rejects a stroke written as a {fill, thickness} object. The
// schema's stroke is a list of fills, and such an object would save but paint
// nothing.
func strokeError(v any) error {
	for _, f := range ble.FillList(v) {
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

// specCompleter readies the props an execute call writes for storage: each
// textStyle becomes the style's token references, and each node in content
// written as children (a slot filled through an override) gets an id, as the
// editor gives the content it puts in a slot. Without one the node has no
// path in the instance to address it by.
type specCompleter struct {
	d     *ble.Document
	newID func(prefix string) string
}

func newSpecCompleter(d *ble.Document) *specCompleter { return &specCompleter{d: d} }

// id allocates an id unused in the document. The allocator is made on first
// use, since it reads every node, and one completer serves a whole execute
// call. The id is checked against the document, since a node added since by
// other means, as a clone, is unknown to the allocator.
func (c *specCompleter) id(prefix string) string {
	if c.newID == nil {
		c.newID = c.d.IDAllocator()
	}
	for {
		if id := c.newID(prefix); c.d.FindLocal(id) == nil {
			return id
		}
	}
}

// node completes the props of a typ node, the overrides of its descendants
// when it is an instance, and the content it holds as children. Properties
// written beside textStyle win.
func (c *specCompleter) node(typ string, props map[string]any) (map[string]any, error) {
	if name, ok := props["textStyle"]; ok {
		styleName, isString := name.(string)
		if !isString || typ != "text" {
			return nil, errors.New("textStyle is the name of a text style and applies to text nodes only")
		}
		style, err := c.d.TextStyleProps(styleName)
		if err != nil {
			return nil, err
		}
		props = maps.Clone(props)
		delete(props, "textStyle")
		for property, ref := range style {
			if _, set := props[property]; !set {
				props[property] = ref
			}
		}
	}
	if children, ok := props["children"].([]any); ok {
		completed := make([]any, len(children))
		for i, child := range children {
			completed[i] = child
			spec, ok := child.(map[string]any)
			if !ok {
				continue
			}
			childType, _ := spec["type"].(string)
			if _, ok := spec["id"]; !ok {
				spec = maps.Clone(spec)
				spec["id"] = c.id(childType)
			}
			var err error
			if completed[i], err = c.node(childType, spec); err != nil {
				return nil, err
			}
		}
		props = maps.Clone(props)
		props["children"] = completed
	}
	if desc, ok := props["descendants"].(map[string]any); ok && typ == "ref" {
		completed, err := c.overrides(ble.NewNode("", typ, props), desc)
		if err != nil {
			return nil, err
		}
		props = maps.Clone(props)
		props["descendants"] = completed
	}
	return props, nil
}

// overrides completes the descendants overrides desc of instance ref. An
// override without its own type takes the type of the descendant it targets.
func (c *specCompleter) overrides(ref *ble.Node, desc map[string]any) (map[string]any, error) {
	var types map[string]string
	out := make(map[string]any, len(desc))
	for path, entry := range desc {
		spec, ok := entry.(map[string]any)
		if !ok {
			out[path] = entry
			continue
		}
		typ, _ := spec["type"].(string)
		if _, styled := spec["textStyle"]; styled && typ == "" {
			if types == nil {
				list, err := c.d.InstanceDescendants(ref)
				if err != nil {
					return nil, err
				}
				types = make(map[string]string, len(list))
				for _, item := range list {
					types[item.Path] = item.Type
				}
			}
			if typ, ok = types[path]; !ok {
				return nil, fmt.Errorf("the instance has no descendant %q for textStyle", path)
			}
		}
		completed, err := c.node(typ, spec)
		if err != nil {
			return nil, fmt.Errorf("descendants %q: %w", path, err)
		}
		out[path] = completed
	}
	return out, nil
}

// newNodeID returns the id a new node asks for with an id prop, or one from
// generate. A chosen id is how designs address the node, and how they place it
// (`alias:id`) when it is a component, so it must be unused here and free of
// the "/" of instance paths and the ":" of library references.
func newNodeID(d *ble.Document, typ string, props map[string]any, generate func(prefix string) string) (string, error) {
	v, ok := props["id"]
	if !ok {
		return generate(typ), nil
	}
	id, _ := v.(string)
	if strings.TrimSpace(id) == "" || strings.ContainsAny(id, "/:") {
		return "", fmt.Errorf("id %v must be a non-empty string without \"/\" or \":\"", v)
	}
	if d.FindLocal(id) != nil {
		return "", fmt.Errorf("id %q is already used in this design; choose another, or leave id out to get a generated one", id)
	}
	return id, nil
}

// newNode builds a validated node of type typ, with the id its id prop asks
// for, completed by specCompleter. A frame without a layout gets "none" so that
// its children keep their own x and y; an absent layout would read as
// horizontal auto layout.
func newNode(complete *specCompleter, typ string, props map[string]any) (*ble.Node, error) {
	for key, v := range props {
		if err := propError(key, v); err != nil {
			return nil, err
		}
	}
	id, err := newNodeID(complete.d, typ, props, complete.id)
	if err != nil {
		return nil, err
	}
	if props, err = complete.node(typ, props); err != nil {
		return nil, err
	}
	props = maps.Clone(props)
	delete(props, "id")
	if typ == "frame" {
		if _, ok := props["layout"]; !ok {
			if props == nil {
				props = map[string]any{}
			}
			props["layout"] = "none"
		}
	}
	return ble.NewNode(id, typ, props), nil
}

// createFromCall implements doc.create(type, props, [parentId]).
func createFromCall(complete *specCompleter, find func(string) *ble.Node, args []any) (*ble.Node, error) {
	if len(args) < 2 {
		return nil, errors.New("doc.create(type, props, [parentId]) needs a type and a props object")
	}
	typ, ok := args[0].(string)
	if !ok || typ == "" {
		return nil, errors.New("doc.create: type must be a non-empty string")
	}
	var props map[string]any
	if args[1] != nil {
		if props, ok = args[1].(map[string]any); !ok {
			return nil, errors.New("doc.create: props must be an object")
		}
	}
	var parent *ble.Node
	if len(args) > 2 && args[2] != nil {
		pid, ok := args[2].(string)
		if !ok {
			return nil, errors.New("doc.create: parent must be a node id")
		}
		if parent = find(pid); parent == nil {
			return nil, fmt.Errorf("no node %q", pid)
		}
	}
	n, err := newNode(complete, typ, props)
	if err != nil {
		return nil, err
	}
	complete.d.AddChild(parent, n)
	return n, nil
}

// installDocHelpers adds the inspection and structure methods to doc. Layout
// reads (bounds, resizeHeight) lay the transaction's live document out with
// meas; find reads that document too; note reports the layers a helper
// read or changed, for the canvas highlight. Methods that name a missing node or
// an invalid change throw, which rolls the whole execute back.
func installDocHelpers(doc map[string]any, complete *specCompleter, meas ble.Measurer, find func(string) *ble.Node, note func(write bool, ids ...string)) {
	d := complete.d
	// layout is laid out again only after a write: snippets read the bounds
	// of layer after layer, and each full layout of a large design is costly.
	var laid *ble.LaidOut
	var laidRev uint64
	layout := func() *ble.LaidOut {
		if laid == nil || d.Revision() != laidRev {
			laid = d.Layout(meas)
			laidRev = d.Revision()
		}
		return laid
	}
	mustFind := func(id string) (*ble.Node, error) {
		if n := find(id); n != nil {
			return n, nil
		}
		return nil, fmt.Errorf("no node %q", id)
	}
	mustParent := func(id any) (*ble.Node, error) {
		if id == nil {
			return nil, nil //nolint:nilnil // a nil parent is the document root
		}
		name, ok := id.(string)
		if !ok {
			return nil, errors.New("parent must be a node id or null")
		}
		return mustFind(name)
	}
	mustInstance := func(id string) (*ble.Node, error) {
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
		f, ok := ble.Number(v)
		if !ok || f != float64(int(f)) {
			return 0, errors.New("index must be an integer")
		}
		return int(f), nil
	}

	installResponsiveHelpers(doc, d, note)

	// applyTextStyle(id, name) binds a text node to a text style's tokens.
	// opts.fill === false leaves the node's own fill alone. opts.breakpoint
	// overrides the node's typography at that breakpoint instead.
	doc["applyTextStyle"] = func(id, name string, opts ...map[string]any) ([]string, error) {
		n, err := mustFind(id)
		if err != nil {
			return nil, err
		}
		if n.Type != "text" {
			return nil, fmt.Errorf("%q is a %s node; applyTextStyle needs a text node", id, n.Type)
		}
		style, err := d.TextStyleProps(name)
		if err != nil {
			return nil, err
		}
		breakpoint, err := breakpointOption(opts, "fill")
		if err != nil {
			return nil, fmt.Errorf("doc.applyTextStyle: %w", err)
		}
		// Colour is not a property a breakpoint overrides.
		if breakpoint != "" || len(opts) > 0 && opts[0]["fill"] == false {
			style = maps.Clone(style)
			delete(style, "fill")
		}
		applied := slices.Sorted(maps.Keys(style))
		for _, property := range applied {
			if breakpoint == "" {
				n.Set(property, style[property])
			} else if err := d.SetBreakpointOverride(id, breakpoint, property, style[property]); err != nil {
				return nil, err
			}
		}
		note(true, id)
		return applied, nil
	}

	// createTree(parentId, spec) builds spec = {type, ...props, children: [spec]}
	// under parentId (null for the top level) and returns the root's id. Child
	// x and y are relative to their parent.
	var build func(parent *ble.Node, spec any) (*ble.Node, error)
	build = func(parent *ble.Node, spec any) (*ble.Node, error) {
		m, ok := spec.(map[string]any)
		typ, _ := m["type"].(string)
		if !ok || typ == "" {
			return nil, errors.New("doc.createTree: each spec must be an object with a type")
		}
		children, _ := m["children"].([]any)
		props := maps.Clone(m)
		delete(props, "type")
		delete(props, "children")
		n, err := newNode(complete, typ, props)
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
	var outline func(n *ble.Node, depth int, props treeProps) map[string]any
	outline = func(n *ble.Node, depth int, props treeProps) map[string]any {
		entry := map[string]any{"id": n.ID, "type": n.Type}
		if name := n.Str("name"); name != "" {
			entry["name"] = name
		}
		if n.Type == "text" {
			entry["content"] = textfmt.Truncate(n.Str("content"), 40)
		}
		props.addTo(entry, n)
		switch {
		case len(n.Children()) == 0:
		case depth <= 0:
			entry["childCount"] = len(n.Children())
		default:
			children := make([]map[string]any, len(n.Children()))
			for i, child := range n.Children() {
				children[i] = outline(child, depth-1, props)
			}
			entry["children"] = children
		}
		return entry
	}
	doc["tree"] = func(id, depthArg any, opts ...map[string]any) (any, error) {
		// tree({id, depth, props}) is the same call with named arguments.
		if named, ok := id.(map[string]any); ok {
			if depthArg != nil || len(opts) > 0 {
				return nil, errors.New("doc.tree takes (id, depth, {props}) or one {id, depth, props} object, not both")
			}
			id, depthArg, opts = named["id"], named["depth"], []map[string]any{{"props": named["props"]}}
		}
		props, err := treePropsFrom(opts)
		if err != nil {
			return nil, err
		}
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
			return outline(parent, depth, props), nil
		}
		roots := make([]map[string]any, len(d.Children))
		for i, root := range d.Children {
			roots[i] = outline(root, depth, props)
		}
		return roots, nil
	}

	// scale(idOrIds, factor, [{anchor}]) scales the subtrees like the scale tool
	// and returns their new bounds (an object for one id, a map by id for a list).
	doc["scale"] = func(arg any, factor float64, opts ...map[string]any) (any, error) {
		ids, single, err := scaleTargets(arg)
		if err != nil {
			return nil, err
		}
		before := layout()
		anchor, err := scaleAnchor(before, ids, opts)
		if err != nil {
			return nil, err
		}
		if err := d.ScaleNodes(ids, factor, anchor, meas); err != nil {
			return nil, err
		}
		note(true, ids...)
		after := layout()
		if single {
			return layoutBounds(after, ids[0]), nil
		}
		out := map[string]any{}
		for _, id := range ids {
			out[id] = layoutBounds(after, id)
		}
		return out, nil
	}

	// resizeHeight(id, height) sets a node's height and adds the same change
	// to every ancestor with a fixed height, which do not follow their content.
	doc["resizeHeight"] = func(id string, value any) ([]string, error) {
		n, err := mustFind(id)
		if err != nil {
			return nil, err
		}
		height, ok := ble.Number(value)
		if !ok || height < 0 {
			return nil, errors.New("height must be a number of at least 0")
		}
		bounds := layoutBounds(layout(), id)
		if bounds == nil {
			return nil, fmt.Errorf("%q has no layout", id)
		}
		delta := height - bounds["height"].(float64)
		n.Set("height", height)
		changed := []string{id}
		for parent := n.Parent(); parent != nil; parent = parent.Parent() {
			if h, ok := ble.Number(parent.Value("height")); ok {
				parent.Set("height", max(h+delta, 0))
				changed = append(changed, parent.ID)
			}
		}
		note(true, changed...)
		return changed, nil
	}

	// simplify(id) removes the layers under id that change nothing in how it
	// draws and returns their ids.
	doc["simplify"] = func(id string) ([]string, error) {
		n, err := mustFind(id)
		if err != nil {
			return nil, err
		}
		removed, err := d.Simplify(n, meas)
		if err != nil {
			return nil, err
		}
		note(true, id)
		return removed, nil
	}

	// bounds(id) → {x, y, width, height} in document coordinates after
	// layout; bounds([ids]) → map by id. Unknown ids give null.
	doc["bounds"] = func(arg any) any {
		l := layout()
		if ids, ok := arg.([]any); ok {
			out := map[string]any{}
			for _, v := range ids {
				if id, ok := v.(string); ok {
					note(false, id)
					out[id] = layoutBounds(l, id)
				}
			}
			return out
		}
		id, _ := arg.(string)
		note(false, id)
		return layoutBounds(l, id)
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
		for k, v := range n.Props() {
			out[k] = scriptValue(v)
		}
		out["id"], out["type"] = n.ID, n.Type
		if len(n.Children()) > 0 {
			ids := make([]string, len(n.Children()))
			for i, c := range n.Children() {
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
		xf, okX := ble.Number(x)
		yf, okY := ble.Number(y)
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
			pos = len(parent.Children())
		}
		if len(at) > 0 && at[0] != nil {
			if pos, err = index(at[0]); err != nil {
				return false, err
			}
		}
		note(true, id)
		if from := n.Parent(); from != nil && from != parent {
			note(true, from.ID)
		}
		return true, d.MoveNode(n, parent, pos)
	}
	// clone(id, [{parent, at, x, y, children}]) copies a layer with fresh ids
	// and returns the copy's id. It goes after the original unless parent
	// (null for the top level) or at says otherwise; children: false copies the
	// layer alone. A copy is never a component origin, so cloning one gives an
	// independent layer; place an instance with doc.create("ref") instead. A
	// screen copied to the top level keeps its breakpoints.
	doc["clone"] = func(id string, opts ...map[string]any) (string, error) {
		n, err := mustFind(id)
		if err != nil {
			return "", err
		}
		var o map[string]any
		if len(opts) > 0 {
			o = opts[0]
		}
		parent, pos := n.Parent(), n.Index()+1
		if v, ok := o["parent"]; ok {
			if parent, err = mustParent(v); err != nil {
				return "", err
			}
			pos = len(d.Children)
			if parent != nil {
				pos = len(parent.Children())
			}
		}
		if v, ok := o["at"]; ok && v != nil {
			if pos, err = index(v); err != nil {
				return "", err
			}
		}
		cp := n.Clone()
		if deep, ok := o["children"]; ok {
			b, isBool := deep.(bool)
			if !isBool {
				return "", errors.New("clone: children must be true or false")
			}
			if !b {
				for _, k := range slices.Clone(cp.Children()) {
					k.Remove()
				}
			}
		}
		var screen *ble.ResponsiveScreen
		if n.Parent() == nil && parent == nil {
			screen = d.Responsive(n.ID)
		}
		screen = ble.ReIDScreen(cp, d.IDAllocator(), screen)
		cp.Each(func(c *ble.Node) bool { c.Set("reusable", nil); return true })
		for _, key := range []string{"x", "y"} {
			if v, ok := o[key]; ok {
				f, isNum := ble.Number(v)
				if !isNum {
					return "", fmt.Errorf("clone: %s must be a number", key)
				}
				cp.Set(key, f)
			}
		}
		d.Insert(parent, pos, cp)
		if screen != nil {
			d.SetResponsive(cp.ID, screen)
		}
		note(true, cp.ID)
		return cp.ID, nil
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
	doc["override"] = func(refID, path string) (any, error) {
		ref, err := mustInstance(refID)
		if err != nil {
			return nil, err
		}
		if o := ref.Override(path); o != nil {
			return scriptValue(o), nil
		}
		return nil, nil //nolint:nilnil // a script reads no override as null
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
		resolved, err := complete.overrides(ref, map[string]any{path: spec})
		if err != nil {
			return false, err
		}
		spec, _ = resolved[path].(map[string]any)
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

// treeProps says which properties doc.tree adds to each entry: all of them
// (except children) or the listed keys.
type treeProps struct {
	all  bool
	keys []string
}

func treePropsFrom(opts []map[string]any) (treeProps, error) {
	if len(opts) == 0 {
		return treeProps{}, nil
	}
	switch v := opts[0]["props"].(type) {
	case nil:
		return treeProps{}, nil
	case bool:
		return treeProps{all: v}, nil
	case []any:
		keys := make([]string, len(v))
		for i, item := range v {
			key, ok := item.(string)
			if !ok {
				return treeProps{}, errors.New("doc.tree props must be true or an array of property names")
			}
			keys[i] = key
		}
		return treeProps{keys: keys}, nil
	}
	return treeProps{}, errors.New("doc.tree props must be true or an array of property names")
}

func (p treeProps) addTo(entry map[string]any, n *ble.Node) {
	if p.all {
		for key, value := range n.Props() {
			entry[key] = scriptValue(value)
		}
		return
	}
	for _, key := range p.keys {
		if value, ok := n.Get(key); ok {
			entry[key] = scriptValue(value)
		}
	}
}

// scaleTargets reads doc.scale's first argument: one id or a list of ids.
func scaleTargets(arg any) (ids []string, single bool, err error) {
	switch v := arg.(type) {
	case string:
		return []string{v}, true, nil
	case []any:
		for _, item := range v {
			id, ok := item.(string)
			if !ok {
				return nil, false, errors.New("doc.scale needs a node id or an array of node ids")
			}
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			return ids, false, nil
		}
	}
	return nil, false, errors.New("doc.scale needs a node id or an array of node ids")
}

// scaleAnchor is the fixed point of a scale: opts.anchor is "topLeft" (the
// default, the top-left of the targets' joint bounds), "center", or {x, y} in
// document coordinates.
func scaleAnchor(laid *ble.LaidOut, ids []string, opts []map[string]any) (ble.Point, error) {
	var anchor any = "topLeft"
	if len(opts) > 0 && opts[0]["anchor"] != nil {
		anchor = opts[0]["anchor"]
	}
	if m, ok := anchor.(map[string]any); ok {
		x, okX := ble.Number(m["x"])
		y, okY := ble.Number(m["y"])
		if !okX || !okY {
			return ble.Point{}, errors.New("doc.scale anchor {x, y} needs numbers")
		}
		return ble.Point{X: x, Y: y}, nil
	}
	var joint ble.Rect
	for i, id := range ids {
		e := laid.Find(id)
		if e == nil {
			return ble.Point{}, fmt.Errorf("no node %q to scale", id)
		}
		box := laid.Boxes.At(e)
		if i == 0 {
			joint = box
			continue
		}
		right, bottom := max(joint.X+joint.W, box.X+box.W), max(joint.Y+joint.H, box.Y+box.H)
		joint.X, joint.Y = min(joint.X, box.X), min(joint.Y, box.Y)
		joint.W, joint.H = right-joint.X, bottom-joint.Y
	}
	switch anchor {
	case "topLeft":
		return ble.Point{X: joint.X, Y: joint.Y}, nil
	case "center":
		return ble.Point{X: joint.X + joint.W/2, Y: joint.Y + joint.H/2}, nil
	}
	return ble.Point{}, errors.New(`doc.scale anchor must be "topLeft", "center" or {x, y}`)
}
