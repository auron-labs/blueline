package editor

// design_check.go reports values that should be bindings (`check_design`) and
// shows them in the inspector with a fix.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/pen"
)

func (h *toolHost) checkDesign(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string `json:"filePath"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("check_design: invalid payload: %w", err)
	}
	if p.FilePath == "" {
		return nil, errors.New("check_design: filePath required")
	}
	s, err := h.pickOrOpen(turn, p.FilePath)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"filePath": p.FilePath, "findings": s.checkFindings()}
	if s.doc.DesignSystemContext() == nil {
		result["message"] = "No design system is attached, so values cannot be matched to tokens or components."
	}
	return result, nil
}

// checkFindings is never nil, so it serializes as a list.
func (s *session) checkFindings() []pen.BindingFinding {
	if !s.derived.findingsSet {
		findings := append([]pen.BindingFinding{}, s.doc.CheckBindings()...)
		s.derived.findings, s.derived.findingsSet = append(findings, s.iconFindings()...), true
	}
	return append([]pen.BindingFinding{}, s.derived.findings...)
}

// similarIcons suggests icons for a name that is not one, trying its first
// word when no icon contains the whole name.
func similarIcons(lib *iconLibrary, name string) []string {
	if similar := searchIcons(lib, name, 3); len(similar) > 0 {
		return similar
	}
	first, _, _ := strings.Cut(canonicalIconName(name), "-")
	return searchIcons(lib, first, 3)
}

// iconFindings reports icon layers that draw as a placeholder.
func (s *session) iconFindings() []pen.BindingFinding {
	var findings []pen.BindingFinding
	for _, root := range s.doc.Children {
		root.Each(func(n *pen.Node) bool {
			if n.Type != "icon" {
				return true
			}
			name, _ := s.doc.EvalStr(n, "icon", nil)
			library, _ := s.doc.EvalStr(n, "library", nil)
			weight, _ := s.doc.EvalNum(n, "weight", nil)
			if _, problem := lookupIcon(library, name, weight); problem != "" {
				if lib, ok := findIconLibrary(library); ok {
					if similar := similarIcons(lib, name); len(similar) > 0 {
						problem += "; similar: " + strings.Join(similar, ", ")
					}
				}
				findings = append(findings, pen.BindingFinding{NodeID: n.ID, Property: "icon", Kind: pen.FindingUnknownIcon, Value: name, Problem: problem})
			}
			return true
		})
	}
	return findings
}

// scopedFindings keeps the findings inside the selected layers, or all of them
// when nothing is selected.
func (s *session) scopedFindings() []pen.BindingFinding {
	findings := s.checkFindings()
	selected := s.selectionNodes()
	if len(selected) == 0 {
		return findings
	}
	inScope := map[string]bool{}
	for _, e := range selected {
		if n := s.docNode(e); n != nil {
			n.Each(func(c *pen.Node) bool { inScope[c.ID] = true; return true })
		}
	}
	var scoped []pen.BindingFinding
	for _, f := range findings {
		if inScope[f.NodeID] {
			scoped = append(scoped, f)
		}
	}
	return scoped
}

// selectNode selects the layer a finding names.
func (s *session) selectNode(nodeID string) {
	for path, e := range s.byPath {
		if e.Node.ID == nodeID && s.docNode(e) != nil {
			s.sel = []string{path}
			return
		}
	}
}

func (s *session) bindFinding(f pen.BindingFinding, token string) error {
	if err := s.ws.BindToken(f.NodeID, f.Property, token); err != nil {
		return err
	}
	s.refresh()
	return nil
}

var checkPropertyLabels = map[string]string{
	"icon": "Icon", "fill": "Fill", "stroke": "Stroke", "gap": "Gap", "padding": "Padding", "cornerRadius": "Corner radius",
	"fontFamily": "Font family", "fontSize": "Font size", "fontWeight": "Font weight",
	"letterSpacing": "Letter spacing", "lineHeight": "Line height",
}

func findingProperty(f pen.BindingFinding) string {
	name, _, _ := strings.Cut(f.Property, "[")
	if label, ok := checkPropertyLabels[name]; ok {
		return label
	}
	return name
}

func findingDetail(f pen.BindingFinding) string {
	switch f.Kind {
	case pen.FindingLiteral:
		return fmt.Sprintf("%s %v matches %s", findingProperty(f), f.Value, f.SuggestedTokens[0])
	case pen.FindingMissingToken:
		return fmt.Sprintf("%s uses %v, which the design system doesn't have", findingProperty(f), f.Value)
	case pen.FindingUnknownIcon:
		return "Icon can't be drawn: " + f.Problem
	}
	return "Copy of " + f.Component + " that is no longer linked to it"
}

// checksSection lists the values that should be bindings, each with a fix.
func (a *editorApp) checksSection(c *ui.Context) {
	s := a.sess
	findings := s.scopedFindings()
	if len(findings) == 0 {
		return
	}
	p := appPalette(c)
	components.Text(c, fmt.Sprintf("DESIGN CHECK · %d", len(findings))).FontSize(11).LetterSpacing(.8).TextColor(p.muted)
	for _, f := range findings {
		key := f.NodeID + "-" + f.Property + "-" + f.Kind
		ui.Column(c.Key("check-" + key)).FillWidth().Gap(3).Children(func() {
			node := s.doc.FindLocal(f.NodeID)
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				name := components.Button(c.Key("check-select-"+key), "", components.ButtonGhost).Label("Select " + node.Label()).Grow(1).MinWidth(0).Padding(0).Height(24)
				name.Children(func() {
					ui.Row(c).FillWidth().Children(func() { components.Text(c, node.Label()).SingleLine() })
				})
				if name.Clicked() {
					s.selectNode(f.NodeID)
				}
				if len(f.SuggestedTokens) == 0 {
					return
				}
				bind := components.Button(c.Key("check-bind-"+key), "Bind to token", components.ButtonSecondary).Label("Bind "+node.Label()+" "+findingProperty(f)+" to token").Padding(0, 8).Height(24)
				if len(f.SuggestedTokens) == 1 {
					bind.OnClick(func() { a.bindingResult(s.bindFinding(f, f.SuggestedTokens[0])) })
					return
				}
				bind.PopoverMenuButton(func(m *ui.Menu) {
					for _, token := range f.SuggestedTokens {
						if m.Item(token).Chosen() {
							a.bindingResult(s.bindFinding(f, token))
						}
					}
				})
			})
			components.Text(c, findingDetail(f)).FontSize(11).TextColor(p.muted).Wrap()
		})
	}
}
