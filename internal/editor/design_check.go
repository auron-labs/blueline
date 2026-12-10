package editor

// design_check.go is the inspector's Design tab: the design's errors and
// warnings, with a fix for the values that should be bindings.

import (
	"blueline/internal/ble"
	"fmt"
	"slices"
	"strconv"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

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
	case ble.FindingUnresolvedToken:
		return ble.PropertyLabel(f.Property) + ": " + f.Problem
	case ble.FindingUnknownIcon:
		return "Icon can't be drawn: " + f.Problem
	case ble.FindingGeneratedID, ble.FindingLowContrast, ble.FindingScriptError, ble.FindingOverlap, ble.FindingComponentCandidate, ble.FindingPlaceholderCopy:
		return f.Problem
	case ble.FindingOverflow:
		return fmt.Sprintf("Content spills past the edge (%v)", f.Value)
	}
	if f.Advisory {
		return f.Problem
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

// findingIsError says whether a finding is a break the design cannot be used
// with, as opposed to something to tidy.
func findingIsError(f ble.BindingFinding) bool {
	switch f.Kind {
	case ble.FindingMissingToken, ble.FindingUnresolvedToken, ble.FindingDetachedInstance, ble.FindingUnknownIcon, ble.FindingScriptError:
		return true
	}
	return false
}

// findingCounts is how many findings are errors and how many are warnings;
// suggestions are neither.
func findingCounts(findings []ble.BindingFinding) (errors, warnings int) {
	for _, f := range findings {
		if f.Advisory {
			continue
		}
		if findingIsError(f) {
			errors++
		} else {
			warnings++
		}
	}
	return errors, warnings
}

// designPanel lists the design's findings, errors first.
func (a *editorApp) designPanel() {
	rebuilt(func() {
		s := a.cv
		p := appPalette()
		// The session's list is shared, so sort a copy.
		findings := slices.Clone(s.CheckFindings())
		// Errors, then warnings, then suggestions.
		rank := func(f ble.BindingFinding) int {
			switch {
			case f.Advisory:
				return 2
			case findingIsError(f):
				return 0
			}
			return 1
		}
		slices.SortStableFunc(findings, func(x, y ble.BindingFinding) int { return rank(x) - rank(y) })
		errs, warns := findingCounts(findings)
		ui.Row().Style(style.Width(style.Fill), style.Gap(16), style.Align(style.Center)).Children(func() {
			for _, count := range []struct {
				n      int
				label  string
				colour style.Color
			}{{errs, "errors", p.danger}, {warns, "warnings", p.warning}} {
				ui.Row().Key("count-"+count.label).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(count.colour))
					components.Text(strconv.Itoa(count.n)).Style(style.FontSize(13), style.FontWeight(500))
					components.Text(count.label).Style(style.FontSize(13), style.TextColor(p.muted))
				})
			}
		})
		if len(findings) == 0 {
			components.Text("Nothing to fix.").Style(style.FontSize(13), style.TextColor(p.muted))
			return
		}
		if len(findings) > 1 || connectable(findings) > 0 {
			ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
				if len(findings) > 1 {
					selectAll := components.Button("Select all", components.ButtonGhost).Key("check-select-all").Style(style.Padding(0, 8), style.Height(24))
					selectAll.OnClick(func() {
						s.selectNodes(findingNodeIDs(findings))
					})
				}
				if n := connectable(findings); n > 0 {
					connect := components.Button(fmt.Sprintf("Connect all (%d)", n), components.ButtonSecondary).Key("check-connect-all").Style(style.Padding(0, 8), style.Height(24))
					connect.OnClick(func() {
						_, err := s.WS.ConnectTokens(findingNodeIDs(findings)...)
						a.showError(err)
					})
				}
			})
		}
		seen := map[string]int{}
		kind := func(f ble.BindingFinding) string {
			switch {
			case f.Advisory:
				return "Suggestions"
			case findingIsError(f):
				return "Errors"
			}
			return "Warnings"
		}
		last := ""
		for _, f := range findings {
			key := f.NodeID + "-" + f.Property + "-" + f.Kind
			// A frame overlapping several others has one finding per overlap.
			if n := seen[key]; n > 0 {
				seen[key]++
				key += "-" + strconv.Itoa(n)
			} else {
				seen[key] = 1
			}
			node := s.Doc.FindLocal(f.NodeID)
			icon, tint, text := lucide.TriangleAlert, p.warning, p.text
			switch {
			case f.Advisory:
				icon, tint, text = lucide.Lightbulb, p.tertiary, p.muted
			case findingIsError(f):
				icon, tint = lucide.CircleAlert, p.danger
			}
			if heading := kind(f); heading != last {
				last = heading
				components.Text(heading).Style(style.FontSize(12), style.TextColor(p.muted), style.Margin(8, 0, 0))
			}
			ui.Row().Key("check-"+key).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start), style.Padding(4, 0)).Children(func() {
				components.Icon(icon()).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(tint))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					components.Text(findingDetail(f)).Style(style.FontSize(13), style.TextColor(text))
					name := components.Button("", components.ButtonGhost).Key("check-select-"+key).Label("Select "+node.Label()).Style(style.Width(style.Fill), style.Padding(0), style.Height(18), style.Justify(style.Start))
					name.Children(func() {
						components.Text(node.Label()).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
					})
					name.OnClick(func() {
						s.selectNode(f.NodeID)
					})
				})
				if len(f.SuggestedTokens) == 0 {
					return
				}
				bind := components.Button("Bind to token", components.ButtonSecondary).Key("check-bind-"+key).Label("Bind "+node.Label()+" "+ble.PropertyLabel(f.Property)+" to token").Style(style.Padding(0, 8), style.Height(24), style.NoShrink(true))
				if len(f.SuggestedTokens) == 1 {
					bind.OnClick(func() { a.showError(s.WS.BindToken(f.NodeID, f.Property, f.SuggestedTokens[0])) })
					return
				}
				bind.PopoverMenuButton(func(m *ui.Menu) {
					for _, token := range f.SuggestedTokens {
						m.Item(token).OnClick(act(func() {
							a.showError(s.WS.BindToken(f.NodeID, f.Property, token))
						}))
					}
				})
			})
		}
	})
}
