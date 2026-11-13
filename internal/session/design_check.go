package session

import (
	"maquette/internal/icons"
	"maquette/internal/mqt"
	"strings"
)

// CheckFindings is never nil, so it serializes as a list.
func (s *Session) CheckFindings() []mqt.BindingFinding {
	if !s.derived.findingsSet {
		findings := append([]mqt.BindingFinding{}, s.Doc.CheckBindings()...)
		s.derived.findings, s.derived.findingsSet = append(findings, s.iconFindings()...), true
		s.derived.findings = append(s.derived.findings, s.Layout().OverlapFindings()...)
		s.derived.findings = append(s.derived.findings, s.Doc.CheckQuality()...)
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

func (s *Session) iconFindings() []mqt.BindingFinding {
	var findings []mqt.BindingFinding
	for _, root := range s.Doc.Children {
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
	}
	return findings
}
