package ble

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
)

// TokenDiagnostic is one parse problem in a token document, located by JSON
// path.
type TokenDiagnostic struct{ Path, Message string }

// InterchangeToken is one DTCG token parsed from an interchange document,
// before conversion to native types.
type InterchangeToken struct {
	Name, Path, DTCGType, NativeType, Group string
	Value                                   any
	Description                             *string
}

// TokenImport is the result of parsing or planning a token document: the
// usable tokens, per-entry diagnostics and a count of skipped entries.
type TokenImport struct {
	Tokens      map[string]InterchangeToken
	Diagnostics []TokenDiagnostic
	Skipped     int
}

func tokenPath(parent, key string) string {
	return parent + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func countInterchangeTokens(value any) int {
	object, ok := value.(map[string]any)
	if !ok {
		return 1
	}
	if _, token := object["$value"]; token {
		return 1
	}
	if _, pointer := object["$ref"]; pointer {
		return 1
	}
	count := 0
	for key, child := range object {
		if !strings.HasPrefix(key, "$") || key == "$root" {
			count += countInterchangeTokens(child)
		}
	}
	return count
}

// Using Decoder tokens also rejects duplicate keys instead of losing definitions.
func readTokenJSON(dec *json.Decoder, path string, depth int) (any, error) {
	if depth > 256 {
		return nil, fmt.Errorf("%s: JSON nesting exceeds 256 levels", path)
	}
	value, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	delim, structured := value.(json.Delim)
	if !structured {
		return value, nil
	}
	if delim == '{' {
		out := map[string]any{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			name, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("%s: expected an object key", path)
			}
			child := tokenPath(path, name)
			if _, exists := out[name]; exists {
				return nil, fmt.Errorf("%s: duplicate JSON key", child)
			}
			out[name], err = readTokenJSON(dec, child, depth+1)
			if err != nil {
				return nil, err
			}
		}
		if _, err := dec.Token(); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return out, nil
	}
	if delim == '[' {
		out := []any{}
		for dec.More() {
			item, err := readTokenJSON(dec, fmt.Sprintf("%s/%d", path, len(out)), depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		if _, err := dec.Token(); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s: unexpected closing delimiter", path)
}

// ParseDesignTokens parses a DTCG token JSON document into a TokenImport,
// collecting per-entry diagnostics instead of failing on the first problem.
func ParseDesignTokens(data []byte) (*TokenImport, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := readTokenJSON(dec, "#", 0)
	if err != nil {
		return nil, fmt.Errorf("token JSON: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("token JSON #: expected one complete JSON document")
	}
	root, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("token JSON #: expected a token-group object")
	}
	result := &TokenImport{Tokens: map[string]InterchangeToken{}}
	if _, resolver := root["resolutionOrder"]; resolver || root["$themes"] != nil || root["$metadata"] != nil {
		result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{"#", "Resolver and Tokens Studio theme/set manifests are unsupported; choose a plain token document and select its destination mode."})
		return result, nil
	}
	var walk func(map[string]any, []string, string, string)
	walk = func(object map[string]any, names []string, path, inherited string) {
		if _, exists := object["$extends"]; exists {
			result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{tokenPath(path, "$extends"), "Group inheritance is unsupported; this group was skipped."})
			result.Skipped += countInterchangeTokens(object)
			return
		}
		typ := inherited
		if raw, exists := object["$type"]; exists {
			var valid bool
			typ, valid = raw.(string)
			if !valid || typ == "" {
				result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{tokenPath(path, "$type"), "Expected a nonempty type string; this entry was skipped."})
				result.Skipped += countInterchangeTokens(object)
				return
			}
		}
		if raw, exists := object["$description"]; exists {
			if _, valid := raw.(string); !valid {
				result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{tokenPath(path, "$description"), "Expected a description string; this entry was skipped."})
				result.Skipped += countInterchangeTokens(object)
				return
			}
		}
		_, token := object["$value"]
		_, pointer := object["$ref"]
		if !token && !pointer && object["$description"] != nil {
			result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{tokenPath(path, "$description"), "Group descriptions have no native note field and are omitted; token descriptions are retained."})
		}
		if token || pointer {
			name := strings.Join(names, ".")
			if len(names) == 0 {
				result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{path, "A root document must contain named tokens or groups."})
				result.Skipped++
				return
			}
			entry := InterchangeToken{Name: name, Path: path, DTCGType: typ, Group: strings.Join(names[:len(names)-1], " / "), Value: object["$value"]}
			if description, exists := object["$description"]; exists {
				text := description.(string)
				entry.Description = &text
			}
			for _, key := range sortedKeys(object) {
				if !strings.HasPrefix(key, "$") || key == "$root" {
					result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{tokenPath(path, key), "An object cannot be both a token and a group; this token was skipped."})
					result.Skipped++
					return
				}
			}
			if pointer {
				result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{tokenPath(path, "$ref"), "JSON Pointer references are unsupported; this token was skipped."})
				result.Skipped++
				return
			}
			// An untyped alias takes its target's type (Format section 5.2.2).
			if _, alias := tokenAlias(entry.Value); alias && object["$type"] == nil {
				entry.DTCGType = ""
			}
			result.Tokens[name] = entry
		}
		for _, key := range sortedKeys(object) {
			if strings.HasPrefix(key, "$") && key != "$root" {
				if !slices.Contains([]string{"$type", "$value", "$description"}, key) {
					result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{tokenPath(path, key), "This metadata is not retained by the supported subset."})
				}
				continue
			}
			if token {
				continue
			}
			childPath := tokenPath(path, key)
			if key == "" || strings.ContainsAny(key, ".{}:") || strings.HasPrefix(key, "$") && key != "$root" {
				result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{childPath, "This name cannot be represented as a native dotted token path; this entry was skipped."})
				result.Skipped += countInterchangeTokens(object[key])
				continue
			}
			child, valid := object[key].(map[string]any)
			if !valid {
				result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{childPath, "Expected a token or group object; this entry was skipped."})
				result.Skipped++
				continue
			}
			if key == "$root" {
				_, hasValue := child["$value"]
				_, hasReference := child["$ref"]
				if !hasValue && !hasReference {
					result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{childPath, "Reserved $root must be a token; this entry was skipped."})
					result.Skipped += countInterchangeTokens(child)
					continue
				}
			}
			walk(child, append(append([]string(nil), names...), key), childPath, typ)
		}
	}
	walk(root, nil, "#", "")
	result.validateAliases()
	return result, nil
}

func tokenAlias(value any) (string, bool) {
	text, ok := value.(string)
	if !ok || !strings.HasPrefix(text, "{") || !strings.HasSuffix(text, "}") {
		return "", false
	}
	name := text[1 : len(text)-1]
	return name, name != "" && !strings.ContainsAny(name, "{}")
}

func nativeTokenType(typ string) string {
	switch typ {
	case "color":
		return "color"
	case "number", "dimension", "fontWeight":
		return "number"
	case "fontFamily":
		return "string"
	}
	return ""
}

func (result *TokenImport) reject(name, field, message string) {
	entry, exists := result.Tokens[name]
	if !exists {
		return
	}
	path := entry.Path
	if field != "" {
		for _, segment := range strings.Split(field, "/") {
			path = tokenPath(path, segment)
		}
	}
	result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{path, message})
	result.Skipped++
	delete(result.Tokens, name)
}

func (result *TokenImport) validateAliases() {
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(name string) bool {
		entry, exists := result.Tokens[name]
		if !exists {
			return false
		}
		if done[name] {
			return true
		}
		if visiting[name] {
			result.reject(name, "$value", "Alias cycle at "+name+"; token skipped.")
			return false
		}
		visiting[name] = true
		defer delete(visiting, name)
		if target, alias := tokenAlias(entry.Value); alias {
			if !visit(target) {
				result.reject(name, "$value", "Alias target "+target+" is missing, cyclic, or skipped; token skipped.")
				return false
			}
			targetType := result.Tokens[target].DTCGType
			if entry.DTCGType != "" && entry.DTCGType != targetType {
				result.reject(name, "$type", "Alias type conflicts with target "+target+" ("+targetType+"); token skipped.")
				return false
			}
			entry.DTCGType = targetType
			entry.Value = "$" + target
		} else {
			converted, field, err := ImportTokenValue(entry.DTCGType, entry.Value)
			if err != nil {
				result.reject(name, field, err.Error())
				return false
			}
			entry.Value = converted
		}
		entry.NativeType = nativeTokenType(entry.DTCGType)
		result.Tokens[name] = entry
		done[name] = true
		return true
	}
	for _, name := range sortedKeys(result.Tokens) {
		visit(name)
	}
}

// ImportTokenValue converts a DTCG $value to its native token representation,
// returning the JSON path of the offending field on error.
func ImportTokenValue(typ string, value any) (any, string, error) {
	unsupported := func(message string) (any, string, error) {
		return nil, "$value", fmt.Errorf("%s; token skipped", message)
	}
	at := func(field, message string) (any, string, error) {
		return nil, "$value/" + field, fmt.Errorf("%s; token skipped", message)
	}
	switch typ {
	case "color":
		if legacy, ok := value.(string); ok {
			color, err := TokenHex(legacy)
			return color, "$value", err
		}
		object, ok := value.(map[string]any)
		if !ok {
			return unsupported("Expected an sRGB color object or legacy hex color")
		}
		if object["colorSpace"] != "srgb" {
			return at("colorSpace", "Only the srgb color space is supported")
		}
		components, ok := object["components"].([]any)
		if !ok || len(components) != 3 {
			return at("components", "sRGB needs exactly three numeric components")
		}
		channels := make([]byte, 4)
		channels[3] = 255
		for i, component := range components {
			number, valid := Number(component)
			if !valid || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number > 1 {
				return at(fmt.Sprintf("components/%d", i), "sRGB component must be a number in [0,1]; none is unsupported")
			}
			// Native color channels are 8-bit: maximum normalized error is 1/510.
			channels[i] = byte(math.Round(number * 255))
		}
		if alpha, present := object["alpha"]; present {
			number, valid := Number(alpha)
			if !valid || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number > 1 {
				return at("alpha", "Alpha must be a number in [0,1]")
			}
			channels[3] = byte(math.Round(number * 255))
		}
		if fallback, present := object["hex"]; present {
			text, valid := fallback.(string)
			if _, err := TokenHex(text); !valid || err != nil || len(text) != 7 {
				return at("hex", "Color hex fallback must contain six hex digits")
			}
		}
		if channels[3] == 255 {
			channels = channels[:3]
		}
		return "#" + strings.ToUpper(hex.EncodeToString(channels)), "", nil
	case "dimension":
		object, ok := value.(map[string]any)
		if !ok {
			return unsupported("Expected a dimension object")
		}
		if object["unit"] != "px" {
			return at("unit", "Only dimension objects with unit px are supported; rem has no conversion policy")
		}
		value = object["value"]
		fallthrough
	case "number", "fontWeight":
		number, ok := Number(value)
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
			if typ == "dimension" {
				return at("value", "Expected a finite numeric dimension value")
			}
			return unsupported("Expected a finite numeric value")
		}
		if typ == "fontWeight" && (number < 1 || number > 1000) {
			return unsupported("Numeric fontWeight must be in [1,1000]")
		}
		return value, "", nil
	case "fontFamily":
		if family, ok := value.(string); ok && !strings.HasPrefix(family, "$") {
			return family, "", nil
		}
		return unsupported("Only a single fontFamily string is supported")
	default:
		return nil, "$type", fmt.Errorf("unsupported or missing DTCG type %q; token skipped", typ)
	}
}

// TokenHex normalizes a legacy hex color string to #RRGGBB or #RRGGBBAA.
func TokenHex(text string) (string, error) {
	if !strings.HasPrefix(text, "#") || !slices.Contains([]int{4, 5, 7, 9}, len(text)) {
		return "", errors.New("expected legacy #RGB, #RGBA, #RRGGBB, or #RRGGBBAA color; token skipped")
	}
	r, g, b, a, ok := ParseHexColor(text)
	if !ok {
		return "", errors.New("invalid legacy hex color; token skipped")
	}
	if a == 255 {
		return fmt.Sprintf("#%02X%02X%02X", r, g, b), nil
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", r, g, b, a), nil
}

// PlanTokenImport validates a parsed token import against the destination
// document without changing it, dropping entries that conflict.
func PlanTokenImport(d *Document, source *TokenImport) *TokenImport {
	plan := &TokenImport{Tokens: map[string]InterchangeToken{}, Diagnostics: append([]TokenDiagnostic(nil), source.Diagnostics...), Skipped: source.Skipped}
	for name, token := range source.Tokens {
		plan.Tokens[name] = token
	}
	if d == nil || d.DesignSystem() == nil {
		for _, name := range sortedKeys(plan.Tokens) {
			plan.reject(name, "", "The destination is no longer a native design system; choose a design system before importing.")
		}
		return plan
	}
	for _, name := range sortedKeys(plan.Tokens) {
		entry := plan.Tokens[name]
		if existing := d.Variables[name]; existing != nil {
			metadata := d.DesignSystem().Tokens[name]
			if existing.Type != entry.NativeType || metadata.DTCGType != "" && metadata.DTCGType != entry.DTCGType || metadata.Unit != "" && (entry.DTCGType != "dimension" || metadata.Unit != "px") || metadata.RenamedTo != "" {
				plan.reject(name, "", "Name/type conflict with an existing token or retained rename alias; existing bindings and values are unchanged.")
			}
		}
	}
	plan.pruneAliases()
	return plan
}

func (result *TokenImport) pruneAliases() {
	for changed := true; changed; {
		changed = false
		for _, name := range sortedKeys(result.Tokens) {
			if target, alias := VarName(result.Tokens[name].Value); alias {
				if _, exists := result.Tokens[target]; !exists {
					result.reject(name, "$value", "Alias dependency "+target+" was omitted; token skipped.")
					changed = true
				}
			}
		}
	}
}

// ImportDesignTokens commits a planned token import into the workspace's
// design system for the selected theme.
func (w *Workspace) ImportDesignTokens(source *TokenImport, theme, copyFrom Theme) (*TokenImport, error) {
	if w.Doc.DesignSystem() == nil {
		return nil, errors.New("choose a native design system as the import destination")
	}
	plan := PlanTokenImport(w.Doc, source)
	if len(plan.Tokens) == 0 {
		return plan, errors.New("no supported tokens to import")
	}
	err := w.Edit("Import design tokens", func(d *Document) error {
		return d.applyTokenImport(plan, theme, copyFrom)
	})
	return plan, err
}

// applyTokenImport writes a planned import into one mode of a design system,
// creating the mode from copyFrom when it does not exist. Callers wrap it in
// Workspace.Edit.
func (d *Document) applyTokenImport(plan *TokenImport, theme, copyFrom Theme) error {
	for _, axis := range sortedKeys(theme) {
		if axis == "" || strings.TrimSpace(theme[axis]) == "" {
			return errors.New("choose a nonempty destination axis and mode")
		}
		if !slices.Contains(d.Themes[axis], theme[axis]) {
			sourceMode := d.DefaultTheme()[axis]
			if copyFrom[axis] != "" {
				sourceMode = copyFrom[axis]
			}
			if err := d.CopyThemeMode(axis, sourceMode, theme[axis]); err != nil {
				return err
			}
		}
	}
	if d.Variables == nil {
		d.Variables = map[string]*Variable{}
	}
	if d.DesignSystem().Tokens == nil {
		d.DesignSystem().Tokens = map[string]TokenMetadata{}
	}
	for _, name := range sortedKeys(plan.Tokens) {
		entry := plan.Tokens[name]
		if d.Variables[name] == nil {
			value := CloneValue(entry.Value)
			if len(theme) > 0 {
				value = []any{}
			}
			d.Variables[name] = &Variable{Type: entry.NativeType, Value: value}
		}
		if err := d.SetVariableThemeValue(name, theme, entry.Value); err != nil {
			return err
		}
		metadata := d.DesignSystem().Tokens[name]
		if metadata.Group == "" {
			metadata.Group = entry.Group
		}
		metadata.DTCGType = entry.DTCGType
		if entry.DTCGType == "dimension" {
			metadata.Unit = "px"
		}
		if entry.Description != nil {
			metadata.Description = *entry.Description
		}
		d.DesignSystem().Tokens[name] = metadata
	}
	return nil
}

// ExportDesignTokens serializes the design system's tokens for the selected
// theme as a DTCG JSON document.
func ExportDesignTokens(d *Document, theme Theme) ([]byte, *TokenImport, error) {
	if d.DesignSystem() == nil {
		return nil, nil, errors.New("choose a native design system to export")
	}
	result := &TokenImport{Tokens: map[string]InterchangeToken{}}
	for _, name := range sortedKeys(d.Variables) {
		metadata, variable := d.DesignSystem().Tokens[name], d.Variables[name]
		path := "#"
		for _, segment := range strings.Split(name, ".") {
			path = tokenPath(path, segment)
		}
		entry := InterchangeToken{Name: name, Path: path, DTCGType: metadata.DTCGType}
		result.Tokens[name] = entry
		if variable == nil {
			result.reject(name, "", "Missing variable definition; omitted.")
			continue
		}
		if entry.DTCGType == "" && slices.Contains([]string{"color", "number"}, variable.Type) {
			entry.DTCGType = variable.Type
		}
		if nativeTokenType(entry.DTCGType) == "" || nativeTokenType(entry.DTCGType) != variable.Type || entry.DTCGType == "dimension" && metadata.Unit != "px" {
			result.reject(name, "", "Native type has no supported DTCG mapping or conflicts with its semantic metadata; omitted.")
			continue
		}
		validName := true
		segments := strings.Split(name, ".")
		for i, segment := range segments {
			if segment == "" || strings.ContainsAny(segment, "{}:") || strings.HasPrefix(segment, "$") && segment != "$root" || segment == "$root" && i != len(segments)-1 {
				validName = false
			}
		}
		if !validName {
			result.reject(name, "", "Name cannot be represented in the declared token subset; omitted.")
			continue
		}
		value, selected := d.VariableValue(name, theme)
		if !selected {
			result.reject(name, "", "No value exists for the selected mode; omitted.")
			continue
		}
		if target, alias := VarName(value); alias {
			entry.Value = "$" + target
		} else {
			converted, err := ExportTokenValue(entry.DTCGType, value)
			if err != nil {
				result.reject(name, "$value", err.Error())
				continue
			}
			entry.Value = converted
		}
		if metadata.Description != "" {
			text := metadata.Description
			entry.Description = &text
		}
		result.Tokens[name] = entry
	}
	for _, name := range sortedKeys(result.Tokens) {
		for _, other := range sortedKeys(result.Tokens) {
			if strings.HasPrefix(other, name+".") {
				result.reject(name, "", "Token/group path conflict with "+other+"; omitted.")
				break
			}
		}
	}
	result.pruneAliases()
	for _, name := range sortedKeys(result.Tokens) {
		entry := result.Tokens[name]
		if target, alias := VarName(entry.Value); alias {
			if _, err := d.eval("$"+name, theme); err != nil || result.Tokens[target].DTCGType != entry.DTCGType {
				result.reject(name, "$value", "Alias is cyclic or has an incompatible target type; omitted.")
			}
		}
	}
	result.pruneAliases()
	root := map[string]any{}
	for _, name := range sortedKeys(result.Tokens) {
		entry := result.Tokens[name]
		object := root
		segments := strings.Split(name, ".")
		for _, segment := range segments[:len(segments)-1] {
			if object[segment] == nil {
				object[segment] = map[string]any{}
			}
			object = object[segment].(map[string]any)
		}
		value := entry.Value
		if target, alias := VarName(value); alias {
			value = "{" + target + "}"
		}
		token := map[string]any{"$type": entry.DTCGType, "$value": value}
		if entry.Description != nil {
			token["$description"] = *entry.Description
		}
		object[segments[len(segments)-1]] = token
	}
	data, err := json.MarshalIndent(root, "", "  ")
	return append(data, '\n'), result, err
}

// ExportTokenValue converts a native token value to its DTCG representation.
func ExportTokenValue(typ string, value any) (any, error) {
	switch typ {
	case "color":
		text, ok := value.(string)
		color, err := TokenHex(text)
		if !ok || err != nil {
			return nil, errors.New("color is not a supported native hex value; omitted")
		}
		r, g, b, a, _ := ParseHexColor(color)
		return map[string]any{"colorSpace": "srgb", "components": []float64{float64(r) / 255, float64(g) / 255, float64(b) / 255}, "alpha": float64(a) / 255}, nil
	case "dimension":
		if _, _, err := ImportTokenValue("number", value); err != nil {
			return nil, err
		}
		return map[string]any{"value": value, "unit": "px"}, nil
	default:
		converted, _, err := ImportTokenValue(typ, value)
		return converted, err
	}
}
