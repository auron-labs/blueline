package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// maxCheckFindings caps the findings one check_design call lists, so the
// result stays small enough for an agent to read in place.
const maxCheckFindings = 50

// Importance of a finding: a defect in what renders or binds, then other
// findings, then advisories and suggestions.
const (
	findingDefect = iota
	findingOrdinary
	findingAdvisory
)

func findingImportance(f ble.BindingFinding) int {
	switch f.Kind {
	case ble.FindingScriptError, ble.FindingOverlap, ble.FindingOverflow, ble.FindingUnknownIcon, ble.FindingFontFallback,
		ble.FindingMissingToken, ble.FindingUnresolvedToken, ble.FindingLowContrast, ble.FindingBrokenLink:
		return findingDefect
	case ble.FindingComponentCandidate:
		return findingAdvisory
	}
	if f.Advisory {
		return findingAdvisory
	}
	return findingOrdinary
}

// scopeNodeIDs returns the ids of the given nodes and all their descendants.
// A section stands for the top-level layers it holds.
func scopeNodeIDs(doc *ble.Document, ids []string) (map[string]bool, error) {
	scope := map[string]bool{}
	add := func(n *ble.Node) {
		n.Each(func(d *ble.Node) bool {
			scope[d.ID] = true
			return true
		})
	}
	for _, id := range ids {
		n := doc.Find(id)
		if n == nil {
			return nil, fmt.Errorf("check_design: no node %q in this design", id)
		}
		add(n)
		if n.Type != ble.SectionType {
			continue
		}
		for _, member := range n.SectionMembers() {
			if m := doc.Find(member); m != nil {
				add(m)
			}
		}
	}
	return scope, nil
}

// inScope reports whether a finding is on a scoped node, or is an overlap
// with one. Findings inside an instance address "instanceId/path".
func inScope(scope map[string]bool, f ble.BindingFinding) bool {
	id, _, _ := strings.Cut(f.NodeID, "/")
	return scope[id] || (f.With != "" && scope[f.With])
}

func (c *toolCall) checkDesign() (any, error) {
	p, err := decode[struct {
		FilePath string   `json:"filePath"`
		Bind     bool     `json:"bind"`
		NodeIDs  []string `json:"nodeIds"`
	}](c, invalidPayload("check_design"))
	if err != nil {
		return nil, err
	}
	if p.FilePath == "" {
		return nil, errors.New("check_design: filePath required")
	}
	var s *session.Session
	c.env.OnMain(func() { s, err = c.pickOrOpen(c.turn, p.FilePath) })
	if err != nil {
		return nil, err
	}
	var scope map[string]bool
	if len(p.NodeIDs) > 0 {
		c.env.OnMain(func() { scope, err = scopeNodeIDs(s.Doc, p.NodeIDs) })
		if err != nil {
			return nil, err
		}
	}
	result := map[string]any{"filePath": p.FilePath}
	if p.Bind {
		var bound int
		c.env.OnMain(func() { bound, err = s.WS.ConnectTokens() })
		if err != nil {
			return nil, err
		}
		result["boundCount"] = bound
	}
	c.loadRemoteAssets(s)
	var findings []ble.BindingFinding
	c.env.OnMain(func() { findings = append(s.CheckFindings(), session.FontFallbackFindings(s.MissingFonts())...) })
	findings = append(findings, c.componentCandidateFindings(p.FilePath)...)
	if scope != nil {
		findings = slices.DeleteFunc(findings, func(f ble.BindingFinding) bool { return !inScope(scope, f) })
	}
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.Kind]++
	}
	slices.SortStableFunc(findings, func(a, b ble.BindingFinding) int { return findingImportance(a) - findingImportance(b) })
	if omitted := len(findings) - maxCheckFindings; omitted > 0 {
		findings = findings[:maxCheckFindings]
		result["omitted"] = omitted
		result["hint"] = "Pass nodeIds (the screens you changed) to list only the findings on them."
	}
	result["counts"] = counts
	result["findings"] = findings
	var noSystem bool
	c.env.OnMain(func() { noSystem = s.Doc.DesignSystemContext() == nil })
	if noSystem {
		result["message"] = "No design system is attached, so values cannot be matched to tokens or components."
	}
	return result, nil
}
