package session

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"reflect"
	"strings"
)

// CheckFindings is never nil, so it serializes as a list.
func (s *Session) CheckFindings() []ble.BindingFinding {
	if !s.derived.findingsSet {
		var bindings, icons, quality []ble.BindingFinding
		var check *ble.BindingCheck
		laid := s.Layout()
		for _, n := range laid.Layers() {
			c := s.layerCheck(n)
			if !c.findingsSet {
				if check == nil {
					check = s.Doc.NewBindingCheck()
				}
				c.bindings, c.quality = check.Layer(n), s.Doc.LayerQuality(n)
				c.findingsSet = true
			}
			bindings = append(bindings, c.bindings...)
			quality = append(quality, c.quality...)
		}
		icons = s.iconFindings(laid)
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

func unchangedInstanceIcon(e *ble.Expanded) bool {
	if e.Ref == nil || e.Source == nil || e.Source == e.Node {
		return false
	}
	prefix := ""
	if i := strings.LastIndexByte(e.Ref.RefID(), ':'); i >= 0 {
		prefix = e.Ref.RefID()[:i+1]
	}
	for _, prop := range []string{"icon", "library", "weight"} {
		instanceValue, instanceHas := e.Node.Get(prop)
		originValue, originHas := e.Source.Get(prop)
		if instanceHas != originHas {
			return false
		}
		if !instanceHas {
			continue
		}
		if prefix != "" {
			originValue = ble.MapVariableRefs(originValue, func(name string) string { return prefix + name })
		}
		if !reflect.DeepEqual(instanceValue, originValue) {
			return false
		}
	}
	return true
}

type iconFindingKey struct {
	source                 *ble.Node
	library, name, problem string
	weight                 float64
}

type iconFindingCandidate struct {
	key       iconFindingKey
	finding   ble.BindingFinding
	inherited bool
}

func (s *Session) iconFindings(laid *ble.LaidOut) []ble.BindingFinding {
	var candidates []iconFindingCandidate
	documentKeys := map[iconFindingKey]bool{}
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
				source := e.Source
				if source == nil {
					source = e.Node
				}
				key := iconFindingKey{source: source, library: library, name: name, weight: weight, problem: problem}
				candidates = append(candidates, iconFindingCandidate{
					key:       key,
					finding:   ble.BindingFinding{NodeID: id, Property: "icon", Kind: ble.FindingUnknownIcon, Value: name, Problem: problem},
					inherited: unchangedInstanceIcon(e),
				})
				if e.Ref == nil {
					documentKeys[key] = true
				}
			}
		}
		for _, child := range e.Children {
			walk(child)
		}
	}
	for _, root := range laid.Roots {
		walk(root)
	}
	var findings []ble.BindingFinding
	inheritedSeen := map[iconFindingKey]bool{}
	for _, candidate := range candidates {
		if !candidate.inherited {
			findings = append(findings, candidate.finding)
			continue
		}
		if documentKeys[candidate.key] || inheritedSeen[candidate.key] {
			continue
		}
		inheritedSeen[candidate.key] = true
		findings = append(findings, candidate.finding)
	}
	return findings
}
