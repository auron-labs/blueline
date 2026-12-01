package session

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"strings"
)

// CheckFindings is never nil, so it serializes as a list.
func (s *Session) CheckFindings() []ble.BindingFinding {
	return append([]ble.BindingFinding{}, s.checkFindings()...)
}

// checkFindings is CheckFindings without the copy, which callers must not
// modify. Only the layers an edit touched are checked again; the rest keep
// their findings.
func (s *Session) checkFindings() []ble.BindingFinding {
	if s.derived.findingsSet {
		return s.derived.findings
	}
	layers := make([]*layerChecks, len(s.Doc.Children))
	var check *ble.BindingCheck
	for i, n := range s.Doc.Children {
		c := s.layerCheck(n)
		if !c.findingsSet {
			if check == nil {
				check = s.Doc.NewBindingCheck()
			}
			c.bindings, c.icons, c.quality = check.Layer(n), s.iconFindings(n), s.Doc.LayerQuality(n)
			c.findingsSet = true
		}
		layers[i] = c
	}
	laid := s.Layout()
	// Overflow is checked again only in layers laid out anew.
	overflow := make([]*layerMarks, len(laid.Roots))
	for i, r := range laid.Roots {
		m := s.marks[r]
		if !m.overflowSet {
			m.overflow, m.overflowSet = laid.RootOverflowFindings(r), true
		}
		overflow[i] = m
	}
	overlap := laid.OverlapFindings()
	runs := s.ScriptRuns()
	scripts := scriptFindings(runs)
	size := len(scripts) + len(overlap)
	for _, c := range layers {
		size += len(c.bindings) + len(c.icons) + len(c.quality)
	}
	for _, m := range overflow {
		size += len(m.overflow)
	}
	// Script errors first, then by kind: bindings, icons, overflow, overlap
	// and quality.
	findings := append(make([]ble.BindingFinding, 0, size), scripts...)
	for _, c := range layers {
		findings = append(findings, c.bindings...)
	}
	for _, c := range layers {
		findings = append(findings, c.icons...)
	}
	for _, m := range overflow {
		findings = append(findings, m.overflow...)
	}
	findings = append(findings, overlap...)
	for _, c := range layers {
		findings = append(findings, c.quality...)
	}
	markGenerated(findings[len(scripts):], runs)
	s.derived.findings, s.derived.findingsSet = findings, true
	return findings
}

// FindingCounts is how many of the design's findings are errors and how many
// are warnings, as isError tells them apart. It does not copy the findings.
func (s *Session) FindingCounts(isError func(ble.BindingFinding) bool) (errors, warnings int) {
	for _, f := range s.checkFindings() {
		if isError(f) {
			errors++
		} else {
			warnings++
		}
	}
	return errors, warnings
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
