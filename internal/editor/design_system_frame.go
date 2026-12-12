package editor

// design_system_frame.go is what surrounds the catalogue's sections: the
// header's view switch and token actions, the section tabs, the search and its
// results, and the panels beside them.

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// chosenTabLook is a view segment or section tab: quiet until chosen.
func chosenTabLook(height, radius float32) s.Attr {
	p := appPalette()
	return s.Of(s.Direction(s.Horizontal), s.NoShrink(true), s.Height(height), s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.Radius(radius),
		s.FontSize(13), s.TextColor(p.muted), s.Checked(s.Background(p.raised), s.TextColor(p.text), s.FontWeight(500)))
}

// systemViewSwitch chooses between a design system's catalogue and its canvas.
func (a *editorApp) systemViewSwitch() {
	p := appPalette()
	segments := ui.SegmentedBase(bound(func() int { return a.catalogue.view }, func(v int) { a.catalogue.view = v }))
	segments.Group.Label("Design system view").Style(s.NoShrink(true), s.Height(30), s.Padding(2), s.Gap(2), s.Align(s.Center), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.border))
	segments.Group.Children(func() {
		for _, name := range []string{"Catalogue", "Canvas"} {
			segments.Segment().Label(name).Style(chosenTabLook(24, 4)).Children(func() { ui.Text(name) })
		}
	})
}

// tokenActions import and export a design system's tokens in the catalogue's
// header. The canvas has both in its menus.
func (a *editorApp) tokenActions() {
	p := appPalette()
	for _, action := range []struct {
		name string
		icon func() *ui.SVG
		run  func()
	}{{"Import tokens", lucide.FileDown, a.chooseTokenImport}, {"Export tokens", lucide.FileUp, a.beginTokenExport}} {
		components.Button("", components.ButtonGhost).Label(action.name).Style(s.Height(28), s.Padding(0, 8), s.Radius(6)).OnClick(action.run).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				components.Icon(action.icon()).Style(s.Width(14), s.Height(14), s.TextColor(p.tertiary))
				components.Text(action.name).Style(s.FontSize(13), s.TextColor(p.muted), s.NoWrap(true))
			})
		})
	}
}

// catalogueBody is what the catalogue's scrolled content is built for; a
// change of it starts at the top again.
type catalogueBody struct {
	section   string
	searching bool
}

func (a *editorApp) designSystemView() {
	if !a.catalogue.initialized {
		if a.catalogue.newType == "" {
			a.catalogue.newType = "number"
		}
		if a.catalogue.newStyle == "" {
			a.catalogue.newStyle = "body"
		}
		if a.catalogue.surface == "" {
			a.catalogue.surface = "Auto"
		}
		a.catalogue.initialized = true
	}
	if a.catalogue.section == "" {
		a.catalogue.section = "Overview"
	}
	ui.Show(live(func() bool { return a.catalogue.agentOpen }), a.catalogueAgent)
	ui.Column().Key("catalogue-main").Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
		a.catalogueBar()
		a.findShortcut()
		body := live(func() catalogueBody { return catalogueBody{a.catalogue.section, a.searching()} })
		ui.DynamicOn(body, func(catalogueBody) {
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.Padding(24), s.Gap(24)).Children(func() {
				ui.DynamicOn(live(a.catalogueLayout), func(string) { a.catalogueContent() })
			})
		})
		// A question still to answer stays in view while the inspector is hidden.
		ui.Show(live(func() bool { return !a.cv.showInspector && a.catalogue.prompt != nil }), func() {
			ui.DynamicOn(live(func() *consumerPrompt { return a.catalogue.prompt }), func(*consumerPrompt) {
				ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, 24, 16)).Children(a.consumerPromptView)
			})
		})
		a.statusNotice()
	})
	ui.Show(live(func() bool { return a.cv.showInspector }), a.catalogueInspector)
}

// catalogueAgent is the agent panel left of the catalogue.
func (a *editorApp) catalogueAgent() {
	p := appPalette()
	ui.Column().Key("catalogue-agent").Style(s.Width(live(func() float32 { return sidebarSize.width(appPrefs.SidebarWidth) })), s.MinWidth(sidebarSize.min), s.Height(s.Fill), s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.border)).Children(func() {
		resizeHandle("catalogue-agent-resize", "Resize agent panel", sidebarSize, &appPrefs.SidebarWidth, true, nil)
		a.agentView()
	})
}

// catalogueBar is the row of section tabs over the catalogue, with its search.
// Where narrow, the search and then the tabs wrap, so every tab stays in view.
func (a *editorApp) catalogueBar() {
	p := appPalette()
	ui.Row().Key("catalogue-bar").Style(s.Width(s.Fill), s.MinHeight(44), s.NoShrink(true), s.Padding(7, 24), s.Gap(12), s.Align(s.Center), s.Wrap(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.border)).Children(func() {
		a.catalogueTabs()
		ui.Row().Style(s.Grow(1), s.Basis(160), s.Justify(s.End)).Children(a.catalogueSearch)
	})
}

// showSection shows a section of the catalogue, ending any search.
func (a *editorApp) showSection(section string) {
	if section != a.catalogue.section || a.catalogue.query == "" {
		a.catalogue.selected = catalogueSelection{}
	}
	a.catalogue.naming = nil
	a.catalogue.section, a.catalogue.query = section, ""
}

// catalogueTabs are the sections, each with how much of it the search finds.
func (a *editorApp) catalogueTabs() {
	p := appPalette()
	ui.DynamicOn(live(func() string { return strings.Join(a.catalogueSectionNames(), ",") }), func(string) {
		names := a.catalogueSectionNames()
		tabs := ui.TabsBase(bound(func() int { return slices.Index(names, a.catalogue.section) }, func(i int) { a.showSection(names[i]) }))
		tabs.List.Label("Sections").Style(s.Gap(2), s.Wrap(true), s.MinWidth(0))
		tabs.List.Children(func() {
			for _, name := range names {
				tab := tabs.Tab().Label(name).Style(chosenTabLook(28, 6))
				// The tab's own click does nothing on the chosen tab, which
				// during a search has to leave the results.
				tab.OnClick(func() { a.showSection(name) })
				tab.Children(func() {
					ui.Text(name)
					if name != "Overview" {
						ui.Text(live(func() string { return strconv.Itoa(len(a.catalogueMatches(name))) })).Style(s.FontSize(12), s.FontWeight(400), s.TextColor(p.tertiary))
					}
				})
			}
		})
	})
}

// catalogueSearch is the field that filters every section. The find command
// focuses it.
func (a *editorApp) catalogueSearch() {
	p := appPalette()
	ui.Row().Style(s.Width(280), s.MinWidth(160), s.Height(28), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.Radius(6), s.Background(p.raised), s.BorderWidth(1), s.BorderColor(p.raised), s.FocusWithin(s.BorderColor(p.accent))).Children(func() {
		navIcon(lucide.Search(), 14)
		query := bound(func() string { return a.catalogue.query }, func(v string) { a.catalogue.query = v })
		field := ui.TextInputBase(query).Placeholder("Search names, groups, notes")
		field.Style(s.FontSize(13), s.Grow(1), s.MinWidth(0)).Label("Search design system").FocusRing(false)
		field.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key != ui.KeyEscape || a.catalogue.query == "" {
				return false
			}
			query.Set("")
			return true
		})
		ui.Watch(live(func() bool { return a.catalogue.focusSearch }), func(focus, _ bool) {
			if focus {
				a.catalogue.focusSearch = false
				field.Focus()
				field.SetTextSelection(0, math.MaxInt)
			}
		})
		ui.Text(live(func() string { return commandByID("find").shortcuts()[0].String() })).Style(s.FontSize(12), s.TextColor(p.tertiary), s.NoShrink(true))
	})
}

func (a *editorApp) searching() bool { return strings.TrimSpace(a.catalogue.query) != "" }

// catalogueMatch is one thing in a section: its name and usage note.
type catalogueMatch struct{ name, note string }

// catalogueMatches are what a section holds that the search finds, which is
// all of it while nothing is searched for.
func (a *editorApp) catalogueMatches(section string) []catalogueMatch {
	system := a.cv.Doc.DesignSystem()
	var out []catalogueMatch
	switch section {
	case "Overview":
		if a.matches(system.Title, system.Overview, section) {
			out = append(out, catalogueMatch{system.Title, a.matchingLine(system.Overview)})
		}
	case "Colours", "Spacing and shape":
		for _, name := range a.tokenNames(section == "Colours") {
			out = append(out, catalogueMatch{name, system.Tokens[name].Description})
		}
	case "Typography":
		for _, name := range a.textStyleNames() {
			out = append(out, catalogueMatch{name, system.TextStyles[name].Description})
		}
	case "Components":
		for _, id := range a.componentIDs() {
			out = append(out, catalogueMatch{id, system.Components[id].Description})
		}
	case "Contract":
		for _, token := range a.contractTokens() {
			out = append(out, catalogueMatch{token.Name, token.Description})
		}
	}
	return out
}

// matchingLine is the first line of text the search finds, "" for none.
func (a *editorApp) matchingLine(text string) string {
	for line := range strings.Lines(text) {
		if a.matches(line) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// catalogueResults lists what the search finds, under its section. Choosing a
// result shows its section.
func (a *editorApp) catalogueResults() {
	p := appPalette()
	names := a.catalogueSectionNames()
	found := make([][]catalogueMatch, len(names))
	total := 0
	for i, section := range names {
		found[i] = a.catalogueMatches(section)
		total += len(found[i])
	}
	if total == 0 {
		ui.Column().Style(s.Width(s.Fill), s.Padding(32, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
			components.Icon(lucide.SearchX()).Style(s.Width(16), s.Height(16), s.TextColor(p.tertiary))
			components.Text("No matches for “" + a.catalogue.query + "”")
			components.Button("Clear search", components.ButtonGhost).Style(s.TextColor(p.accentText)).OnClick(func() { a.catalogue.query = "" })
		})
		return
	}
	count := fmt.Sprintf("%d matches", total)
	if total == 1 {
		count = "1 match"
	}
	components.Text(count).Style(s.Width(s.Fill), s.TextAlign(s.End), s.FontSize(12), s.TextColor(p.muted))
	for i, section := range names {
		if len(found[i]) == 0 {
			continue
		}
		ui.Column().Key("results-"+section).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Padding(0, 8, 4)).Children(func() {
				components.Text(section).Style(s.FontSize(12), s.TextColor(p.muted))
				components.Text(strconv.Itoa(len(found[i]))).Style(s.FontSize(12), s.TextColor(p.tertiary))
			})
			for _, match := range found[i] {
				a.catalogueResult(section, match)
			}
		})
	}
}

func (a *editorApp) catalogueResult(section string, match catalogueMatch) {
	row := components.Button("", components.ButtonGhost).Key(match.name).Label("Show "+match.name).Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.Radius(6))
	row.OnClick(func() {
		a.showSection(section)
		switch section {
		case "Colours", "Spacing and shape":
			a.selectItem(kindToken, match.name)
		case "Typography":
			a.selectItem(kindTextStyle, match.name)
		case "Components":
			a.selectItem(kindComponent, match.name)
		}
	})
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
			components.Text(match.name).Style(s.Font(monoFont), s.FontSize(13), s.SingleLine(true), s.NoShrink(true))
			components.Text(match.note).Style(s.Grow(1), s.MinWidth(0), s.TextAlign(s.End), s.FontSize(12), s.TextColor(appPalette().muted), s.SingleLine(true))
		})
	})
}
