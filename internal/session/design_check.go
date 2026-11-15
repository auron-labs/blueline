package session

import (
	"maquette/internal/icons"
	"maquette/internal/mqt"
	"strings"
)

// CheckFindings is never nil, so it serializes as a list.
func (s *Session) CheckFindings() []mqt.BindingFinding {
	if !s.derived.findingsSet {
		var bindings, icons, quality []mqt.BindingFinding
		var check *mqt.BindingCheck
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
		findings := append(append([]mqt.BindingFinding{}, bindings...), icons...)
		laid := s.Layout()
		findings = append(findings, laid.OverflowFindings()...)
		findings = append(findings, laid.OverlapFindings()...)
		findings = append(findings, quality...)
		s.derived.findings, s.derived.findingsSet = findings, true
	}
	return append([]mqt.BindingFinding{}, s.derived.findings...)
}

// iconSynonyms names the icon to suggest for a common name other libraries use
// that has no Lucide match by text. They are only suggestions, never aliases.
var iconSynonyms = map[string]string{"history": "clock"}

// similarIcons suggests icons for a name that is not one, trying its first
// word when no icon contains the whole name.
func similarIcons(lib *icons.Library, name string) []string {
	if similar := icons.Search(lib, name, 3); len(similar) > 0 {
		return similar
	}
	if synonym, ok := iconSynonyms[icons.Canonical(name)]; ok {
		if similar := icons.Search(lib, synonym, 3); len(similar) > 0 {
			return similar
		}
	}
	first, _, _ := strings.Cut(icons.Canonical(name), "-")
	return icons.Search(lib, first, 3)
}

func (s *Session) iconFindings(root *mqt.Node) []mqt.BindingFinding {
	var findings []mqt.BindingFinding
	root.Each(func(n *mqt.Node) bool {
		if n.Type != "icon" {
			return true
		}
		name, _ := s.Doc.EvalStr(n, "icon", nil)
		library, _ := s.Doc.EvalStr(n, "library", nil)
		weight, _ := s.Doc.EvalNum(n, "weight", nil)
		if _, problem := icons.Lookup(library, name, weight); problem != "" {
			if lib, ok := icons.FindLibrary(library); ok {
				if similar := similarIcons(lib, name); len(similar) > 0 {
					problem += "; similar: " + strings.Join(similar, ", ")
				}
			}
			findings = append(findings, mqt.BindingFinding{NodeID: n.ID, Property: "icon", Kind: mqt.FindingUnknownIcon, Value: name, Problem: problem})
		}
		return true
	})
	return findings
}
