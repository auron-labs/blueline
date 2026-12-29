package session

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// CheckFindings is never nil, so it serializes as a list.
func (s *Session) CheckFindings() []ble.Finding {
	return append([]ble.Finding{}, s.checkFindings()...)
}

// checkFindings is CheckFindings without the copy, which callers must not
// modify. Only the layers an edit touched are checked again; the rest keep
// their findings.
func (s *Session) checkFindings() []ble.Finding {
	if s.derived.findingsSet {
		return s.derived.findings
	}
	laid := s.Layout()
	layers := make([]*layerChecks, len(laid.Roots))
	overflow := make([]*layerMarks, len(laid.Roots))
	nodes := make([]*ble.Node, len(laid.Roots))
	var unread []int
	var check *ble.BindingCheck
	for i, n := range laid.Layers() {
		c := s.layerCheck(n)
		if !c.bindingsSet {
			if check == nil {
				check = s.Doc.NewBindingCheck()
			}
			c.bindings, c.bindingsSet = check.Layer(n), true
		}
		layers[i], overflow[i], nodes[i] = c, s.marks[laid.Roots[i]], n
		if !c.qualitySet || !overflow[i].overflowSet {
			unread = append(unread, i)
		}
	}
	// Opening a design checks every layer at once. Overflow is checked again
	// only in layers laid out anew.
	parallelFor(len(unread), func(j int) {
		i := unread[j]
		c, m, root := layers[i], overflow[i], laid.Roots[i]
		if !c.qualitySet {
			c.quality, c.qualitySet = append(s.Doc.LayerQuality(nodes[i]), laid.LayerTaste(root)...), true
		}
		if !m.overflowSet {
			m.overflow, m.overflowSet = laid.RootOverflowFindings(root), true
		}
	})
	// Icon findings are deduplicated across layers, so they are never kept
	// per layer.
	icons := s.iconFindings(laid)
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
	clear(s.findings)
	findings := append(slices.Grow(s.findings[:0], size), scripts...)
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
	if s.Doc.Art() != nil {
		findings = slices.DeleteFunc(findings, interfaceOnly)
	}
	s.findings = findings
	s.derived.findings, s.derived.findingsSet = findings, true
	return findings
}

// interfaceOnly reports whether a finding judges an interface, so it says
// nothing about artwork: only what fails to resolve or draw does.
func interfaceOnly(f ble.Finding) bool {
	switch f.Kind {
	case ble.FindingMissingToken, ble.FindingUnresolvedToken, ble.FindingBrokenLink, ble.FindingFontFallback, ble.FindingUnknownIcon, ble.FindingScriptError:
		return false
	}
	return true
}

// linkFindings reports each layer whose link leads to no frame that Present
// shows. It depends on the other layers, so it is never kept per layer.
func (s *Session) linkFindings() []ble.Finding {
	frames := map[string]bool{}
	for _, e := range s.Slides() {
		frames[e.Node.ID] = true
	}
	var findings []ble.Finding
	for _, r := range s.Layout().Roots {
		for _, e := range s.marks[r].links {
			link, _ := e.Node.Link()
			if link.Back || frames[link.To] {
				continue
			}
			f := ble.Finding{NodeID: s.AnchorID(e), Property: "link", Kind: ble.FindingBrokenLink, Value: link.To, Problem: fmt.Sprintf("Links to %q, which is not a top-level frame in this design", link.To)}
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
func FontFallbackFindings(missing []MissingFontUse) []ble.Finding {
	var findings []ble.Finding
	for _, use := range missing {
		for _, id := range use.NodeIDs {
			findings = append(findings, ble.Finding{
				NodeID: id, Property: "fontFamily", Kind: ble.FindingFontFallback, Value: use.Family,
				Problem: use.Family + " is not available, so this text draws in the fallback face; check the spelling or choose a family on Google Fonts",
			})
		}
	}
	return findings
}

// ErrorCount is how many of the design's findings are errors, as isError
// tells; advisory findings never are. It does not copy the findings.
func (s *Session) ErrorCount(isError func(ble.Finding) bool) int {
	return s.CountFindings(func(f ble.Finding) bool { return !f.Advisory && isError(f) })
}

// CountFindings is how many of the design's findings match. It does not copy
// the findings.
func (s *Session) CountFindings(match func(ble.Finding) bool) int {
	n := 0
	for _, f := range s.checkFindings() {
		if match(f) {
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
	finding   ble.Finding
	inherited bool
}

func (s *Session) iconFindings(laid *ble.LaidOut) []ble.Finding {
	var candidates []iconFindingCandidate
	documentKeys := map[iconFindingKey]bool{}
	for _, root := range laid.Roots {
		for _, icon := range s.marks[root].icons {
			_, problem := icons.Lookup(icon.library, icon.name)
			if problem == "" {
				continue
			}
			e := icon.layer
			id := e.Node.ID
			if e.Ref != nil && e.Node.ID != e.Ref.ID {
				id = e.Path()
			}
			source := e.Source
			if source == nil {
				source = e.Node
			}
			key := iconFindingKey{source: source, library: icon.library, name: icon.name, problem: problem}
			candidates = append(candidates, iconFindingCandidate{
				key:       key,
				finding:   ble.Finding{NodeID: id, Property: "icon", Kind: ble.FindingUnknownIcon, Value: icon.name, Problem: problem},
				inherited: unchangedInstanceIcon(e),
			})
			if e.Ref == nil {
				documentKeys[key] = true
			}
		}
	}
	var findings []ble.Finding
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
