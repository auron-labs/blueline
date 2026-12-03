package ble

import "strings"

// DesignSystemContext is the design system catalogue the Agent and MCP
// receive.
type DesignSystemContext struct {
	Alias       string                           `json:"alias,omitempty"`
	Title       string                           `json:"title,omitempty"`
	Overview    string                           `json:"overview,omitempty"`
	Unavailable string                           `json:"unavailable,omitempty"`
	Themes      map[string][]string              `json:"themes,omitempty"`
	ActiveTheme Theme                            `json:"activeTheme,omitempty"`
	Tokens      map[string]DesignSystemToken     `json:"tokens,omitempty"`
	TextStyles  map[string]TextStyleMetadata     `json:"textStyles,omitempty"`
	Components  map[string]DesignSystemComponent `json:"components,omitempty"`
}

// DesignSystemToken is one catalogue token: its type, resolved value and
// metadata.
type DesignSystemToken struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
	TokenMetadata
}

// DesignSystemComponent is one catalogue component: name, slot suggestions
// and metadata.
type DesignSystemComponent struct {
	Name string `json:"name"`
	// Slots maps the id of each slot frame inside the component to the
	// component ids it suggests.
	Slots map[string][]string `json:"slots,omitempty"`
	ComponentMetadata
}

// DesignSystemContext returns the catalogue the Agent and MCP receive,
// derived from authoritative native data.
func (d *Document) DesignSystemContext() *DesignSystemContext {
	owner, alias, prefix := d, "", ""
	if d.DesignSystem() == nil {
		if d.Blueline == nil || d.Blueline.DesignSystemAlias == "" {
			return nil
		}
		alias = d.Blueline.DesignSystemAlias
		owner, prefix = d.Library(alias), alias+":"
	}
	if owner == nil || owner.DesignSystem() == nil {
		return &DesignSystemContext{Alias: alias, Unavailable: "Attached system could not be loaded. Keep its import and metadata."}
	}
	system := owner.DesignSystem()
	context := &DesignSystemContext{
		Alias: alias, Title: system.Title, Overview: system.Overview,
		Themes: cloneStringSlices(owner.Themes), ActiveTheme: owner.DefaultTheme(),
		Tokens: map[string]DesignSystemToken{}, TextStyles: map[string]TextStyleMetadata{}, Components: map[string]DesignSystemComponent{},
	}
	for axis, mode := range d.DefaultTheme() {
		context.ActiveTheme[axis] = mode
	}
	qualify := func(name string) string { return prefix + name }
	for name, variable := range owner.Variables {
		if variable == nil {
			continue
		}
		metadata := system.Tokens[name]
		if metadata.RenamedTo != "" {
			metadata.RenamedTo = qualify(metadata.RenamedTo)
		}
		context.Tokens["$"+qualify(name)] = DesignSystemToken{variable.Type, MapVariableRefs(variable.Value, qualify), metadata}
	}
	for name, style := range system.TextStyles {
		style.Properties = cloneStringMap(style.Properties)
		for property, value := range style.Properties {
			style.Properties[property] = MapVariableRefs(value, qualify).(string)
		}
		context.TextStyles[name] = style
	}
	for _, node := range owner.Components() {
		slots := map[string][]string{}
		node.Each(func(c *Node) bool {
			if suggested, ok := c.Slot(); ok {
				qualified := make([]string, len(suggested))
				for i, id := range suggested {
					qualified[i] = id
					if !strings.Contains(id, ":") {
						qualified[i] = qualify(id)
					}
				}
				slots[c.ID] = qualified
			}
			return true
		})
		context.Components[qualify(node.ID)] = DesignSystemComponent{node.Label(), slots, system.Components[node.ID]}
	}
	return context
}
