package session

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"strings"
)

// CheckFindings is never nil, so it serializes as a list.
func (s *Session) CheckFindings() []ble.BindingFinding {
	if !s.derived.findingsSet {
		var bindings, icons, quality []ble.BindingFinding
		var check *ble.BindingCheck
		for _, n := range s.Doc.Children {
			c := s.layerCheck(n)
			if !c.findingsSet {
				if check == nil {
					check = s.Doc.NewBindingCheck()
				}
				c.bindings, c.icons, c.quality = check.Layer(n), s.iconFindings(n), s.Doc.LayerQuality(n)
				c.findingsSet = true
			}
			bindings = append(bindings, c.bindings...)
			icons = append(icons, c.icons...)
			quality = append(quality, c.quality...)
		}
		findings := append(append([]ble.BindingFinding{}, bindings...), icons...)
		laid := s.Layout()
		findings = append(findings, laid.OverflowFindings()...)
		findings = append(findings, laid.OverlapFindings()...)
		findings = append(findings, quality...)
		runs := s.ScriptRuns()
		markGenerated(findings, runs)
		findings = append(scriptFindings(runs), findings...)
		s.derived.findings, s.derived.findingsSet = findings, true
	}
	return append([]ble.BindingFinding{}, s.derived.findings...)
}

func (s *Session) iconFindings(root *ble.Node) []ble.BindingFinding {
	var findings []ble.BindingFinding
	root.Each(func(n *ble.Node) bool {
		if n.Type != "icon" {
			return true
		}
		name, _ := s.Doc.EvalStr(n, "icon", nil)
		library, _ := s.Doc.EvalStr(n, "library", nil)
		weight, _ := s.Doc.EvalNum(n, "weight", nil)
		if _, problem := icons.Lookup(library, name, weight); problem != "" {
			if lib, ok := icons.FindLibrary(library); ok {
				if similar := icons.Similar(lib, name); len(similar) > 0 {
					problem += "; similar: " + strings.Join(similar, ", ")
				}
			}
			findings = append(findings, ble.BindingFinding{NodeID: n.ID, Property: "icon", Kind: ble.FindingUnknownIcon, Value: name, Problem: problem})
		}
		return true
	})
	return findings
}
