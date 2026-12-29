package ble

// resolve.go: variables, themes and component-instance expansion.
//
// Property values may be literal or "$name" variable references.
// Variables have a type (boolean|color|number|string) and either a
// literal value or a themed list where the last entry whose theme
// matches the node's effective theme wins. A node's `theme` property
// overrides axes for itself and its subtree.
//
// A "ref" node clones its reusable origin and applies: own props as
// overrides, the `descendants` map for nested overrides (slash-joined
// id paths), full descendant replacement when `type` is present, and
// children-list replacement when `children` is present.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Theme is a node's effective theme: axis name to mode.
type Theme map[string]string

// Within is t on the axes given with their modes: each axis that has modes
// on its mode in t when that is one of them, else on its first. Axes without
// modes are left out.
func (t Theme) Within(axes map[string][]string) Theme {
	out := Theme{}
	for axis, modes := range axes {
		if len(modes) == 0 {
			continue
		}
		out[axis] = t[axis]
		if !slices.Contains(modes, out[axis]) {
			out[axis] = modes[0]
		}
	}
	return out
}

// label names the theme's modes for messages, such as "mode Dark".
func (t Theme) label() string {
	if len(t) == 0 {
		return "the selected theme"
	}
	parts := make([]string, 0, len(t))
	for _, axis := range slices.Sorted(maps.Keys(t)) {
		parts = append(parts, axis+" "+t[axis])
	}
	return strings.Join(parts, ", ")
}

// DefaultTheme derives the document's default theme (first value of
// each axis, overridden by the app's ThemeOverride selection).
func (d *Document) DefaultTheme() Theme {
	t := Theme{}
	for _, axes := range []iter.Seq[string]{maps.Keys(d.Themes), maps.Keys(d.ThemeOverride)} {
		for axis := range axes {
			if mode, ok := d.defaultAxis(axis); ok {
				t[axis] = mode
			}
		}
	}
	return t
}

// SetFrameTheme shows the top-level layer id in theme's modes. An empty theme
// shows it as the document has it again.
func (d *Document) SetFrameTheme(id string, theme Theme) {
	if len(theme) == 0 {
		delete(d.FrameThemes, id)
		return
	}
	if d.FrameThemes == nil {
		d.FrameThemes = map[string]Theme{}
	}
	d.FrameThemes[id] = maps.Clone(theme)
}

// KeepView carries over how the document d takes the place of was being
// looked at: its theme selection and the sizes its screens were shown at.
func (d *Document) KeepView(from *Document) {
	d.ThemeOverride, d.FrameThemes, d.FrameViewports = from.ThemeOverride, from.FrameThemes, from.FrameViewports
}

// NodeTheme returns the theme in effect at a node (document default
// overridden by every ancestor's `theme` property, nearest last, with
// FrameThemes applied over the top-level one).
func (d *Document) NodeTheme(n *Node) Theme {
	var chain []*Node
	for p := n; p != nil; p = p.parent {
		chain = append(chain, p)
	}
	return d.themeAlong(chain)
}

func (d *Document) defaultAxis(axis string) (string, bool) {
	if v := d.ThemeOverride[axis]; v != "" {
		return v, true
	}
	if values := d.Themes[axis]; len(values) > 0 {
		return values[0], true
	}
	return "", false
}

// themeSatisfied reports whether a variable entry's theme constraint is
// satisfied by the effective theme. A non-nil owner supplies its default
// theme for axes t does not set.
func themeSatisfied(entry map[string]any, t Theme, owner *Document) bool {
	tm, ok := entry["theme"].(map[string]any)
	if !ok {
		return true
	}
	for axis, want := range tm {
		ws, _ := want.(string)
		got, ok := t[axis]
		if !ok && owner != nil {
			got, ok = owner.defaultAxis(axis)
		}
		if !ok || got != ws {
			return false
		}
	}
	return true
}

// VariableValue resolves a variable's value for a theme. The last
// themed entry satisfied wins; unthemed literal values apply directly.
func (d *Document) VariableValue(name string, t Theme) (any, bool) {
	owner, v := d.VariableDefinition(name)
	if v == nil {
		return nil, false
	}
	return v.valueFor(t, owner)
}

// valueFor is the value v, a variable of owner, has in theme t.
func (v *Variable) valueFor(t Theme, owner *Document) (any, bool) {
	if list, isList := v.Value.([]any); isList {
		for _, l := range slices.Backward(list) {
			if entry, ok := l.(map[string]any); ok && themeSatisfied(entry, t, owner) {
				return entry["value"], true
			}
		}
		return nil, false
	}
	return v.Value, true
}

// VariableDefinition finds the variable name names, following "alias:"
// qualifiers through the imported libraries, and the document defining it.
// Both are nil when an alias is not loaded; the variable alone is nil when the
// name is not defined.
func (d *Document) VariableDefinition(name string) (*Document, *Variable) {
	for {
		alias, rest, qualified := strings.Cut(name, ":")
		if !qualified {
			return d, d.Variables[name]
		}
		d = d.Library(alias)
		if d == nil {
			return nil, nil
		}
		name = rest
	}
}

// AvailableThemes returns every theme axis's modes, including those of the
// attached design system.
func (d *Document) AvailableThemes() map[string][]string {
	axes := cloneStringSlices(d.Themes)
	if axes == nil {
		axes = map[string][]string{}
	}
	if d.Blueline != nil {
		if lib := d.Library(d.Blueline.DesignSystemAlias); lib != nil {
			for axis, values := range lib.Themes {
				for _, value := range values {
					if !slices.Contains(axes[axis], value) {
						axes[axis] = append(axes[axis], value)
					}
				}
			}
		}
	}
	return axes
}

// VarName returns the variable name a "$name" reference points at.
func VarName(v any) (string, bool) {
	s, ok := v.(string)
	if ok && strings.HasPrefix(s, "$") && len(s) > 1 {
		return s[1:], true
	}
	return "", false
}

// Eval resolves a raw property value for a node+theme, following $name
// chains (detecting cycles). It returns the literal value; the
// caller coerces to the property's expected type.
func (d *Document) Eval(v any, t Theme) (any, error) {
	v, _, err := d.evalOwned(v, t)
	return v, err
}

// evalOwned retains the final literal's owner for relative asset URLs.
func (d *Document) evalOwned(v any, t Theme) (any, *Document, error) {
	prefix := ""
	type variableKey struct {
		owner *Document
		value *Variable
	}
	// A chain of references is rarely longer than a semantic token over a
	// base one.
	var few [4]variableKey
	seen := few[:0]
	for {
		name, isVar := VarName(v)
		if !isVar {
			return v, d, nil
		}
		owner, definition := d.VariableDefinition(name)
		if definition == nil {
			return nil, nil, fmt.Errorf("unknown variable $%s%s", prefix, name)
		}
		next, ok := definition.valueFor(t, owner)
		if !ok {
			return nil, nil, fmt.Errorf("variable $%s%s has no value for %s", prefix, name, t.label())
		}
		key := variableKey{owner, definition}
		if slices.Contains(seen, key) {
			return nil, nil, errors.New("variable reference cycle")
		}
		seen = append(seen, key)
		if i := strings.LastIndexByte(name, ':'); i >= 0 {
			prefix += name[:i+1]
		}
		v = next
		d = owner
	}
}

// EvalNum resolves a property to a number (variables may be number
// type; numeric strings coerce).
func (d *Document) EvalNum(n *Node, prop string, t Theme) (float64, bool) {
	raw, ok := n.get(prop)
	if !ok {
		return 0, false
	}
	v, err := d.Eval(raw, t)
	if err != nil {
		return 0, false
	}
	if f, ok := Number(v); ok {
		return f, true
	}
	if s, ok := v.(string); ok {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

// StrokeLinecap resolves the node's stroke end style. Older documents carry
// strokeCap, which is read when strokeLinecap is absent.
func (d *Document) StrokeLinecap(n *Node, t Theme) (string, bool) {
	return d.evalStrAlias(n, "strokeLinecap", "strokeCap", t)
}

// StrokeLinejoin resolves the node's stroke corner style, reading the older
// strokeJoin when strokeLinejoin is absent.
func (d *Document) StrokeLinejoin(n *Node, t Theme) (string, bool) {
	return d.evalStrAlias(n, "strokeLinejoin", "strokeJoin", t)
}

func (d *Document) evalStrAlias(n *Node, prop, legacy string, t Theme) (string, bool) {
	if _, ok := n.get(prop); ok {
		return d.EvalStr(n, prop, t)
	}
	return d.EvalStr(n, legacy, t)
}

// EvalStr resolves prop for the node and theme as text, formatting a number or
// bool. Text content and names are never variable references, so a leading
// "$" there is kept.
func (d *Document) EvalStr(n *Node, prop string, t Theme) (string, bool) {
	raw, ok := n.get(prop)
	if !ok {
		return "", false
	}
	v := raw
	if !literalProp(prop) {
		var err error
		if v, err = d.Eval(raw, t); err != nil {
			return "", false
		}
	}
	switch s := v.(type) {
	case string:
		return s, true
	case json.Number:
		return s.String(), true
	case bool:
		return strconv.FormatBool(s), true
	}
	if f, ok := Number(v); ok {
		return strconv.FormatFloat(f, 'f', -1, 64), true
	}
	return "", false
}

// EvalBool resolves prop for the node and theme as a bool. The strings "true"
// and "false" count, and so does a number, true when it is not 0.
func (d *Document) EvalBool(n *Node, prop string, t Theme) (bool, bool) {
	raw, ok := n.get(prop)
	if !ok {
		return false, false
	}
	v, err := d.Eval(raw, t)
	if err != nil {
		return false, false
	}
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		if b == "true" {
			return true, true
		}
		if b == "false" {
			return false, true
		}
	}
	if f, ok := Number(v); ok {
		return f != 0, true
	}
	return false, false
}

// Expanded wraps a clone produced from a ref: it remembers which source
// (origin) node and which ref produced each expanded node for
// descendant-override keying, inspector display and detach.
type Expanded struct {
	Node        *Node     // expanded clone (rendered)
	Source      *Node     // origin node it derives from
	Ref         *Node     // top ref node responsible for this subtree
	Parent      *Expanded // expanded parent (nil at expansion root)
	Children    []*Expanded
	ScriptError error // script node run error, surfaced on canvas+inspector

	// While an instance expands: the artwork still to be scaled here, the
	// properties instances wrote, and the instance whose override authored the
	// layer. Instances are numbered by depth from 1, and 0 means none.
	fits    []artFit
	written map[string]int
	by      int

	// collapsed marks a layer a breakpoint shows or hides while it is hidden:
	// it takes no space.
	collapsed bool

	// Set on the root of a copy of a screen shown at all its sizes: the
	// breakpoint it is at, and how far it stands from the screen.
	copyOf string
	shift  Point

	// Set by a layout: the slash-joined ids from the top, the top-level node
	// it is in and its box. index is its place in the layout's states.
	path  string
	root  *Expanded
	box   Rect
	index int
}

// Writable is the node an edit of e writes to: Source where a breakpoint laid
// e out as a copy of it, else Node.
func (e *Expanded) Writable() *Node {
	if e.Ref == nil && e.Source != nil {
		return e.Source
	}
	return e.Node
}

// InstanceOwner returns the component instance that e is, or is inside, and e's
// path below it, the key of its descendants map: "" for the instance itself.
// The instance is nil for a layer outside any.
func (e *Expanded) InstanceOwner() (*Node, string) {
	// the outermost expanded ancestor that is itself an instance root
	var root *Expanded
	for cur := e; cur != nil; cur = cur.Parent {
		if cur.Ref != nil && cur.Node.ID == cur.Ref.ID {
			root = cur
		}
	}
	if root == nil {
		return nil, ""
	}
	var segs []string
	for cur := e; cur != nil && cur != root; cur = cur.Parent {
		segs = append(segs, cur.Source.ID)
	}
	slices.Reverse(segs)
	return root.Ref, strings.Join(segs, "/")
}

// expandRef builds the visible tree for a ref node: the origin's clone
// with the ref's own props and descendants overrides applied. The
// returned root keeps the ref's id so selection addresses the instance.
func (d *Document) expandRef(ref *Node) *Expanded {
	var o origins
	return o.expandRef(d, ref)
}

// origins expands refs, remembering the components it finds: a design shows
// the same few many times over. It must not outlive a change to them. The
// zero value is ready to use.
type origins struct {
	found map[string]*Node
	props map[originKey]map[string]any
	// depth counts the instances being expanded, and fitting notes that one of
	// them placed artwork.
	depth   int
	fitting bool
	// responsive is what the layout being expanded applies of the breakpoints.
	responsive responsiveLayout
}

type originKey struct {
	node     *Node
	prefix   string
	keepMark bool
}

func (o *origins) find(d *Document, id string) *Node {
	n, ok := o.found[id]
	if !ok {
		n = d.Reusable(id)
		if o.found == nil {
			o.found = map[string]*Node{}
		}
		o.found[id] = n
	}
	return n
}

// clone is origin's copy for an instance, without its children: the same
// property values, which Set copies before it changes them. A copy is not
// itself a reusable origin unless keepMark is set.
func (o *origins) clone(origin *Node, prefix string, keepMark bool) *Node {
	n := &Node{ID: origin.ID, Type: origin.Type, shared: 1}
	if prefix == "" && (keepMark || !origin.Has("reusable")) {
		n.props = origin.shareProps()
		return n
	}
	key := originKey{origin, prefix, keepMark}
	props, ok := o.props[key]
	if !ok {
		props = originProps(origin, prefix)
		if !keepMark {
			delete(props, "reusable")
		}
		if o.props == nil {
			o.props = map[originKey]map[string]any{}
		}
		o.props[key] = props
	}
	n.props = props
	return n
}

// expandRef expands ref. Artwork is scaled once the whole instance is built,
// as only then are the modes around each artboard known.
func (o *origins) expandRef(d *Document, ref *Node) *Expanded {
	o.depth++
	root := o.expandInstance(d, ref)
	o.depth--
	if root != nil && o.depth == 0 && o.fitting {
		o.fitting = false
		theme := d.DefaultTheme()
		if ref.parent != nil {
			theme = d.NodeTheme(ref.parent)
		}
		d.fitExpansion(root, theme, ref.parent == nil)
	}
	return root
}

func (o *origins) expandInstance(d *Document, ref *Node) *Expanded {
	origin := o.find(d, ref.RefID())
	if origin == nil {
		return nil
	}
	prefix := ""
	if i := strings.LastIndexByte(ref.RefID(), ':'); i >= 0 {
		prefix = ref.RefID()[:i+1]
	}
	root := o.instantiate(d, origin, ref, prefix)
	if root == nil {
		return nil
	}
	root.Node.ID = ref.ID
	if target := o.find(d, ref.RefID()); target.Artboard() {
		w, _ := root.Node.get("width")
		h, _ := root.Node.get("height")
		root.fits = append(root.fits, artFit{depth: o.depth, width: w, height: h})
		o.fitting = true
	}
	for k, v := range ref.props {
		switch k {
		case "ref", "descendants", "type", "children":
		default:
			o.write(root, k, v)
		}
	}
	o.applyDescendants(d, root, ref)
	return root
}

// instantiate clones an origin subtree for an instance, expanding
// nested refs recursively. The clone shares the origin's property values,
// which never change once set.
func (o *origins) instantiate(d *Document, origin *Node, ref *Node, prefix string) *Expanded {
	if origin.Type == "ref" {
		variant := o.clone(origin, prefix, false)
		root := o.expandRef(d, variant)
		if root == nil {
			return nil
		}
		root.rebind(variant, ref)
		root.Source = origin
		return root
	}
	e := &Expanded{Source: origin, Ref: ref, Node: o.clone(origin, prefix, false)}
	if len(origin.children) > 0 {
		e.Children = make([]*Expanded, 0, len(origin.children))
		e.Node.children = make([]*Node, 0, len(origin.children))
	}
	for _, oc := range origin.children {
		var ce *Expanded
		if oc.Type == "ref" {
			qualified := o.clone(oc, prefix, true)
			if sub := o.expandRef(d, qualified); sub != nil {
				ce = sub
				ce.Source = oc
			}
		} else {
			ce = o.instantiate(d, oc, ref, prefix)
		}
		if ce == nil {
			continue
		}
		ce.Parent = e
		e.Children = append(e.Children, ce)
		e.Node.children = append(e.Node.children, ce.Node)
	}
	return e
}

// rebind makes to the instance of everything from was, in e and below.
func (e *Expanded) rebind(from, to *Node) {
	if e.Ref == from {
		e.Ref = to
	}
	for _, child := range e.Children {
		child.rebind(from, to)
	}
}

// originProps is a copy of origin's own properties, with a library's
// references qualified, before consumer-authored overrides are merged.
func originProps(origin *Node, prefix string) map[string]any {
	if origin.props == nil {
		return nil
	}
	if prefix == "" {
		return maps.Clone(origin.props)
	}
	props := MapVariableRefs(origin.props, func(name string) string { return prefix + name }).(map[string]any)
	var qualifyRefs func(any)
	qualifyRefs = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			for key, item := range value {
				if key == "ref" {
					if id, ok := item.(string); ok {
						value[key] = prefix + id
					}
				} else if key != "theme" {
					qualifyRefs(item)
				}
			}
		case []any:
			for _, item := range value {
				qualifyRefs(item)
			}
		}
	}
	qualifyRefs(props)
	rebaseImageURLsInPlace(props, origin.doc.dir, "")
	return props
}

// applyDescendants applies a ref's descendants map to an expanded
// subtree. Keys are id paths relative to the expansion root; a
// slash-joined segment crosses into a nested instance.
func (o *origins) applyDescendants(d *Document, root *Expanded, ref *Node) {
	raw, ok := ref.get("descendants")
	if !ok {
		return
	}
	desc, ok := raw.(map[string]any)
	if !ok {
		return
	}
	for _, path := range slices.Sorted(maps.Keys(desc)) {
		spec, ok := desc[path].(map[string]any)
		if !ok {
			continue
		}
		target := root
		found := true
		for seg := range strings.SplitSeq(path, "/") {
			next := findExpandedE(target, seg)
			if next == nil {
				found = false
				break
			}
			target = next
		}
		if !found {
			continue
		}
		o.applyDescendantSpec(d, target, spec, ref)
	}
}

func findExpandedE(e *Expanded, seg string) *Expanded {
	var found *Expanded
	var visit func(x *Expanded)
	visit = func(x *Expanded) {
		if found != nil {
			return
		}
		for _, k := range x.Children {
			if k.Source.ID == seg {
				found = k
				return
			}
		}
		for _, k := range x.Children {
			visit(k)
			if found != nil {
				return
			}
		}
	}
	visit(e)
	return found
}

// applyDescendantSpec merges one descendants entry: property override
// (no type), full replacement (type present), or children replacement
// (children present without type).
func (o *origins) applyDescendantSpec(d *Document, target *Expanded, spec map[string]any, ref *Node) {
	if _, hasType := spec["type"]; hasType {
		repl, err := nodeFromAny(spec)
		if err != nil {
			return
		}
		if repl.ID == "" {
			repl.ID = target.Node.ID
		}
		if repl.Type == "ref" {
			if replacement := o.expandRef(d, repl); replacement != nil {
				target.Node, target.Children = replacement.Node, replacement.Children
				target.fits, target.written, target.by = replacement.fits, replacement.written, o.depth
				for _, child := range target.Children {
					child.Parent = target
				}
			}
			return
		}
		target.by, target.written = o.depth, nil
		target.Node.ID = repl.ID
		target.Node.Type = repl.Type
		target.Node.props, target.Node.shared = repl.props, 0
		target.Node.children = repl.children
		target.Children, target.Node.children = o.expandClones(d, target.Node.children, ref, target)
		return
	}
	if rawKids, hasKids := spec["children"]; hasKids {
		if list, ok := rawKids.([]any); ok {
			var nodes []*Node
			for _, item := range list {
				if cn, err := nodeFromAny(item); err == nil {
					nodes = append(nodes, cn)
				}
			}
			target.Node.children = nodes
			target.Children, target.Node.children = o.expandClones(d, nodes, ref, target)
			for _, child := range target.Children {
				child.by = o.depth
			}
		}
	}
	for k, v := range spec {
		if k == "children" || k == "id" {
			continue
		}
		o.write(target, k, v)
	}
}

// write sets a property the instance being expanded gives the layer. Only
// artwork needs to know who wrote what, and it is expanded before any instance
// writes to it, so other instances skip the record.
func (o *origins) write(e *Expanded, key string, value any) {
	e.Node.Set(key, value)
	if !o.fitting {
		return
	}
	if e.written == nil {
		e.written = map[string]int{}
	}
	// Outer instances write last and reach further.
	e.written[key] = o.depth
}

// wroteBy reports whether the instance at depth, or one around it, wrote key.
func (e *Expanded) wroteBy(key string, depth int) bool {
	by := e.written[key]
	return by > 0 && by <= depth
}

// expandClones turns raw (replacement) children into expanded children,
// resolving nested refs.
func (o *origins) expandClones(d *Document, nodes []*Node, ref *Node, owner *Expanded) ([]*Expanded, []*Node) {
	var out []*Expanded
	var flat []*Node
	for _, n := range nodes {
		var e *Expanded
		if n.Type == "ref" {
			e = o.expandRef(d, n)
			if e == nil {
				continue
			}
			e.Source = n
		} else {
			e = &Expanded{Source: n, Ref: ref, Node: n}
			e.Children, e.Node.children = o.expandClones(d, n.children, ref, e)
		}
		e.Parent = owner
		out = append(out, e)
		flat = append(flat, e.Node)
	}
	return out, flat
}

func nodeFromAny(v any) (*Node, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal node: %w", err)
	}
	return decodeNode(b)
}

// FontUse is one font family the document requests and the ids of the nodes
// that use it.
type FontUse struct {
	Family  string
	NodeIDs []string
}

// FontUses lists the font family values the document's text and note nodes
// request, in order of first use. Token-bound values are resolved in the mode
// in effect at each node.
func (d *Document) FontUses() []FontUse {
	uses := make([]FontUse, 0, len(d.Children))
	for _, root := range d.Children {
		uses = append(uses, d.LayerFontUses(root)...)
	}
	return MergeFontUses(uses)
}

// LayerFontUses is what FontUses finds inside the top-level layer root,
// including the text of its component instances. Scripts are not run.
func (d *Document) LayerFontUses(root *Node) []FontUse {
	e := d.expandAuthored(root)
	if e == nil {
		return nil
	}
	return d.ExpandedFontUses(e)
}

// ExpandedFontUses is LayerFontUses for a layer that is already expanded. Text
// inside a component instance is listed under the instance, which is the layer
// that can be selected.
func (d *Document) ExpandedFontUses(root *Expanded) []FontUse {
	var uses []FontUse
	themes := d.NewThemeCache()
	var walk func(e *Expanded, instance string)
	walk = func(e *Expanded, instance string) {
		if instance == "" && e.Ref != nil {
			instance = e.Node.ID
		}
		if n := e.Node; n.Type == "text" || n.Type == "note" {
			family, ok := d.EvalStr(n, "fontFamily", themes.At(e))
			if family = strings.TrimSpace(family); ok && family != "" {
				uses = append(uses, FontUse{Family: family, NodeIDs: []string{cmp.Or(instance, n.ID)}})
			}
		}
		for _, child := range e.Children {
			walk(child, instance)
		}
	}
	walk(root, "")
	uses = MergeFontUses(uses)
	for i := range uses {
		uses[i].NodeIDs = slices.Compact(uses[i].NodeIDs)
	}
	return uses
}

// MergeFontUses joins the uses of one family, whatever its case, under the
// spelling it first appears in.
func MergeFontUses(uses []FontUse) []FontUse {
	var out []FontUse
	index := map[string]int{}
	for _, u := range uses {
		key := strings.ToLower(u.Family)
		i, seen := index[key]
		if !seen {
			i = len(out)
			index[key] = i
			out = append(out, FontUse{Family: u.Family})
		}
		out[i].NodeIDs = append(out[i].NodeIDs, u.NodeIDs...)
	}
	return out
}
