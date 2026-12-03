package ble

// overrides.go: reading and editing the `descendants` overrides of a
// component instance. Keys are id paths relative to the instance; a
// slash-joined path crosses into a nested instance (see applyDescendants).

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Descendant is one node inside an instance's expansion that an override can
// address.
type Descendant struct {
	Path string
	Type string
	Name string
}

// InstanceDescendants lists the nodes inside an instance's expansion that
// overrides can address.
func (d *Document) InstanceDescendants(ref *Node) ([]Descendant, error) {
	root, err := d.instanceRoot(ref)
	if err != nil {
		return nil, err
	}
	var out []Descendant
	var walk func(e *Expanded, prefix string)
	walk = func(e *Expanded, prefix string) {
		for _, k := range e.Children {
			out = append(out, Descendant{Path: prefix + k.Source.ID, Type: k.Node.Type, Name: k.Node.Str("name")})
			next := prefix
			if k.Source.Type == "ref" {
				next += k.Source.ID + "/"
			}
			walk(k, next)
		}
	}
	walk(root, "")
	return out, nil
}

func (d *Document) instanceRoot(ref *Node) (*Expanded, error) {
	if ref.Type != "ref" {
		return nil, fmt.Errorf("%q is not a component instance", ref.ID)
	}
	root := d.expandRef(ref)
	if root == nil {
		return nil, fmt.Errorf("instance %q targets missing component %q", ref.ID, ref.RefID())
	}
	return root, nil
}

func (d *Document) checkDescendantPath(ref *Node, path string) error {
	target, err := d.instanceRoot(ref)
	if err != nil {
		return err
	}
	for _, seg := range strings.Split(path, "/") {
		if target = findExpandedE(target, seg); target == nil {
			return fmt.Errorf("instance %q has no descendant %q", ref.ID, path)
		}
	}
	return nil
}

func (n *Node) descendantsMap() map[string]any {
	m, _ := n.props["descendants"].(map[string]any)
	return m
}

// Override returns a copy of the override an instance holds for the
// descendant at path, or nil when it has none.
func (n *Node) Override(path string) map[string]any {
	spec, ok := n.descendantsMap()[path].(map[string]any)
	if !ok {
		return nil
	}
	return CloneValue(spec).(map[string]any)
}

// SetOverride merges property overrides into the descendant at path.
// Replacing a descendant's type or children is done by writing the
// descendants map directly.
func (d *Document) SetOverride(ref *Node, path string, props map[string]any) error {
	if len(props) == 0 {
		return errors.New("override needs at least one property")
	}
	for _, reserved := range []string{"id", "type", "children"} {
		if _, ok := props[reserved]; ok {
			return fmt.Errorf("override cannot set %q", reserved)
		}
	}
	if err := d.checkDescendantPath(ref, path); err != nil {
		return err
	}
	all := map[string]any{}
	for k, v := range ref.descendantsMap() {
		all[k] = v
	}
	spec := ref.Override(path)
	if spec == nil {
		spec = map[string]any{}
	}
	for k, v := range props {
		spec[k] = CloneValue(v)
	}
	all[path] = spec
	ref.Set("descendants", all)
	return nil
}

// ClearOverride removes the override at path, or only the named
// properties of it. It reports whether anything was removed.
func (d *Document) ClearOverride(ref *Node, path string, keys ...string) bool {
	spec := ref.Override(path)
	if spec == nil {
		return false
	}
	changed := false
	if len(keys) == 0 {
		spec, changed = nil, true
	}
	for _, k := range keys {
		if _, ok := spec[k]; ok {
			delete(spec, k)
			changed = true
		}
	}
	if !changed {
		return false
	}
	all := map[string]any{}
	for k, v := range ref.descendantsMap() {
		all[k] = v
	}
	if len(spec) == 0 {
		delete(all, path)
	} else {
		all[path] = spec
	}
	if len(all) == 0 {
		ref.Set("descendants", nil)
	} else {
		ref.Set("descendants", all)
	}
	return true
}

// ReplaceDescendant swaps the instance descendant at path for repl by
// writing a replacement (an override carrying `type`). A reusable repl
// that exists in the document is placed as an instance of it. The
// replacement keeps the descendant's id so its path stays addressable.
func (d *Document) ReplaceDescendant(ref *Node, path string, repl *Node) error {
	if err := d.checkDescendantPath(ref, path); err != nil {
		return err
	}
	b, err := json.Marshal(repl)
	if err != nil {
		return fmt.Errorf("marshal replacement: %w", err)
	}
	spec := map[string]any{}
	if err := json.Unmarshal(b, &spec); err != nil {
		return fmt.Errorf("unmarshal replacement: %w", err)
	}
	if repl.Reusable() && d.Find(repl.ID) != nil {
		spec = map[string]any{"type": "ref", "ref": repl.ID}
	}
	delete(spec, "reusable")
	delete(spec, "x")
	delete(spec, "y")
	spec["id"] = path[strings.LastIndex(path, "/")+1:]
	all := map[string]any{}
	for k, v := range ref.descendantsMap() {
		all[k] = v
	}
	all[path] = spec
	ref.Set("descendants", all)
	return nil
}
