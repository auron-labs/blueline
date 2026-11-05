package pen

// variables.go: variable CRUD (typed bindings, rename propagation,
// duplicate/delete), theme-axis editing helpers, invalid-reference
// reporting, and cross-document clipboard support — TOKEN-01..03,
// LIB-03.

import (
	"encoding/json"
	"fmt"
)

// VariableTypes is the schema's set of variable kinds.
var VariableTypes = []string{"color", "number", "string", "boolean"}

// AddVariable creates a variable with a unique name.
func (d *Document) AddVariable(vtype string, value any) *Variable {
	if d.Variables == nil {
		d.Variables = map[string]*Variable{}
	}
	name := vtype
	for i := 1; ; i++ {
		if _, taken := d.Variables[name]; !taken {
			break
		}
		name = fmt.Sprintf("%s-%d", vtype, i)
	}
	v := &Variable{Type: vtype, Value: value}
	d.Variables[name] = v
	return v
}

// DeleteVariable removes a variable; bound properties fall back to
// their raw "$name" which resolves as missing — reported by
// MissingVariables.
func (d *Document) DeleteVariable(name string) {
	delete(d.Variables, name)
}

// DuplicateVariable clones a variable under a fresh name.
func (d *Document) DuplicateVariable(name string) {
	v := d.Variables[name]
	if v == nil {
		return
	}
	cp := &Variable{Type: v.Type, Value: CloneValue(v.Value)}
	d.Variables[d.freshVarName(name)] = cp
}

func (d *Document) freshVarName(base string) string {
	name := base + "-copy"
	for i := 1; ; i++ {
		if _, taken := d.Variables[name]; !taken {
			return name
		}
		name = fmt.Sprintf("%s-copy%d", base, i)
	}
}

// RenameVariable renames a variable and rewrites every "$old" property
// reference in the document (TOKEN-01: rename keeps bindings alive).
func (d *Document) RenameVariable(old, new string) error {
	if old == new {
		return nil
	}
	if _, ok := d.Variables[old]; !ok {
		return fmt.Errorf("no variable $%s", old)
	}
	if _, clash := d.Variables[new]; clash {
		return fmt.Errorf("variable $%s already exists", new)
	}
	d.Variables[new] = d.Variables[old]
	delete(d.Variables, old)
	oldRef, newRef := "$"+old, "$"+new
	d.EachNode(func(n *Node) bool {
		for k, v := range n.Props {
			if s, ok := v.(string); ok && s == oldRef {
				n.Set(k, newRef)
			}
		}
		return true
	})
	// rebind other variables that alias this one
	for _, v := range d.Variables {
		if s, ok := v.Value.(string); ok && s == oldRef {
			v.Value = newRef
		}
		if themed, ok := v.Value.([]any); ok {
			for _, e := range themed {
				if m, ok := e.(map[string]any); ok {
					if s2, ok2 := m["value"].(string); ok2 && s2 == oldRef {
						m["value"] = newRef
					}
				}
			}
		}
	}
	return nil
}

// MissingVariables reports variable references with no definition —
// the invalid-reference surface for TOKEN-01.
func (d *Document) MissingVariables() []string {
	seen := map[string]bool{}
	var out []string
	report := func(raw any) {
		if name, ok := varName(raw); ok && d.Variables[name] == nil && !seen[name] {
			seen[name] = true
			out = append(out, "$"+name)
		}
	}
	d.EachNode(func(n *Node) bool {
		for _, v := range n.Props {
			report(v)
		}
		return true
	})
	for _, v := range d.Variables {
		report(v.Value)
		if themed, ok := v.Value.([]any); ok {
			for _, e := range themed {
				if m, ok := e.(map[string]any); ok {
					report(m["value"])
				}
			}
		}
	}
	return out
}

// ---------- cross-document clipboard ----------

// ClipboardDependencies gathers the reusable origins and variables a copied
// subtree needs so pasting into another document can carry them
// (LIB-03).
func (d *Document) ClipboardDependencies(nodes []*Node) (defs []*Node, vars map[string]*Variable) {
	vars = map[string]*Variable{}
	seenDef := map[string]bool{}
	var grabRefs func(n *Node)
	grabRefs = func(n *Node) {
		if n.Type == "ref" {
			if o := d.Reusable(n.RefID()); o != nil && !seenDef[o.ID] {
				seenDef[o.ID] = true
				defs = append(defs, o)
				grabRefs(o) // nested components inside the origin
			}
		}
		for _, v := range n.Props {
			if name, ok := varName(v); ok {
				if vv := d.Variables[name]; vv != nil {
					vars[name] = &Variable{Type: vv.Type, Value: CloneValue(vv.Value)}
				}
			}
		}
		for _, ch := range n.Children {
			grabRefs(ch)
		}
	}
	for _, n := range nodes {
		grabRefs(n)
	}
	// variables referenced inside defs also travel
	for _, o := range defs {
		grabRefs(o)
	}
	return defs, vars
}

// MergeClipboardDependencies installs carried component origins and variables into
// this document for a paste. Conflicting variable names with different
// values import under a "-copy" suffix and the pasted nodes' refs are
// rewritten to it — both values are preserved (LIB-03).
func (d *Document) MergeClipboardDependencies(defs []*Node, vars map[string]*Variable, nodes []*Node) []string {
	var notes []string
	for _, o := range defs {
		if d.Reusable(o.ID) == nil && d.Find(o.ID) == nil {
			d.AddChild(nil, o.Clone())
		}
	}
	rewrite := map[string]string{}
	for name, v := range vars {
		cur := d.Variables[name]
		if cur == nil {
			if d.Variables == nil {
				d.Variables = map[string]*Variable{}
			}
			d.Variables[name] = &Variable{Type: v.Type, Value: CloneValue(v.Value)}
			continue
		}
		a, _ := json.Marshal(cur.Value)
		b, _ := json.Marshal(v.Value)
		if string(a) != string(b) || cur.Type != v.Type {
			fresh := d.freshVarName(name)
			d.Variables[fresh] = &Variable{Type: v.Type, Value: CloneValue(v.Value)}
			rewrite["$"+name] = "$" + fresh
			notes = append(notes, fmt.Sprintf("variable $%s kept both: incoming is $%s", name, fresh))
		}
	}
	if len(rewrite) > 0 {
		var walk func(n *Node)
		walk = func(n *Node) {
			for k, v := range n.Props {
				if s, ok := v.(string); ok {
					if r, ok2 := rewrite[s]; ok2 {
						n.Set(k, r)
					}
				}
			}
			for _, ch := range n.Children {
				walk(ch)
			}
		}
		for _, n := range nodes {
			walk(n)
		}
	}
	return notes
}

// ---------- theme axes ----------

// AddThemeAxis registers a new axis with its first value.
func (d *Document) AddThemeAxis(axis, value string) {
	if d.Themes == nil {
		d.Themes = map[string][]string{}
	}
	if len(d.Themes[axis]) == 0 {
		d.Themes[axis] = []string{value}
	}
}

// AddThemeValue appends a value to an existing axis.
func (d *Document) AddThemeValue(axis, value string) {
	for _, v := range d.Themes[axis] {
		if v == value {
			return
		}
	}
	d.Themes[axis] = append(d.Themes[axis], value)
}

// SetNodeTheme writes the node-level theme override map (per-axis
// values or "" to inherit) — TOKEN-02 local overrides.
func (n *Node) SetNodeTheme(axis, value string) {
	m, _ := n.get("theme")
	tm, _ := m.(map[string]any)
	if tm == nil {
		tm = map[string]any{}
	}
	if value == "" {
		delete(tm, axis)
	} else {
		tm[axis] = value
	}
	if len(tm) == 0 {
		n.Set("theme", nil)
		return
	}
	n.Set("theme", tm)
}

// NodeTheme returns the node's own theme overrides (not inherited).
func (n *Node) NodeTheme() map[string]string {
	m, _ := n.get("theme")
	out := map[string]string{}
	if tm, ok := m.(map[string]any); ok {
		for k, v := range tm {
			if s, ok := v.(string); ok {
				out[k] = s
			}
		}
	}
	return out
}
