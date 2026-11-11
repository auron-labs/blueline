package editor

// design_check.go shows the values that should be bindings in the inspector,
// with a fix.

import (
	"fmt"
	"maquette/internal/mqt"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

// scopedFindings keeps the findings inside the selected layers, or all of them
// when nothing is selected.
func (s *canvas) scopedFindings() []mqt.BindingFinding {
	findings := s.CheckFindings()
	selected := s.SelectionNodes()
	if len(selected) == 0 {
		return findings
	}
	inScope := map[string]bool{}
	for _, e := range selected {
		if n := s.DocNode(e); n != nil {
			n.Each(func(c *mqt.Node) bool { inScope[c.ID] = true; return true })
		}
	}
	var scoped []mqt.BindingFinding
	for _, f := range findings {
		if inScope[f.NodeID] {
			scoped = append(scoped, f)
		}
	}
	return scoped
}

func (s *canvas) selectNode(nodeID string) {
	for path, e := range s.layout().Paths() {
		if e.Node.ID == nodeID && s.DocNode(e) != nil {
			s.Sel = []string{path}
			return
		}
	}
}

func (s *canvas) bindFinding(f mqt.BindingFinding, token string) error {
	if err := s.WS.BindToken(f.NodeID, f.Property, token); err != nil {
		return err
	}
	return nil
}

func findingDetail(f mqt.BindingFinding) string {
	switch f.Kind {
	case mqt.FindingLiteral:
		return fmt.Sprintf("%s %v matches %s", mqt.PropertyLabel(f.Property), f.Value, f.SuggestedTokens[0])
	case mqt.FindingMissingToken:
		return fmt.Sprintf("%s uses %v, which the design system doesn't have", mqt.PropertyLabel(f.Property), f.Value)
	case mqt.FindingUnknownIcon:
		return "Icon can't be drawn: " + f.Problem
	}
	return "Copy of " + f.Component + " that is no longer linked to it"
}

func (a *editorApp) checksSection(c *ui.Context) {
	s := a.cv
	findings := s.scopedFindings()
	if len(findings) == 0 {
		return
	}
	p := appPalette(c)
	components.Text(c, fmt.Sprintf("DESIGN CHECK · %d", len(findings))).FontSize(11).LetterSpacing(.8).TextColor(p.muted)
	for _, f := range findings {
		key := f.NodeID + "-" + f.Property + "-" + f.Kind
		ui.Column(c.Key("check-" + key)).FillWidth().Gap(3).Children(func() {
			node := s.Doc.FindLocal(f.NodeID)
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
				bind := components.Button(c.Key("check-bind-"+key), "Bind to token", components.ButtonSecondary).Label("Bind "+node.Label()+" "+mqt.PropertyLabel(f.Property)+" to token").Padding(0, 8).Height(24)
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
