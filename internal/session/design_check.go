package session

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"fmt"
	"reflect"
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
	laid := s.Layout()
	layers := make([]*layerChecks, len(laid.Roots))
	var check *ble.BindingCheck
	for i, n := range laid.Layers() {
		c := s.layerCheck(n)
		if !c.bindingsSet {
			if check == nil {
				check = s.Doc.NewBindingCheck()
			}
			c.bindings, c.bindingsSet = check.Layer(n), true
		}
		if !c.qualitySet {
			c.quality, c.qualitySet = append(s.Doc.LayerQuality(n), laid.LayerTaste(laid.Roots[i])...), true
		}
		layers[i] = c
	}
	// Icon findings are deduplicated across layers, so they are never kept
	// per layer.
	icons := s.iconFindings(laid)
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
	links := s.linkFindings()
	runs := s.ScriptRuns()
	scripts := scriptFindings(runs)
	size := len(scripts) + len(icons) + len(overlap) + len(links)
	for _, c := range layers {
		size += len(c.bindings) + len(c.quality)
	}
	for _, m := range overflow {
		size += len(m.overflow)
	}
	// Script errors first, then by kind: bindings, icons, overflow, overlap,
	// links and quality.
	findings := append(make([]ble.BindingFinding, 0, size), scripts...)
	for _, c := range layers {
		findings = append(findings, c.bindings...)
	}
	findings = append(findings, icons...)
	for _, m := range overflow {
		findings = append(findings, m.overflow...)
	}
	findings = append(findings, overlap...)
	findings = append(findings, links...)
	for _, c := range layers {
		findings = append(findings, c.quality...)
	}
	markGenerated(findings[len(scripts):], runs)
	s.derived.findings, s.derived.findingsSet = findings, true
	return findings
}

// linkFindings reports each layer whose link leads to no frame that Present
// shows. It depends on the other layers, so it is never kept per layer.
func (s *Session) linkFindings() []ble.BindingFinding {
	frames := map[string]bool{}
	for _, e := range s.Slides() {
		frames[e.Node.ID] = true
	}
	var findings []ble.BindingFinding
	for _, r := range s.Layout().Roots {
		for _, e := range s.marks[r].links {
			link, _ := e.Node.Link()
			if link.Back || frames[link.To] {
				continue
			}
			f := ble.BindingFinding{NodeID: s.AnchorID(e), Property: "link", Kind: ble.FindingBrokenLink, Value: link.To, Problem: fmt.Sprintf("Links to %q, which is not a top-level frame in this design", link.To)}
			if link.To == "" {
				f.Value, f.Problem = nil, `The link names no frame; write it as {to: "<frame id>"} or {back: true}`
			}
			findings = append(findings, f)
		}
	}
	return findings
}

// FontFallbackFindings reports each layer whose font family is not available,
// so it draws in the fallback face. Load the design's fonts first.
func FontFallbackFindings(missing []MissingFontUse) []ble.BindingFinding {
	var findings []ble.BindingFinding
	for _, use := range missing {
		for _, id := range use.NodeIDs {
			findings = append(findings, ble.BindingFinding{
				NodeID: id, Property: "fontFamily", Kind: ble.FindingFontFallback, Value: use.Family,
				Problem: use.Family + " is not available, so this text draws in the fallback face; check the spelling or choose a family on Google Fonts",
			})
		}
	}
	return findings
}

// ErrorCount is how many of the design's findings are errors, as isError
// tells; advisory findings never are. It does not copy the findings.
func (s *Session) ErrorCount(isError func(ble.BindingFinding) bool) int {
	n := 0
	for _, f := range s.checkFindings() {
		if !f.Advisory && isError(f) {
			n++
		}
	}
	return n
}

func unchangedInstanceIcon(e *ble.Expanded) bool {
	if e.Ref == nil || e.Source == nil || e.Source == e.Node {
		return false
	}
	prefix := ""
	if i := strings.LastIndexByte(e.Ref.RefID(), ':'); i >= 0 {
		prefix = e.Ref.RefID()[:i+1]
	}
	for _, prop := range []string{"icon", "library"} {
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
			if _, problem := icons.Lookup(library, name); problem != "" {
				id := e.Node.ID
				if e.Ref != nil && e.Node.ID != e.Ref.ID {
					id = e.Path()
				}
				source := e.Source
				if source == nil {
					source = e.Node
				}
				key := iconFindingKey{source: source, library: library, name: name, problem: problem}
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
