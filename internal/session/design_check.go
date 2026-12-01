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
		laid := s.Layout()
		for i, n := range s.Doc.Children {
			c := s.layerCheck(n)
			if !c.findingsSet {
				if check == nil {
					check = s.Doc.NewBindingCheck()
				}
				c.bindings, c.icons, c.quality = check.Layer(n), s.iconFindings(laid.Roots[i]), s.Doc.LayerQuality(n)
				c.findingsSet = true
			}
			bindings = append(bindings, c.bindings...)
			icons = append(icons, c.icons...)
			quality = append(quality, c.quality...)
		}
		findings := append(append([]ble.BindingFinding{}, bindings...), icons...)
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

func (s *Session) iconFindings(root *ble.Expanded) []ble.BindingFinding {
	var findings []ble.BindingFinding
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		if e.Node.Type == "icon" {
			theme := s.Doc.ThemeAt(e)
			name, _ := s.Doc.EvalStr(e.Node, "icon", theme)
			library, _ := s.Doc.EvalStr(e.Node, "library", theme)
			weight, _ := s.Doc.EvalNum(e.Node, "weight", theme)
			if _, problem := icons.Lookup(library, name, weight); problem != "" {
				if lib, ok := icons.FindLibrary(library); ok && !icons.IsIconifyLibrary(library) {
					if similar := icons.Similar(lib, name); len(similar) > 0 {
						problem += "; similar: " + strings.Join(similar, ", ")
					}
				}
				id := e.Node.ID
				if e.Ref != nil && e.Node.ID != e.Ref.ID {
					id = e.Path()
				}
				findings = append(findings, ble.BindingFinding{NodeID: id, Property: "icon", Kind: ble.FindingUnknownIcon, Value: name, Problem: problem})
			}
		}
		for _, child := range e.Children {
			walk(child)
		}
	}
	walk(root)
	return findings
}
