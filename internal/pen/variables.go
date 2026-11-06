package pen

// variables.go: variable CRUD (typed bindings, rename propagation,
// duplicate/delete), theme-axis editing helpers, invalid-reference
// reporting, and cross-document clipboard support — TOKEN-01..03,
// LIB-03.

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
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

// RenameVariable updates owned bindings; systems retain their old public name.
func (d *Document) RenameVariable(old, new string) error {
	if old == new {
		return nil
	}
	if strings.TrimSpace(new) == "" || strings.ContainsAny(new, "$:") {
		return fmt.Errorf("invalid variable name %q", new)
	}
	v := d.Variables[old]
	if v == nil {
		return fmt.Errorf("no variable $%s", old)
	}
	if d.Variables[new] != nil {
		return fmt.Errorf("variable $%s already exists", new)
	}
	d.Variables[new] = v
	delete(d.Variables, old)
	rename := func(name string) string {
		if name == old {
			return new
		}
		return name
	}
	d.EachNode(func(n *Node) bool {
		if n.Props != nil {
			n.Props = MapVariableRefs(n.Props, rename).(map[string]any)
		}
		return true
	})
	for _, variable := range d.Variables {
		variable.Value = MapVariableRefs(variable.Value, rename)
	}
	if system := d.DesignSystem(); system != nil {
		if system.Tokens == nil {
			system.Tokens = map[string]TokenMetadata{}
		}
		meta := system.Tokens[old]
		meta.RenamedTo = ""
		system.Tokens[new] = meta
		aliasMetadata := meta
		aliasMetadata.RenamedTo = new
		aliasMetadata.Description = fmt.Sprintf("Renamed to %s. Retained for existing designs; use the new name.", new)
		system.Tokens[old] = aliasMetadata
		for name, metadata := range system.Tokens {
			if metadata.RenamedTo == old {
				metadata.RenamedTo = new
				metadata.Description = fmt.Sprintf("Renamed to %s. Retained for existing designs; use the new name.", new)
				system.Tokens[name] = metadata
			}
		}
		for name, style := range system.TextStyles {
			for property, value := range style.Properties {
				style.Properties[property] = MapVariableRefs(value, rename).(string)
			}
			system.TextStyles[name] = style
		}
		d.Variables[old] = &Variable{Type: v.Type, Value: "$" + new}
	}
	return nil
}

// MapVariableRefs copies JSON values, mapping whole references, never IDs or themes.
func MapVariableRefs(value any, rename func(string) string) any {
	switch value := value.(type) {
	case string:
		if name, ok := VarName(value); ok {
			return "$" + rename(name)
		}
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			if key == "id" || key == "ref" || key == "theme" {
				out[key] = CloneValue(item)
			} else {
				out[key] = MapVariableRefs(item, rename)
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = MapVariableRefs(item, rename)
		}
		return out
	}
	return value
}

// MissingVariables includes expanded library bindings and alias failures.
func (d *Document) MissingVariables() []string {
	_, roots := d.Layout(nil)
	return d.BindingErrors(roots)
}

func (d *Document) BindingErrors(roots []*Expanded) []string {
	seen := map[string]bool{}
	var out []string
	report := func(value any, context string, theme Theme) {
		MapVariableRefs(value, func(name string) string {
			if _, err := d.eval("$"+name, theme); err != nil {
				message := fmt.Sprintf("%s: $%s: %v", context, name, err)
				if !seen[message] {
					seen[message] = true
					out = append(out, message)
				}
			}
			return name
		})
	}
	var walk func(*Expanded, string)
	walk = func(e *Expanded, prefix string) {
		path := prefix + e.Node.ID
		theme := d.ThemeAt(e)
		for _, property := range sortedKeys(e.Node.Props) {
			if property != "theme" && property != "ref" && property != "descendants" {
				report(e.Node.Props[property], path+"."+property, theme)
			}
		}
		for _, child := range e.Children {
			walk(child, path+"/")
		}
	}
	for _, root := range roots {
		walk(root, "")
	}
	for _, name := range sortedKeys(d.Variables) {
		if _, selected := d.VariableValue(name, d.DefaultTheme()); selected {
			report("$"+name, "variable $"+name, d.DefaultTheme())
		}
	}
	return out
}

// ---------- cross-document clipboard ----------

// MapComponentRefs maps only component target values, leaving IDs and path keys intact.
func MapComponentRefs(value any, rename func(string) string) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			if key == "ref" {
				if id, ok := item.(string); ok {
					out[key] = rename(id)
					continue
				}
			}
			if key == "id" || key == "theme" {
				out[key] = CloneValue(item)
			} else {
				out[key] = MapComponentRefs(item, rename)
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = MapComponentRefs(item, rename)
		}
		return out
	}
	return value
}

// ClipboardDeps carries local definitions transitively, but keeps imported items linked.
func (d *Document) ClipboardDeps(nodes []*Node) (defs []*Node, vars map[string]*Variable, imports map[string]string, themes map[string][]string) {
	vars, imports, themes = map[string]*Variable{}, map[string]string{}, map[string][]string{}
	var grabThemes func(any)
	grabThemes = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			for key, item := range value {
				if key == "theme" {
					if constraints, ok := item.(map[string]any); ok {
						for axis := range constraints {
							if modes := d.Themes[axis]; len(modes) > 0 {
								themes[axis] = append([]string(nil), modes...)
							}
						}
					}
				} else {
					grabThemes(item)
				}
			}
		case []any:
			for _, item := range value {
				grabThemes(item)
			}
		}
	}
	seenDef := map[string]bool{}
	grabImport := func(name string) bool {
		alias, _, qualified := strings.Cut(name, ":")
		if qualified {
			if _, ok := d.Imports[alias]; ok {
				imports[alias] = canonicalDocumentPath(d.ImportPath(alias))
			}
		}
		return qualified
	}
	var grabVariable func(string) string
	grabVariable = func(name string) string {
		if grabImport(name) {
			return name
		}
		if variable := d.Variables[name]; variable != nil && vars[name] == nil {
			vars[name] = &Variable{Type: variable.Type, Value: CloneValue(variable.Value)}
			MapVariableRefs(variable.Value, grabVariable)
			grabThemes(variable.Value)
		}
		return name
	}
	var grabNode func(*Node)
	var grabComponent func(string) string
	grabComponent = func(id string) string {
		if !grabImport(id) && !seenDef[id] {
			if origin := d.Reusable(id); origin != nil {
				seenDef[id] = true
				defs = append(defs, origin)
				grabNode(origin)
			}
		}
		return id
	}
	grabNode = func(n *Node) {
		grabThemes(n.Props)
		MapVariableRefs(n.Props, grabVariable)
		MapComponentRefs(n.Props, grabComponent)
		for _, child := range n.Children {
			grabNode(child)
		}
	}
	for _, n := range nodes {
		grabNode(n)
	}
	return defs, vars, imports, themes
}

// MergeClipDefs rewrites only incoming artwork; destination definitions keep their meaning.
func (d *Document) MergeClipDefs(defs []*Node, vars map[string]*Variable, nodes []*Node, imports map[string]string, themes map[string][]string, sourceDir string) ([]string, error) {
	var notes []string
	aliases := map[string]string{}
	if len(imports) > 0 && d.dir == "" {
		return nil, fmt.Errorf("save the design before pasting linked library items")
	}
	if d.Imports == nil && len(imports) > 0 {
		d.Imports = map[string]string{}
	}
	for _, incoming := range sortedKeys(imports) {
		path := canonicalDocumentPath(imports[incoming])
		alias := ""
		for _, existing := range sortedKeys(d.Imports) {
			if canonicalDocumentPath(d.ImportPath(existing)) == path {
				alias = existing
				break
			}
		}
		if alias == "" {
			alias = incoming
			for i := 2; d.Imports[alias] != ""; i++ {
				alias = fmt.Sprintf("%s-%d", incoming, i)
			}
			rel, err := filepath.Rel(d.dir, path)
			if err != nil {
				return nil, err
			}
			d.Imports[alias] = filepath.ToSlash(rel)
		}
		aliases[incoming] = alias
	}
	rebaseAlias := func(name string) string {
		if alias, rest, qualified := strings.Cut(name, ":"); qualified {
			if mapped, ok := aliases[alias]; ok {
				return mapped + ":" + rest
			}
		}
		return name
	}
	if len(imports) > 0 {
		if err := d.ReloadLibraries(); err != nil {
			return nil, fmt.Errorf("paste libraries: %w", err)
		}
	}
	if d.Themes == nil && len(themes) > 0 {
		d.Themes = map[string][]string{}
	}
	for _, axis := range sortedKeys(themes) {
		for _, mode := range themes[axis] {
			d.AddThemeValue(axis, mode)
		}
	}
	if d.Variables == nil && len(vars) > 0 {
		d.Variables = map[string]*Variable{}
	}
	rewrite := map[string]string{}
	reserved := map[string]bool{}
	for name := range d.Variables {
		reserved[name] = true
	}
	for name, variable := range vars {
		if variable == nil {
			return nil, fmt.Errorf("clipboard variable %s is null", name)
		}
		reserved[name] = true
	}
	renameVariable := func(name string) string {
		if mapped, ok := rewrite[name]; ok {
			return mapped
		}
		return rebaseAlias(name)
	}
	// Conflicts can propagate through otherwise identical local aliases.
	for changed := true; changed; {
		changed = false
		for _, name := range sortedKeys(vars) {
			if rewrite[name] != "" || d.Variables[name] == nil {
				continue
			}
			incoming, _ := json.Marshal(&Variable{Type: vars[name].Type, Value: MapVariableRefs(vars[name].Value, renameVariable)})
			existing, _ := json.Marshal(d.Variables[name])
			if string(incoming) == string(existing) {
				continue
			}
			fresh := name + "-copy"
			for i := 1; reserved[fresh]; i++ {
				fresh = fmt.Sprintf("%s-copy%d", name, i)
			}
			reserved[fresh], rewrite[name], changed = true, fresh, true
			notes = append(notes, fmt.Sprintf("variable $%s kept both: incoming is $%s", name, fresh))
		}
	}
	for _, name := range sortedKeys(vars) {
		target := name
		if rewrite[name] != "" {
			target = rewrite[name]
		}
		if d.Variables[target] == nil {
			d.Variables[target] = &Variable{Type: vars[name].Type, Value: MapVariableRefs(vars[name].Value, renameVariable)}
		}
	}
	rewriteNode := func(n *Node) bool {
		if n.Props != nil {
			props := MapVariableRefs(n.Props, renameVariable)
			props = MapComponentRefs(props, rebaseAlias)
			n.Props = RebaseImageURLs(props, sourceDir, d.dir).(map[string]any)
		}
		return true
	}
	for _, n := range nodes {
		n.Each(rewriteNode)
	}
	for _, origin := range defs {
		if d.FindLocal(origin.ID) == nil {
			cp := origin.Clone()
			cp.Each(rewriteNode)
			d.AddChild(nil, cp)
		}
	}
	return notes, nil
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

// SetVariableThemeValue edits an exact selection without broadening an existing fallback.
func (d *Document) SetVariableThemeValue(name string, theme Theme, value any) error {
	if number, ok := Number(value); ok && (math.IsNaN(number) || math.IsInf(number, 0)) {
		return fmt.Errorf("variable $%s needs a finite number", name)
	}
	v := d.Variables[name]
	if v == nil {
		return fmt.Errorf("unknown variable $%s", name)
	}
	choices := d.AvailableThemes()
	for axis, mode := range theme {
		if !slices.Contains(choices[axis], mode) {
			return fmt.Errorf("unknown theme %s / %s", axis, mode)
		}
	}
	entries, themed := v.Value.([]any)
	if !themed && len(theme) == 0 {
		v.Value = CloneValue(value)
		return nil
	}
	if !themed {
		entries = []any{map[string]any{"value": CloneValue(v.Value)}}
	}
	for i := len(entries) - 1; i >= 0; i-- {
		entry, ok := entries[i].(map[string]any)
		if !ok || !themeSatisfied(entry, theme, nil) {
			continue
		}
		constraint, _ := entry["theme"].(map[string]any)
		if len(constraint) == len(theme) {
			entry["value"] = CloneValue(value)
			v.Value = entries
			return nil
		}
		break
	}
	constraint := map[string]any{}
	for axis, mode := range theme {
		constraint[axis] = mode
	}
	v.Value = append(entries, map[string]any{"value": CloneValue(value), "theme": constraint})
	return nil
}

// CopyThemeMode copies ordered source entries, preserving every other-axis constraint.
func (d *Document) CopyThemeMode(axis, source, target string) error {
	axis, target = strings.TrimSpace(axis), strings.TrimSpace(target)
	if axis == "" || target == "" {
		return fmt.Errorf("axis and mode names are required")
	}
	if slices.Contains(d.Themes[axis], target) {
		return fmt.Errorf("mode %s already exists", target)
	}
	if len(d.Themes[axis]) > 0 && !slices.Contains(d.Themes[axis], source) {
		return fmt.Errorf("choose an existing mode to copy")
	}
	for _, variable := range d.Variables {
		entries, themed := variable.Value.([]any)
		if !themed {
			entries = []any{map[string]any{"value": CloneValue(variable.Value)}}
		}
		copies := []any{}
		for _, raw := range entries {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			constraint, _ := entry["theme"].(map[string]any)
			if mode, constrained := constraint[axis]; constrained && mode != source {
				continue
			}
			copy := CloneValue(entry).(map[string]any)
			theme, _ := copy["theme"].(map[string]any)
			if theme == nil {
				theme = map[string]any{}
				copy["theme"] = theme
			}
			theme[axis] = target
			copies = append(copies, copy)
		}
		variable.Value = append(entries, copies...)
	}
	if len(d.Themes[axis]) == 0 {
		d.AddThemeAxis(axis, target)
	} else {
		d.AddThemeValue(axis, target)
	}
	return nil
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

// ModeAxis picks the mode axis for an import: the named one, else "mode", else
// the first axis the document has.
func (d *Document) ModeAxis(axis string) string {
	if axis = strings.TrimSpace(axis); axis != "" {
		return axis
	}
	if axes := sortedKeys(d.Themes); len(d.Themes[DefaultModeAxis]) == 0 && len(axes) > 0 {
		return axes[0]
	}
	return DefaultModeAxis
}
