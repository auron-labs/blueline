package ble

// variables.go: variable CRUD (typed bindings, rename propagation,
// duplicate/delete), theme-axis editing helpers, invalid-reference
// reporting, and cross-document clipboard support.

import (
	"blueline/internal/docpath"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
)

// VariableTypes lists the types a design variable can have.
var VariableTypes = []string{"color", "number", "string", "boolean"}

// AddVariable adds a variable of vtype named after its type (suffixed when
// taken) and returns it.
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
	// a contract token needs its variable
	if lib := d.ComponentLibrary(); lib != nil {
		if i := lib.ContractIndex(name); i >= 0 {
			lib.Contract = slices.Delete(lib.Contract, i, i+1)
		}
	}
}

// DuplicateVariable copies the variable name into a fresh "<name>-copy"
// entry.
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
func (d *Document) RenameVariable(old, target string) error {
	if old == target {
		return nil
	}
	if strings.TrimSpace(target) == "" || strings.ContainsAny(target, "$:") {
		return fmt.Errorf("invalid variable name %q", target)
	}
	v := d.Variables[old]
	if v == nil {
		return fmt.Errorf("no variable $%s", old)
	}
	if d.Variables[target] != nil {
		return fmt.Errorf("variable $%s already exists", target)
	}
	d.Variables[target] = v
	delete(d.Variables, old)
	if lib := d.ComponentLibrary(); lib != nil {
		if i := lib.ContractIndex(old); i >= 0 {
			lib.Contract[i].Name = target
		}
	}
	rename := func(name string) string {
		if name == old {
			return target
		}
		return name
	}
	d.EachNode(func(n *Node) bool {
		if n.props != nil {
			n.SetProps(MapVariableRefs(n.props, rename).(map[string]any))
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
		system.Tokens[target] = meta
		aliasMetadata := meta
		aliasMetadata.RenamedTo = target
		aliasMetadata.Description = fmt.Sprintf("Renamed to %s. Retained for existing designs; use the new name.", target)
		system.Tokens[old] = aliasMetadata
		for name, metadata := range system.Tokens {
			if metadata.RenamedTo == old {
				metadata.RenamedTo = target
				metadata.Description = fmt.Sprintf("Renamed to %s. Retained for existing designs; use the new name.", target)
				system.Tokens[name] = metadata
			}
		}
		for name, style := range system.TextStyles {
			for property, value := range style.Properties {
				style.Properties[property] = MapVariableRefs(value, rename).(string)
			}
			system.TextStyles[name] = style
		}
		d.Variables[old] = &Variable{Type: v.Type, Value: "$" + target}
	}
	return nil
}

// literalProp reports whether a property always holds literal data, never a
// variable reference: text content and layer names may legitimately start
// with "$".
func literalProp(property string) bool { return property == "content" || property == "name" }

// refFree reports whether the value under key never holds a variable
// reference: IDs, component refs, theme selections and literal properties.
func refFree(key string) bool {
	return key == "id" || key == "ref" || key == "theme" || literalProp(key)
}

// MapVariableRefs copies JSON values, mapping whole references, never IDs,
// themes or literal properties such as text content.
func MapVariableRefs(value any, rename func(string) string) any {
	return mapRefs(value, func(name string) (any, bool) { return "$" + rename(name), true })
}

// mapRefs is MapVariableRefs for a replacement that need not be a reference;
// replace reports false to keep the reference.
func mapRefs(value any, replace func(name string) (any, bool)) any {
	switch value := value.(type) {
	case string:
		if name, ok := VarName(value); ok {
			if out, ok := replace(name); ok {
				return out
			}
		}
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			if refFree(key) {
				out[key] = CloneValue(item)
			} else {
				out[key] = mapRefs(item, replace)
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = mapRefs(item, replace)
		}
		return out
	}
	return value
}

// anyRefHolder is anyValue over the parts of value that MapVariableRefs maps,
// so it also reaches every map that can carry a component ref.
func anyRefHolder(value any, fn func(v any) bool) bool {
	if fn(value) {
		return true
	}
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			if !refFree(key) && anyRefHolder(item, fn) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if anyRefHolder(item, fn) {
				return true
			}
		}
	}
	return false
}

// AnyVariableRef reports whether fn holds for the name of a whole reference
// in value, where MapVariableRefs would map it.
func AnyVariableRef(value any, fn func(name string) bool) bool {
	return anyRefHolder(value, func(v any) bool {
		s, ok := v.(string)
		if !ok {
			return false
		}
		name, ok := VarName(s)
		return ok && fn(name)
	})
}

// eachVariableRef calls visit with the name of each whole reference in value.
func eachVariableRef(value any, visit func(name string)) {
	AnyVariableRef(value, func(name string) bool {
		visit(name)
		return false
	})
}

// anyComponentRef reports whether fn holds for a component ref in value: an
// instance's own or one in its descendant overrides.
func anyComponentRef(value any, fn func(id string) bool) bool {
	return anyRefHolder(value, func(v any) bool {
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		id, ok := m["ref"].(string)
		return ok && fn(id)
	})
}

// eachThemeSelection calls visit with each "theme" selection in value, as
// layers, their descendant overrides and token values hold them.
func eachThemeSelection(value any, visit func(selection map[string]any)) {
	anyValue(value, func(v any) bool {
		if m, ok := v.(map[string]any); ok {
			if selection, ok := m["theme"].(map[string]any); ok {
				visit(selection)
			}
		}
		return false
	})
}

// MissingVariables includes expanded library bindings and alias failures.
func (d *Document) MissingVariables() []string {
	return d.BindingErrors(d.Layout(nil).Roots)
}

// BindingErrors lists unresolved variable references in roots and in the
// document's own variables.
func (d *Document) BindingErrors(roots []*Expanded) []string {
	var out []string
	seen := map[string]bool{}
	for _, root := range roots {
		out = appendUnseen(out, seen, d.LayerBindingErrors(root))
	}
	return appendUnseen(out, seen, d.VariableBindingErrors())
}

func appendUnseen(out []string, seen map[string]bool, messages []string) []string {
	for _, m := range messages {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

// bindingErrorReporter reports each reference value makes that does not
// resolve, once per message.
func (d *Document) bindingErrorReporter(out *[]string) func(value any, context string, theme Theme) {
	seen := map[string]bool{}
	return func(value any, context string, theme Theme) {
		eachVariableRef(value, func(name string) {
			if _, err := d.Eval("$"+name, theme); err != nil {
				message := fmt.Sprintf("%s: $%s: %v", context, name, err)
				if !seen[message] {
					seen[message] = true
					*out = append(*out, message)
				}
			}
		})
	}
}

// LayerBindingErrors is what BindingErrors reports inside the laid-out
// top-level layer root.
func (d *Document) LayerBindingErrors(root *Expanded) []string {
	var out []string
	report := d.bindingErrorReporter(&out)
	themes := d.NewThemeCache()
	var walk func(*Expanded, string)
	walk = func(e *Expanded, prefix string) {
		path := prefix + e.Node.ID
		theme := themes.At(e)
		for _, property := range sortedKeys(e.Node.props) {
			if property != "theme" && property != "ref" && property != "descendants" && !literalProp(property) {
				report(e.Node.props[property], path+"."+property, theme)
			}
		}
		for _, child := range e.Children {
			walk(child, path+"/")
		}
	}
	walk(root, "")
	return out
}

// VariableBindingErrors is what BindingErrors reports about the document's
// own variables.
func (d *Document) VariableBindingErrors() []string {
	var out []string
	report := d.bindingErrorReporter(&out)
	for _, name := range sortedKeys(d.Variables) {
		if _, selected := d.VariableValue(name, d.DefaultTheme()); selected {
			report("$"+name, "variable $"+name, d.DefaultTheme())
		}
	}
	return out
}

// mapComponentRefs maps component refs where anyComponentRef finds them.
func mapComponentRefs(value any, rename func(string) string) any {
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
			if refFree(key) {
				out[key] = CloneValue(item)
			} else {
				out[key] = mapComponentRefs(item, rename)
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = mapComponentRefs(item, rename)
		}
		return out
	}
	return value
}

// ClipboardDeps carries local definitions transitively, but keeps imported items linked.
func (d *Document) ClipboardDeps(nodes []*Node) (defs []*Node, vars map[string]*Variable, imports map[string]string, themes map[string][]string) {
	vars, imports, themes = map[string]*Variable{}, map[string]string{}, map[string][]string{}
	grabThemes := func(value any) {
		eachThemeSelection(value, func(selection map[string]any) {
			for axis := range selection {
				if modes := d.Themes[axis]; len(modes) > 0 {
					themes[axis] = append([]string(nil), modes...)
				}
			}
		})
	}
	seenDef := map[string]bool{}
	grabImport := func(name string) bool {
		alias, _, qualified := strings.Cut(name, ":")
		if qualified {
			if _, ok := d.Imports[alias]; ok {
				imports[alias] = docpath.Canonical(d.ImportPath(alias))
			}
		}
		return qualified
	}
	var grabVariable func(string)
	grabVariable = func(name string) {
		if grabImport(name) {
			return
		}
		if variable := d.Variables[name]; variable != nil && vars[name] == nil {
			vars[name] = &Variable{Type: variable.Type, Value: CloneValue(variable.Value)}
			eachVariableRef(variable.Value, grabVariable)
			grabThemes(variable.Value)
		}
	}
	var grabNode func(*Node)
	grabComponent := func(id string) bool {
		if !grabImport(id) && !seenDef[id] {
			if origin := d.Reusable(id); origin != nil {
				seenDef[id] = true
				defs = append(defs, origin)
				grabNode(origin)
			}
		}
		return false
	}
	grabNode = func(n *Node) {
		grabThemes(n.props)
		eachVariableRef(n.props, grabVariable)
		anyComponentRef(n.props, grabComponent)
		for _, child := range n.children {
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
		return nil, errors.New("save the design before pasting linked library items")
	}
	if d.Imports == nil && len(imports) > 0 {
		d.Imports = map[string]string{}
	}
	for _, incoming := range sortedKeys(imports) {
		path := docpath.Canonical(imports[incoming])
		alias := ""
		for _, existing := range sortedKeys(d.Imports) {
			if docpath.Canonical(d.ImportPath(existing)) == path {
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
				return nil, fmt.Errorf("make %s relative to %s: %w", path, d.dir, err)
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
	// A design's own axis replaces its system's, so a pasted copy of an axis
	// the system owns would hide the system's modes and leave its tokens
	// without values; the system keeps supplying that axis instead.
	var system *Document
	if d.DesignSystem() == nil && d.DesignSystemAlias() != "" {
		system = d.Library(d.DesignSystemAlias())
	}
	for _, axis := range sortedKeys(themes) {
		if system != nil && len(system.Themes[axis]) > 0 {
			for _, mode := range themes[axis] {
				if !slices.Contains(system.Themes[axis], mode) {
					notes = append(notes, fmt.Sprintf("%s %s left out: the design system has no such %s", axis, mode, axis))
				}
			}
			continue
		}
		if d.Themes == nil {
			d.Themes = map[string][]string{}
		}
		for _, mode := range themes[axis] {
			d.addThemeValue(axis, mode)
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
			if vars[name].Type == d.Variables[name].Type && sameValue(MapVariableRefs(vars[name].Value, renameVariable), d.Variables[name].Value) {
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
		if n.props != nil {
			props := MapVariableRefs(n.props, renameVariable)
			props = mapComponentRefs(props, rebaseAlias)
			n.SetProps(rebaseImageURLs(props, sourceDir, d.dir).(map[string]any))
			rebaseScript(n, sourceDir, d.dir)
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

func (d *Document) addThemeAxis(axis, value string) {
	if d.Themes == nil {
		d.Themes = map[string][]string{}
	}
	if len(d.Themes[axis]) == 0 {
		d.Themes[axis] = []string{value}
	}
}

func (d *Document) addThemeValue(axis, value string) {
	if slices.Contains(d.Themes[axis], value) {
		return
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
	for _, entrie := range slices.Backward(entries) {
		entry, ok := entrie.(map[string]any)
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
	entries = append(entries, map[string]any{"value": CloneValue(value), "theme": constraint})
	v.Value = entries
	return nil
}

// CopyThemeMode copies ordered source entries, preserving every other-axis constraint.
func (d *Document) CopyThemeMode(axis, source, target string) error {
	axis, target = strings.TrimSpace(axis), strings.TrimSpace(target)
	if axis == "" || target == "" {
		return errors.New("axis and mode names are required")
	}
	if slices.Contains(d.Themes[axis], target) {
		return fmt.Errorf("mode %s already exists", target)
	}
	if len(d.Themes[axis]) > 0 && !slices.Contains(d.Themes[axis], source) {
		return errors.New("choose an existing mode to copy")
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
			candidate := CloneValue(entry).(map[string]any)
			theme, _ := candidate["theme"].(map[string]any)
			if theme == nil {
				theme = map[string]any{}
				candidate["theme"] = theme
			}
			theme[axis] = target
			copies = append(copies, candidate)
		}
		entries = append(entries, copies...)
		variable.Value = entries
	}
	if len(d.Themes[axis]) == 0 {
		d.addThemeAxis(axis, target)
	} else {
		d.addThemeValue(axis, target)
	}
	return nil
}

// RenameThemeMode renames a mode of axis everywhere the document names it: the
// axis itself, token values, layers and the view's selection. A design that
// takes the axis from its system only names the mode in the last three.
func (d *Document) RenameThemeMode(axis, mode, target string) error {
	target = strings.TrimSpace(target)
	switch {
	case target == "":
		return errors.New("a mode name is required")
	case target == mode:
		return nil
	case slices.Contains(d.Themes[axis], target):
		return fmt.Errorf("mode %s already exists", target)
	}
	if !d.moveThemeSelections(themeMove{axis: axis, mode: mode, toAxis: axis, toMode: target}) {
		return fmt.Errorf("axis %s has no mode %q", axis, mode)
	}
	return nil
}

// RenameThemeAxis renames a mode axis everywhere the document names it.
func (d *Document) RenameThemeAxis(axis, target string) error {
	target = strings.TrimSpace(target)
	switch {
	case target == "":
		return errors.New("an axis name is required")
	case target == axis:
		return nil
	case len(d.Themes[target]) > 0:
		return fmt.Errorf("axis %s already exists", target)
	}
	if !d.moveThemeSelections(themeMove{axis: axis, toAxis: target}) {
		return fmt.Errorf("no mode axis %q", axis)
	}
	return nil
}

// UsesTheme reports whether the document names the mode of axis, or with an
// empty mode the axis at all.
func (d *Document) UsesTheme(axis, mode string) bool {
	return d.Clone().moveThemeSelections(themeMove{axis: axis, mode: mode, toAxis: axis, toMode: mode})
}

// themeMove renames the mode of an axis, or with an empty mode the whole axis.
type themeMove struct{ axis, mode, toAxis, toMode string }

// moveSelection applies the move to one axis-to-mode selection and reports
// whether the selection named what moves.
func moveSelection[V comparable](selection map[string]V, move themeMove, named func(string) V) bool {
	value, ok := selection[move.axis]
	if !ok || move.mode != "" && value != named(move.mode) {
		return false
	}
	if move.mode != "" {
		value = named(move.toMode)
	}
	delete(selection, move.axis)
	selection[move.toAxis] = value
	return true
}

func (d *Document) moveThemeSelections(move themeMove) bool {
	found := false
	if modes, ok := d.Themes[move.axis]; ok && (move.mode == "" || slices.Contains(modes, move.mode)) {
		found = true
		renamed := slices.Clone(modes)
		if i := slices.Index(renamed, move.mode); i >= 0 {
			renamed[i] = move.toMode
		}
		delete(d.Themes, move.axis)
		d.Themes[move.toAxis] = renamed
	}
	raw := func(mode string) any { return mode }
	constraint := func(value any) bool {
		moved := false
		eachThemeSelection(value, func(selection map[string]any) {
			moved = moveSelection(selection, move, raw) || moved
		})
		return moved
	}
	for _, variable := range d.Variables {
		found = constraint(variable.Value) || found
	}
	d.EachNode(func(n *Node) bool {
		props := CloneValue(n.props).(map[string]any)
		if constraint(props) {
			n.SetProps(props)
			found = true
		}
		return true
	})
	name := func(mode string) string { return mode }
	found = moveSelection(d.ThemeOverride, move, name) || found
	for _, theme := range d.FrameThemes {
		found = moveSelection(theme, move, name) || found
	}
	return found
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
