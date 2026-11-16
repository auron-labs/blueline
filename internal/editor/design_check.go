package editor

// design_check.go shows the values that should be bindings in the inspector,
// with a fix.

import (
	"blueline/internal/ble"
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

// scopedFindings keeps the findings inside the selected layers, or all of them
// when nothing is selected.
func (s *canvas) scopedFindings() []ble.BindingFinding {
	findings := s.CheckFindings()
	selected := s.SelectionNodes()
	if len(selected) == 0 {
		return findings
	}
	inScope := map[string]bool{}
	for _, e := range selected {
		if n := s.DocNode(e); n != nil {
			n.Each(func(c *ble.Node) bool { inScope[c.ID] = true; return true })
		}
	}
	var scoped []ble.BindingFinding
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

func findingDetail(f ble.BindingFinding) string {
	switch f.Kind {
	case ble.FindingLiteral:
		return fmt.Sprintf("%s %v matches %s", ble.PropertyLabel(f.Property), f.Value, f.SuggestedTokens[0])
	case ble.FindingMissingToken:
		return fmt.Sprintf("%s uses %v, which the design system doesn't have", ble.PropertyLabel(f.Property), f.Value)
	case ble.FindingUnknownIcon:
		return "Icon can't be drawn: " + f.Problem
	case ble.FindingGeneratedID, ble.FindingLowContrast, ble.FindingScriptError:
		return f.Problem
	case ble.FindingOverflow:
		return fmt.Sprintf("Content spills past the edge (%v)", f.Value)
	}
	return "Copy of " + f.Component + " that is no longer linked to it"
}

// connectable counts the literal findings that have a token to bind to.
func connectable(findings []ble.BindingFinding) int {
	n := 0
	for _, f := range findings {
		if f.Kind == ble.FindingLiteral && len(f.SuggestedTokens) > 0 {
			n++
		}
	}
	return n
}

func findingNodeIDs(findings []ble.BindingFinding) []string {
	ids := make([]string, 0, len(findings))
	for _, f := range findings {
		ids = append(ids, f.NodeID)
	}
	return ids
}

func (a *editorApp) checksSection(c *ui.Context) {
	s := a.cv
	findings := s.scopedFindings()
	if len(findings) == 0 {
		return
	}
	p := appPalette(c)
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Children(func() {
			components.Text(c, fmt.Sprintf("DESIGN CHECK · %d", len(findings))).FontSize(11).LetterSpacing(.8).TextColor(p.muted)
		})
		if len(findings) > 1 {
			selectAll := components.Button(c.Key("check-select-all"), "Select all", components.ButtonGhost).Padding(0, 8).Height(24)
			if selectAll.Clicked() {
				s.selectNodes(findingNodeIDs(findings))
			}
		}
		if n := connectable(findings); n > 0 {
			connect := components.Button(c.Key("check-connect-all"), fmt.Sprintf("Connect all (%d)", n), components.ButtonSecondary).Padding(0, 8).Height(24)
			if connect.Clicked() {
				_, err := s.WS.ConnectTokens(findingNodeIDs(findings)...)
				a.showError(err)
			}
		}
	})
	seen := map[string]int{}
	for _, f := range findings {
		key := f.NodeID + "-" + f.Property + "-" + f.Kind
		// A frame overlapping several others has one finding per overlap.
		if n := seen[key]; n > 0 {
			seen[key]++
			key += "-" + strconv.Itoa(n)
		} else {
			seen[key] = 1
		}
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
				bind := components.Button(c.Key("check-bind-"+key), "Bind to token", components.ButtonSecondary).Label("Bind "+node.Label()+" "+ble.PropertyLabel(f.Property)+" to token").Padding(0, 8).Height(24)
				if len(f.SuggestedTokens) == 1 {
					bind.OnClick(func() { a.showError(s.WS.BindToken(f.NodeID, f.Property, f.SuggestedTokens[0])) })
					return
				}
				bind.PopoverMenuButton(func(m *ui.Menu) {
					for _, token := range f.SuggestedTokens {
						if m.Item(token).Chosen() {
							a.showError(s.WS.BindToken(f.NodeID, f.Property, token))
						}
					}
				})
			})
			components.Text(c, findingDetail(f)).FontSize(11).TextColor(p.muted).Wrap()
		})
	}
}
