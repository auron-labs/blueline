package ble

// design_system_ops.go applies structured edits to a design system document:
// the same token, mode, text style and note operations the catalogue offers,
// as data. Components are artwork and are edited like any other nodes.

import (
	"blueline/internal/rgba"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// DefaultModeAxis is the mode axis a design system gets when it has none.
const DefaultModeAxis = "mode"

// SystemOp is one structured edit to a design system, as ApplySystemOps
// takes it.
type SystemOp struct {
	Op          string         `json:"op"`
	Name        string         `json:"name,omitempty"`
	From        string         `json:"from,omitempty"`
	To          string         `json:"to,omitempty"`
	Type        string         `json:"type,omitempty"`
	Value       any            `json:"value,omitempty"`
	Values      map[string]any `json:"values,omitempty"`
	Axis        string         `json:"axis,omitempty"`
	CopyFrom    string         `json:"copyFrom,omitempty"`
	Group       *string        `json:"group,omitempty"`
	Description *string        `json:"description,omitempty"`
	Properties  map[string]any `json:"properties,omitempty"`
	Text        *string        `json:"text,omitempty"`
	Component   string         `json:"component,omitempty"`
	Prefix      string         `json:"prefix,omitempty"`
	Factor      *float64       `json:"factor,omitempty"`
	Round       *float64       `json:"round,omitempty"`
}

// systemOpFields lists the fields each operation accepts; others are typos.
var systemOpFields = map[string][]string{
	"addToken":         {"name", "type", "value", "values", "axis", "group", "description"},
	"setToken":         {"name", "value", "values", "axis", "group", "description"},
	"renameToken":      {"from", "to"},
	"removeToken":      {"name"},
	"addMode":          {"name", "axis", "copyFrom"},
	"removeMode":       {"name", "axis"},
	"setTextStyle":     {"name", "group", "description", "properties"},
	"removeTextStyle":  {"name"},
	"setOverview":      {"text"},
	"setComponentNote": {"component", "text", "group"},
	"scaleTokens":      {"prefix", "group", "factor", "round"},
}

// ParseSystemOps decodes an operation list, rejecting unknown operations and
// fields so a misspelt field is not silently ignored.
func ParseSystemOps(raw json.RawMessage) ([]SystemOp, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("operations must be an array of operation objects: %w", err)
	}
	if len(items) == 0 {
		return nil, errors.New("operations is empty")
	}
	ops := make([]SystemOp, len(items))
	for i, item := range items {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(item, &fields); err != nil {
			return nil, fmt.Errorf("operations[%d]: expected an object: %w", i, err)
		}
		var kind string
		if err := json.Unmarshal(fields["op"], &kind); err != nil {
			return nil, fmt.Errorf("operations[%d]: op is required (one of %s)", i, strings.Join(sortedKeys(systemOpFields), ", "))
		}
		allowed, known := systemOpFields[kind]
		if !known {
			return nil, fmt.Errorf("operations[%d]: unknown op %q (one of %s)", i, kind, strings.Join(sortedKeys(systemOpFields), ", "))
		}
		for field := range fields {
			if field != "op" && !slices.Contains(allowed, field) {
				return nil, fmt.Errorf("operations[%d] (%s): unknown field %q (accepts %s)", i, kind, field, strings.Join(allowed, ", "))
			}
		}
		if err := json.Unmarshal(item, &ops[i]); err != nil {
			return nil, fmt.Errorf("operations[%d] (%s): %w", i, kind, err)
		}
	}
	return ops, nil
}

// ApplySystemOps applies the operations in order to a design system. Each one
// must leave the system without bindings or token values that fail to resolve
// in any mode; the first failure is returned with its index. The caller makes
// it atomic by applying inside Workspace.Edit.
func (d *Document) ApplySystemOps(ops []SystemOp) error {
	if d.DesignSystem() == nil {
		return errors.New("not a design system")
	}
	baseline := d.systemProblems()
	for i, op := range ops {
		if err := d.applySystemOp(op); err != nil {
			return fmt.Errorf("operations[%d] (%s): %w", i, op.Op, err)
		}
		var introduced []string
		for problem := range d.systemProblems() {
			if !baseline[problem] {
				introduced = append(introduced, problem)
			}
		}
		if len(introduced) > 0 {
			slices.Sort(introduced)
			if len(introduced) > 3 {
				introduced = append(introduced[:3], fmt.Sprintf("and %d more", len(introduced)-3))
			}
			return fmt.Errorf("operations[%d] (%s): leaves the design system with unresolved values: %s", i, op.Op, strings.Join(introduced, "; "))
		}
	}
	return nil
}

func (d *Document) applySystemOp(op SystemOp) error {
	system := d.DesignSystem()
	switch op.Op {
	case "addToken":
		return d.addSystemToken(op)
	case "setToken":
		return d.setSystemToken(op)
	case "renameToken":
		if d.Variables[op.From] == nil {
			return fmt.Errorf("no token $%s", op.From)
		}
		return d.RenameVariable(op.From, op.To)
	case "removeToken":
		if d.Variables[op.Name] == nil {
			return fmt.Errorf("no token $%s", op.Name)
		}
		d.DeleteVariable(op.Name)
		delete(system.Tokens, op.Name)
		return nil
	case "addMode":
		axis, err := d.systemAxis(op.Axis, true)
		if err != nil {
			return err
		}
		source := op.CopyFrom
		if source == "" && len(d.Themes[axis]) > 0 {
			source = d.Themes[axis][0]
		}
		return d.CopyThemeMode(axis, source, op.Name)
	case "removeMode":
		axis, err := d.systemAxis(op.Axis, false)
		if err != nil {
			return err
		}
		return d.removeThemeMode(axis, op.Name)
	case "setTextStyle":
		return d.setSystemTextStyle(op)
	case "removeTextStyle":
		if _, exists := system.TextStyles[op.Name]; !exists {
			return fmt.Errorf("no text style %q", op.Name)
		}
		delete(system.TextStyles, op.Name)
		return nil
	case "setOverview":
		if op.Text == nil {
			return errors.New("text is required")
		}
		system.Overview = *op.Text
		return nil
	case "setComponentNote":
		return d.setSystemComponentNote(op)
	case "scaleTokens":
		return d.scaleSystemTokens(op)
	}
	return fmt.Errorf("unknown op %q", op.Op)
}

func validSystemName(kind, name string) error {
	if name == "" || name != strings.TrimSpace(name) || strings.ContainsAny(name, "$:") {
		return fmt.Errorf("%s name %q must be nonempty and contain no spaces, $ or : characters", kind, name)
	}
	return nil
}

// systemAxis picks the mode axis an operation targets: the named one, else the
// only one. A new axis may be named by addMode, or defaults to "mode" when the
// system has none.
func (d *Document) systemAxis(axis string, create bool) (string, error) {
	axes := sortedKeys(d.Themes)
	switch {
	case axis != "" && (create || len(d.Themes[axis]) > 0):
		return axis, nil
	case axis != "":
		return "", fmt.Errorf("no mode axis %q (axes: %s)", axis, strings.Join(axes, ", "))
	case len(axes) == 1:
		return axes[0], nil
	case len(axes) == 0 && create:
		return DefaultModeAxis, nil
	case len(axes) == 0:
		return "", errors.New("the system has no modes; add one with addMode")
	}
	return "", fmt.Errorf("the system has several mode axes; set axis to one of %s", strings.Join(axes, ", "))
}

// systemTokenValue checks a JSON value against a token type. A "$name" string
// is an alias to another token of the same type.
func (d *Document) systemTokenValue(typ string, raw any) (any, error) {
	if name, alias := VarName(raw); alias {
		_, target := d.VariableDefinition(name)
		if target == nil {
			return nil, fmt.Errorf("alias $%s: no such token", name)
		}
		if target.Type != typ {
			return nil, fmt.Errorf("alias $%s is a %s token; this token is %s", name, target.Type, typ)
		}
		return raw, nil
	}
	switch typ {
	case "number":
		if _, ok := Number(raw); ok {
			return raw, nil
		}
	case "boolean":
		if _, ok := raw.(bool); ok {
			return raw, nil
		}
	case "string":
		if _, ok := raw.(string); ok {
			return raw, nil
		}
	case "color":
		if text, ok := raw.(string); ok {
			if color, ok := rgba.NormalizeHex(text); ok {
				return color, nil
			}
		}
	}
	return nil, fmt.Errorf("%v is not a %s value or a $token alias", raw, typ)
}

// setTokenValues writes op.Value as the value for every mode, then op.Values
// over the modes it names; modes not named keep what they had.
func (d *Document) setTokenValues(name string, op SystemOp) error {
	variable := d.Variables[name]
	if op.Value != nil {
		value, err := d.systemTokenValue(variable.Type, op.Value)
		if err != nil {
			return err
		}
		variable.Value = CloneValue(value)
	}
	if len(op.Values) == 0 {
		return nil
	}
	axis, err := d.systemAxis(op.Axis, false)
	if err != nil {
		return err
	}
	for mode := range op.Values {
		if !slices.Contains(d.Themes[axis], mode) {
			return fmt.Errorf("axis %s has no mode %q (modes: %s)", axis, mode, strings.Join(d.Themes[axis], ", "))
		}
	}
	for _, mode := range d.Themes[axis] {
		raw, named := op.Values[mode]
		if !named {
			continue
		}
		value, err := d.systemTokenValue(variable.Type, raw)
		if err != nil {
			return fmt.Errorf("%s=%s: %w", axis, mode, err)
		}
		if err := d.SetVariableThemeValue(name, Theme{axis: mode}, value); err != nil {
			return err
		}
	}
	return nil
}

func (d *Document) setTokenMetadata(name string, group, description *string) {
	system := d.DesignSystem()
	if system.Tokens == nil {
		system.Tokens = map[string]TokenMetadata{}
	}
	metadata := system.Tokens[name]
	if group != nil {
		metadata.Group = *group
	}
	if description != nil {
		metadata.Description = *description
	}
	system.Tokens[name] = metadata
}

func (d *Document) addSystemToken(op SystemOp) error {
	if err := validSystemName("token", op.Name); err != nil {
		return err
	}
	if d.Variables[op.Name] != nil {
		return fmt.Errorf("token $%s already exists; use setToken", op.Name)
	}
	if !slices.Contains(VariableTypes, op.Type) {
		return fmt.Errorf("type must be one of %s", strings.Join(VariableTypes, ", "))
	}
	if op.Value == nil && len(op.Values) == 0 {
		return errors.New("give value, or values by mode")
	}
	if d.Variables == nil {
		d.Variables = map[string]*Variable{}
	}
	d.Variables[op.Name] = &Variable{Type: op.Type, Value: []any{}}
	if err := d.setTokenValues(op.Name, op); err != nil {
		return err
	}
	d.setTokenMetadata(op.Name, op.Group, op.Description)
	return nil
}

func (d *Document) setSystemToken(op SystemOp) error {
	if d.Variables[op.Name] == nil {
		return fmt.Errorf("no token $%s; use addToken", op.Name)
	}
	if op.Value == nil && len(op.Values) == 0 && op.Group == nil && op.Description == nil {
		return errors.New("nothing to change: give value, values, group or description")
	}
	if err := d.setTokenValues(op.Name, op); err != nil {
		return err
	}
	if op.Group != nil || op.Description != nil {
		d.setTokenMetadata(op.Name, op.Group, op.Description)
	}
	return nil
}

// removeThemeMode deletes a mode and the token values written for it. Removing
// an axis's last mode removes the axis and keeps its values unconditional.
func (d *Document) removeThemeMode(axis, mode string) error {
	modes := d.Themes[axis]
	if !slices.Contains(modes, mode) {
		return fmt.Errorf("axis %s has no mode %q (modes: %s)", axis, mode, strings.Join(modes, ", "))
	}
	last := len(modes) == 1
	for _, variable := range d.Variables {
		entries, themed := variable.Value.([]any)
		if !themed {
			continue
		}
		kept := make([]any, 0, len(entries))
		unconditional := true
		for _, raw := range entries {
			if entry, ok := raw.(map[string]any); ok {
				if constraint, ok := entry["theme"].(map[string]any); ok {
					if got, constrained := constraint[axis]; constrained {
						if !last && got == mode {
							continue
						}
						if last {
							delete(constraint, axis)
						}
					}
					if len(constraint) == 0 {
						delete(entry, "theme")
					}
				}
				unconditional = unconditional && entry["theme"] == nil
			}
			kept = append(kept, raw)
		}
		variable.Value = kept
		if len(kept) > 0 && unconditional {
			if entry, ok := kept[len(kept)-1].(map[string]any); ok {
				variable.Value = entry["value"]
			}
		}
	}
	d.Themes[axis] = slices.DeleteFunc(slices.Clone(modes), func(m string) bool { return m == mode })
	if len(d.Themes[axis]) == 0 {
		delete(d.Themes, axis)
		if len(d.Themes) == 0 {
			d.Themes = nil
		}
	}
	if d.ThemeOverride[axis] == mode {
		delete(d.ThemeOverride, axis)
	}
	for _, theme := range d.FrameThemes {
		if theme[axis] == mode {
			delete(theme, axis)
		}
	}
	return nil
}

func (d *Document) setSystemTextStyle(op SystemOp) error {
	system := d.DesignSystem()
	if _, exists := system.TextStyles[op.Name]; !exists {
		if err := d.AddCatalogueTextStyle(op.Name); err != nil {
			return err
		}
	}
	style := system.TextStyles[op.Name]
	if style.Properties == nil {
		style.Properties = map[string]string{}
	}
	if op.Group != nil {
		style.Group = *op.Group
	}
	if op.Description != nil {
		style.Description = *op.Description
	}
	for property, raw := range op.Properties {
		index := slices.IndexFunc(CatalogueTextFields, func(f CatalogueTextField) bool { return f.Property == property })
		if index < 0 {
			names := make([]string, len(CatalogueTextFields))
			for i, f := range CatalogueTextFields {
				names[i] = f.Property
			}
			return fmt.Errorf("unknown text style property %q (one of %s)", property, strings.Join(names, ", "))
		}
		field := CatalogueTextFields[index]
		// The value goes into the style's own token, never into a shared one it
		// may currently be bound to. A reference such as "$color.foreground" is
		// stored there too, so the style's token never keeps a stale default.
		token := "type." + op.Name + "." + field.Suffix
		if alias, isAlias := VarName(raw); isAlias && alias == token {
			return fmt.Errorf("%s: a text style property cannot refer to its own token %s", property, token)
		}
		value, err := d.systemTokenValue(field.Kind, raw)
		if err != nil {
			return fmt.Errorf("%s: %w", property, err)
		}
		if d.Variables[token] == nil {
			d.Variables[token] = &Variable{Type: field.Kind}
			if system.Tokens == nil {
				system.Tokens = map[string]TokenMetadata{}
			}
			system.Tokens[token] = CatalogueTextTokenMetadata(property)
		}
		d.Variables[token].Value = CloneValue(value)
		style.Properties[property] = "$" + token
	}
	system.TextStyles[op.Name] = style
	return nil
}

func (d *Document) setSystemComponentNote(op SystemOp) error {
	component := d.FindLocal(op.Component)
	if component == nil || !component.Reusable() {
		return fmt.Errorf("no reusable component %q in this system", op.Component)
	}
	if op.Text == nil && op.Group == nil {
		return errors.New("give text or group")
	}
	system := d.DesignSystem()
	if system.Components == nil {
		system.Components = map[string]ComponentMetadata{}
	}
	metadata := system.Components[op.Component]
	if op.Text != nil {
		metadata.Description = *op.Text
	}
	if op.Group != nil {
		metadata.Group = *op.Group
	}
	system.Components[op.Component] = metadata
	return nil
}

// systemThemes is one selection per axis mode, each over the default for the
// other axes, so every mode's values are exercised.
func (d *Document) systemThemes() []Theme {
	themes := []Theme{d.DefaultTheme()}
	for _, axis := range sortedKeys(d.Themes) {
		for _, mode := range d.Themes[axis] {
			theme := d.DefaultTheme()
			theme[axis] = mode
			themes = append(themes, theme)
		}
	}
	return themes
}

func (d *Document) systemProblems() map[string]bool {
	problems := map[string]bool{}
	for _, problem := range d.MissingVariables() {
		problems[problem] = true
	}
	for _, theme := range d.systemThemes() {
		label := themeSummary(theme)
		for _, name := range sortedKeys(d.Variables) {
			if _, err := d.Eval("$"+name, theme); err != nil {
				problems[fmt.Sprintf("token $%s (%s): %v", name, label, err)] = true
			}
		}
		for name, style := range d.DesignSystem().TextStyles {
			for property, ref := range style.Properties {
				if _, err := d.Eval(ref, theme); err != nil {
					problems[fmt.Sprintf("text style %s %s (%s): %v", name, property, label, err)] = true
				}
			}
		}
	}
	return problems
}

func themeSummary(theme Theme) string {
	parts := make([]string, 0, len(theme))
	for _, axis := range sortedKeys(theme) {
		parts = append(parts, axis+"="+theme[axis])
	}
	if len(parts) == 0 {
		return "default"
	}
	return strings.Join(parts, ", ")
}

// scaleSystemTokens multiplies the numeric tokens selected by name prefix
// ("space" takes "space" and "space.*") or catalogue group, in every mode, and
// rounds each result to the step. Rounding is monotonic, so order holds
// (values may tie when the step is coarse). Aliases follow their targets.
func (d *Document) scaleSystemTokens(op SystemOp) error {
	if op.Factor == nil || *op.Factor <= 0 || math.IsInf(*op.Factor, 0) || math.IsNaN(*op.Factor) {
		return errors.New("factor must be a positive number")
	}
	step := 1.0
	if op.Round != nil {
		step = *op.Round
	}
	if step <= 0 || math.IsInf(step, 0) || math.IsNaN(step) {
		return errors.New("round must be a positive step such as 1 or 0.5")
	}
	if (op.Prefix == "") == (op.Group == nil) {
		return errors.New("give prefix (such as \"space\") or group, not both")
	}
	var names []string
	for _, name := range sortedKeys(d.Variables) {
		if d.scaleSelects(name, op) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return errors.New("no tokens match; check the prefix or group")
	}
	for _, name := range names {
		if typ := d.Variables[name].Type; typ != "number" {
			return fmt.Errorf("token $%s is a %s token; scaleTokens only scales number tokens", name, typ)
		}
	}
	scale := func(raw any) (any, error) {
		if _, alias := VarName(raw); alias {
			return raw, nil
		}
		n, ok := Number(raw)
		if !ok {
			return nil, fmt.Errorf("%v is not a number", raw)
		}
		return math.Round(n**op.Factor/step) * step, nil
	}
	for _, name := range names {
		variable := d.Variables[name]
		entries, themed := variable.Value.([]any)
		if !themed {
			value, err := scale(variable.Value)
			if err != nil {
				return fmt.Errorf("token $%s: %w", name, err)
			}
			variable.Value = value
			continue
		}
		for _, item := range entries {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			value, err := scale(entry["value"])
			if err != nil {
				return fmt.Errorf("token $%s: %w", name, err)
			}
			entry["value"] = value
		}
	}
	return nil
}

func (d *Document) scaleSelects(name string, op SystemOp) bool {
	if op.Group != nil {
		return strings.EqualFold(d.DesignSystem().Tokens[name].Group, *op.Group)
	}
	return name == op.Prefix || strings.HasPrefix(name, strings.TrimSuffix(op.Prefix, ".")+".")
}
