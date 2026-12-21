package editor

// design_issues.go: how the Design tab files the check's findings: into groups
// by what is wrong, and literal values into one row for each value and the
// token it matches.

import (
	"blueline/internal/ble"
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const notUsingTokens = "Not using tokens"

// issueCategory is a group of the Design tab and the findings it holds. An
// open one lists them until it is folded.
type issueCategory struct {
	title string
	kinds []string
	open  bool
}

// issueCategories are the groups of problems, errors first. The last takes any
// kind the others do not.
var issueCategories = []issueCategory{
	{title: "Missing tokens", kinds: []string{ble.FindingMissingToken, ble.FindingUnresolvedToken}, open: true},
	{title: "Unlinked copies", kinds: []string{ble.FindingDetachedInstance}},
	{title: "Missing icons", kinds: []string{ble.FindingUnknownIcon}},
	{title: "Script errors", kinds: []string{ble.FindingScriptError}},
	{title: notUsingTokens, kinds: []string{ble.FindingLiteral}, open: true},
	{title: "Spills past its frame", kinds: []string{ble.FindingOverflow}},
	{title: "Overlapping screens", kinds: []string{ble.FindingOverlap}},
	{title: "Broken links", kinds: []string{ble.FindingBrokenLink}},
	{title: "Low contrast", kinds: []string{ble.FindingLowContrast}},
	{title: "Generated ids", kinds: []string{ble.FindingGeneratedID}},
	{title: "Placeholder text", kinds: []string{ble.FindingPlaceholderCopy}},
	{title: "Other"},
}

type findingGroup struct {
	issueCategory
	findings []ble.BindingFinding
}

// groupFindings files the findings that are problems under their categories,
// leaving out the empty ones, and returns the advisory ones apart.
func groupFindings(findings []ble.BindingFinding) (groups []findingGroup, advisory []ble.BindingFinding) {
	filed := make([][]ble.BindingFinding, len(issueCategories))
	for _, f := range findings {
		if f.Advisory {
			advisory = append(advisory, f)
			continue
		}
		i := slices.IndexFunc(issueCategories, func(c issueCategory) bool { return slices.Contains(c.kinds, f.Kind) })
		if i < 0 {
			i = len(issueCategories) - 1
		}
		filed[i] = append(filed[i], f)
	}
	for i, list := range filed {
		if len(list) > 0 {
			groups = append(groups, findingGroup{issueCategories[i], list})
		}
	}
	return groups, advisory
}

// literalGroup is the literal findings that are one change: a property's value
// and the token it should use.
type literalGroup struct {
	key      string
	property string // without a list index, such as "padding"
	label    string
	value    any
	token    string
	findings []ble.BindingFinding
	layers   []string // the ids of the layers, each once
	noun     string   // what the layers are: "text layer", "frame" or "layer"
}

// literalGroups files literal findings by property, value and suggested token,
// and by layer too when perLayer, the ones on the most layers first. typeOf is
// the type of a layer.
func literalGroups(findings []ble.BindingFinding, typeOf func(nodeID string) string, perLayer bool) []literalGroup {
	var groups []literalGroup
	index := map[string]int{}
	for _, f := range findings {
		if f.Kind != ble.FindingLiteral || len(f.SuggestedTokens) == 0 {
			continue
		}
		property, _, _ := strings.Cut(f.Property, "[")
		label, kind := ble.PropertyLabel(property), typeOf(f.NodeID)
		if property == "fill" && kind == "text" {
			label = "Text colour"
		}
		noun := "layer"
		switch {
		case kind == "text" && label != "Text colour":
			noun = "text layer"
		case kind == "frame":
			noun = "frame"
		}
		key := label + "|" + strings.ToLower(fmt.Sprint(f.Value)) + "|" + f.SuggestedTokens[0]
		if perLayer {
			key += "|" + f.NodeID
		}
		i, ok := index[key]
		if !ok {
			i = len(groups)
			index[key] = i
			groups = append(groups, literalGroup{key: key, property: property, label: label, value: f.Value, token: f.SuggestedTokens[0], noun: noun})
		}
		g := &groups[i]
		g.findings = append(g.findings, f)
		if !slices.Contains(g.layers, f.NodeID) {
			g.layers = append(g.layers, f.NodeID)
			if g.noun != noun {
				g.noun = "layer"
			}
		}
	}
	slices.SortStableFunc(groups, func(a, b literalGroup) int { return cmp.Compare(len(b.layers), len(a.layers)) })
	return groups
}

// shownValue is the group's literal as the person reads it.
func (g literalGroup) shownValue() string {
	if ble.PropertyTokenType(g.property) == "color" {
		return strings.ToUpper(fmt.Sprint(g.value))
	}
	if n, ok := ble.Number(g.value); ok {
		return formatNumber(n)
	}
	return fmt.Sprint(g.value)
}

func (g literalGroup) shownToken() string {
	if ble.PropertyTokenType(g.property) == "color" {
		return colorTokenName(g.token)
	}
	return tokenName(strings.TrimPrefix(g.token, "$"))
}

// overflowText says how far the content of a frame runs past it, from the
// edges an overflow finding reports, such as "right by 7, bottom by 5".
func overflowText(edges, frame string) string {
	var past []string
	for _, part := range strings.Split(edges, ", ") {
		if edge, by, found := strings.Cut(part, " by "); found {
			past = append(past, by+" px past the "+edge+" edge")
		}
	}
	return "Runs " + strings.Join(past, " and ") + " of " + frame + ". Let " + frame + " fit its content, or shrink or wrap the content."
}
