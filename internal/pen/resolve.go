package pen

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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Theme is the effective axis->value map during evaluation.
type Theme map[string]string

// defaultTheme derives the document's default theme (first value of
// each axis, overridden by the app's ThemeOverride selection).
func (d *Document) defaultTheme() Theme {
	t := Theme{}
	for axis, values := range d.Themes {
		if len(values) > 0 {
			t[axis] = values[0]
		}
	}
	for axis, v := range d.ThemeOverride {
		if v != "" {
			t[axis] = v
		}
	}
	return t
}

// nodeTheme returns the theme in effect at a node (document default
// overridden by every ancestor's `theme` property, nearest last).
func (d *Document) nodeTheme(n *Node) Theme {
	var chain []*Node
	for p := n; p != nil; p = p.parent {
		chain = append(chain, p)
	}
	t := d.defaultTheme()
	for i := len(chain) - 1; i >= 0; i-- {
		if m, ok := chain[i].get("theme"); ok {
			if tm, ok := m.(map[string]any); ok {
				for k, v := range tm {
					if s, ok := v.(string); ok {
						t[k] = s
					}
				}
			}
		}
	}
	return t
}

// themeSatisfied reports whether a variable entry's theme constraint is
// satisfied by the effective theme.
func themeSatisfied(entry map[string]any, t Theme) bool {
	tm, ok := entry["theme"].(map[string]any)
	if !ok {
		return true
	}
	for axis, want := range tm {
		ws, _ := want.(string)
		if got, ok := t[axis]; !ok || got != ws {
			return false
		}
	}
	return true
}

// variableValue resolves a variable's value for a theme. The last
// themed entry satisfied wins; unthemed literal values apply directly.
func (d *Document) variableValue(name string, t Theme) (any, bool) {
	v, ok := d.Variables[name]
	if !ok || v == nil {
		return nil, false
	}
	if list, isList := v.Value.([]any); isList {
		for i := len(list) - 1; i >= 0; i-- {
			if entry, ok := list[i].(map[string]any); ok && themeSatisfied(entry, t) {
				return entry["value"], true
			}
		}
		return nil, false
	}
	return v.Value, true
}

// varName reports the variable a "$name" value references.
func varName(v any) (string, bool) {
	s, ok := v.(string)
	if ok && strings.HasPrefix(s, "$") && len(s) > 1 {
		return s[1:], true
	}
	return "", false
}

// Eval resolves a raw property value for a node+theme, following $name
// chains (bounded against cycles). It returns the literal value; the
// caller coerces to the property's expected type.
func (d *Document) Eval(v any, t Theme) (any, error) {
	for i := 0; i < 32; i++ {
		name, isVar := varName(v)
		if !isVar {
			return v, nil
		}
		next, ok := d.variableValue(name, t)
		if !ok {
			return nil, fmt.Errorf("unknown variable $%s", name)
		}
		v = next
	}
	return nil, errors.New("variable reference cycle")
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

// EvalStr resolves a property to a string.
func (d *Document) EvalStr(n *Node, prop string, t Theme) (string, bool) {
	raw, ok := n.get(prop)
	if !ok {
		return "", false
	}
	v, err := d.Eval(raw, t)
	if err != nil {
		return "", false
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

// EvalBool resolves a property to a boolean.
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

// ---------- component expansion ----------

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
}

// expandRef builds the visible tree for a ref node: the origin's clone
// with the ref's own props and descendants overrides applied. The
// returned root keeps the ref's id so selection addresses the instance.
func (d *Document) expandRef(ref *Node) *Expanded {
	origin := d.Reusable(ref.RefID())
	if origin == nil {
		return nil
	}
	root := d.instantiate(origin, ref)
	// Root identity and per-ref overrides.
	root.Node.ID = ref.ID
	mergeProps(root.Node, ref, map[string]bool{
		"ref": true, "descendants": true, "type": true, "children": true,
	})
	applyDescendants(d, root, ref)
	return root
}

// instantiate clones an origin subtree for an instance, expanding
// nested refs recursively.
func (d *Document) instantiate(origin *Node, ref *Node) *Expanded {
	e := &Expanded{Source: origin, Ref: ref, Node: &Node{ID: origin.ID, Type: origin.Type}}
	if origin.Props != nil {
		e.Node.Props = map[string]any{}
		for k, v := range origin.Props {
			e.Node.Props[k] = CloneValue(v)
		}
		// A clone is not itself a reusable origin.
		delete(e.Node.Props, "reusable")
	}
	for _, oc := range origin.Children {
		var ce *Expanded
		if oc.Type == "ref" {
			if sub := d.expandRef(oc); sub != nil {
				ce = sub
				ce.Source = oc // descendant keys use the ref's own id
			}
		} else {
			ce = d.instantiate(oc, ref)
		}
		if ce == nil {
			continue
		}
		ce.Parent = e
		e.Children = append(e.Children, ce)
		e.Node.Children = append(e.Node.Children, ce.Node)
	}
	return e
}

// mergeProps copies override props from ref onto the expanded node
// (skip is the set consumed by expansion itself).
func mergeProps(dst *Node, from *Node, skip map[string]bool) {
	for k, v := range from.Props {
		if skip[k] {
			continue
		}
		dst.Set(k, CloneValue(v))
	}
}

// applyDescendants applies a ref's descendants map to an expanded
// subtree. Keys are id paths relative to the expansion root; a
// slash-joined segment crosses into a nested instance.
func applyDescendants(d *Document, root *Expanded, ref *Node) {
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
		for _, seg := range strings.Split(path, "/") {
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
		applyDescendantSpec(d, target, spec, ref)
	}
}

// findExpanded locates a direct-or-deeper expanded child whose *source*
// id equals seg (descendant keys name origin ids, and nested-instance
// refs are addressed by their own id).
func findExpanded(e *Expanded, seg string) *Node {
	return findExpandedE(e, seg).Node
}

// findExpandedE returns the expanded child addressed by seg.
func findExpandedE(e *Expanded, seg string) *Expanded {
	var found *Expanded
	var visit func(x *Expanded)
	visit = func(x *Expanded) {
		if found != nil {
			return
		}
		for _, k := range x.Children {
			sid := k.Source.ID
			if k.Source.Type == "ref" {
				sid = k.Source.ID // ref descendants use the ref's id
			}
			if sid == seg {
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
func applyDescendantSpec(d *Document, target *Expanded, spec map[string]any, ref *Node) {
	if _, hasType := spec["type"]; hasType {
		repl, err := nodeFromAny(spec)
		if err != nil {
			return
		}
		target.Node.ID = repl.ID
		target.Node.Type = repl.Type
		target.Node.Props = repl.Props
		target.Node.Children = repl.Children
		target.Children = nil
		// Expand nested refs inside the replacement tree.
		target.Children, target.Node.Children = expandClones(d, target.Node.Children, ref, target)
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
			target.Node.Children = nodes
			target.Children, target.Node.Children = expandClones(d, nodes, ref, target)
		}
	}
	for k, v := range spec {
		if k == "children" || k == "id" {
			continue
		}
		target.Node.Set(k, CloneValue(v))
	}
}

// expandClones turns raw (replacement) children into expanded children,
// resolving nested refs.
func expandClones(d *Document, nodes []*Node, ref *Node, owner *Expanded) ([]*Expanded, []*Node) {
	var out []*Expanded
	var flat []*Node
	for _, n := range nodes {
		var e *Expanded
		if n.Type == "ref" {
			e = d.expandRef(n)
			if e == nil {
				continue
			}
			e.Source = n
		} else {
			e = &Expanded{Source: n, Ref: ref, Node: n}
			e.Children, e.Node.Children = expandClones(d, n.Children, ref, e)
		}
		e.Parent = owner
		out = append(out, e)
		flat = append(flat, e.Node)
	}
	return out, flat
}

// nodeFromAny rebuilds a Node from a decoded JSON object.
func nodeFromAny(v any) (*Node, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	cj := &nodeJSON{}
	if err := cj.UnmarshalJSON(b); err != nil {
		return nil, err
	}
	return nodeFromJSON(cj)
}
