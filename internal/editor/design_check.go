package editor

// design_check.go is the inspector's Design tab: the design's errors and
// warnings, with a fix for the values that should be bindings.

import (
	"blueline/internal/ble"
	"fmt"
	"slices"
	"strconv"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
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
	case ble.FindingGeneratedID, ble.FindingLowContrast, ble.FindingScriptError, ble.FindingOverlap, ble.FindingComponentCandidate:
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

// findingIsError says whether a finding is a break the design cannot be used
// with, as opposed to something to tidy.
func findingIsError(f ble.BindingFinding) bool {
	switch f.Kind {
	case ble.FindingMissingToken, ble.FindingUnresolvedToken, ble.FindingDetachedInstance, ble.FindingUnknownIcon, ble.FindingScriptError:
		return true
	}
	return false
}

// findingCounts is how many findings are errors and how many are warnings.
func findingCounts(findings []ble.BindingFinding) (errors, warnings int) {
	for _, f := range findings {
		if findingIsError(f) {
			errors++
		} else {
			warnings++
		}
	}
	return errors, warnings
}

// designPanel lists the design's findings, errors first.
func (a *editorApp) designPanel(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	// The session's list is shared, so sort a copy.
	findings := slices.Clone(s.CheckFindings())
	slices.SortStableFunc(findings, func(x, y ble.BindingFinding) int {
		switch ex, ey := findingIsError(x), findingIsError(y); {
		case ex && !ey:
			return -1
		case ey && !ex:
			return 1
		}
		return 0
	})
	errs, warns := findingCounts(findings)
	ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
		for _, count := range []struct {
			n      int
			label  string
			colour ui.Color
		}{{errs, "errors", p.danger}, {warns, "warnings", p.warning}} {
			ui.Row(c.Key("count-" + count.label)).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(count.colour)
				components.Text(c, strconv.Itoa(count.n)).FontSize(13).FontWeight(500)
				components.Text(c, count.label).FontSize(13).TextColor(p.muted)
			})
		}
	})
	if len(findings) == 0 {
		components.Text(c, "Nothing to fix.").FontSize(13).TextColor(p.muted)
		return
	}
	if len(findings) > 1 || connectable(findings) > 0 {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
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
	}
	seen := map[string]int{}
	kind := func(f ble.BindingFinding) string {
		if findingIsError(f) {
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
		icon, tint := lucide.TriangleAlert, p.warning
		if findingIsError(f) {
			icon, tint = lucide.CircleAlert, p.danger
		}
		if heading := kind(f); heading != last {
			last = heading
			components.Text(c, heading).FontSize(12).TextColor(p.muted).Margin(8, 0, 0)
		}
		ui.Row(c.Key("check-"+key)).FillWidth().Gap(8).AlignItems(ui.Start).Padding(4, 0).Children(func() {
			components.Icon(c, icon()).Size(16, 16).Shrink(0).TextColor(tint)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				components.Text(c, findingDetail(f)).FontSize(13).Wrap()
				name := components.Button(c.Key("check-select-"+key), "", components.ButtonGhost).Label("Select " + node.Label()).FillWidth().Padding(0).Height(18).Justify(ui.Start)
				name.Children(func() {
					components.Text(c, node.Label()).FontSize(12).TextColor(p.muted).SingleLine()
				})
				if name.Clicked() {
					s.selectNode(f.NodeID)
				}
			})
			if len(f.SuggestedTokens) == 0 {
				return
			}
			bind := components.Button(c.Key("check-bind-"+key), "Bind to token", components.ButtonSecondary).Label("Bind "+node.Label()+" "+ble.PropertyLabel(f.Property)+" to token").Padding(0, 8).Height(24).Shrink(0)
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
	}
}
