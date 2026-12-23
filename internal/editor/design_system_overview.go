package editor

// design_system_overview.go is the catalogue's Overview: how much each section
// holds, and the system's guidance, read as Markdown and edited in place.

import (
	"blueline/internal/ble"
	"blueline/internal/textfmt"
	"strconv"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/markdown"
)

func (a *editorApp) catalogueOverview() {
	if a.catalogue.editingGuidance {
		a.guidanceEditor()
		return
	}
	a.catalogueHeading(sectionOverview, "Guidance for people and the agent. It is saved with this library.", func() {
		components.Button("Edit guidance", components.ButtonSecondary).Style(s.Height(28)).OnClick(func() {
			a.catalogue.editingGuidance = true
			a.catalogue.guidance = a.cv.Doc.DesignSystem().Overview
		})
	})
	a.overviewCounts()
	overview := func() string { return a.cv.Doc.DesignSystem().Overview }
	ui.Show(live(func() bool { return overview() != "" }), func() {
		markdown.View(live(overview), &markdown.Options{Theme: &markdown.Theme{FontSize: 13}}).Style(s.Width(s.Fill), s.MaxWidth(712))
	}, func() {
		components.Text("No guidance yet.").Style(s.TextColor(appPalette().muted))
	})
}

// overviewCounts are how many of each thing the system holds, each opening its
// section.
func (a *editorApp) overviewCounts() {
	p := appPalette()
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true)).Children(func() {
		for _, card := range []struct {
			section, one, many string
			icon               func() *ui.SVG
			count              func() int
		}{
			{sectionColours, "colour", "colours", lucide.Palette, func() int { return len(a.tokenNames(true)) }},
			{sectionTypography, "text style", "text styles", lucide.Type, func() int { return len(a.textStyleNames()) }},
			{sectionSpacing, "number", "numbers", lucide.Ruler, a.numberCount},
			{sectionComponents, "component", "components", lucide.Component, func() int { return len(a.componentIDs()) }},
		} {
			button := components.Button("", components.ButtonGhost).Key(card.section).Label("Open "+card.section).Style(s.Grow(1), s.Basis(160), s.Height(44), s.Padding(0, 12), s.Radius(8), s.BorderWidth(1), s.BorderColor(p.border))
			button.OnClick(func() { a.showSection(card.section) })
			button.Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					navIcon(card.icon(), 14)
					ui.Text(live(func() string { return strconv.Itoa(card.count()) })).Style(s.FontSize(13), s.FontWeight(500))
					ui.Text(live(func() string { return textfmt.Plural(card.count(), card.one, card.many) })).Style(s.FontSize(13), s.TextColor(p.muted), s.Grow(1), s.SingleLine(true))
					navIcon(lucide.ArrowRight(), 14)
				})
			})
		}
	})
}

// numberCount is how many number tokens the system has, of those the spacing
// section lists.
func (a *editorApp) numberCount() int {
	count := 0
	for _, name := range a.tokenNames(false) {
		if a.cv.Doc.Variables[name].Type == "number" {
			count++
		}
	}
	return count
}

// guidanceEditor edits the guidance's Markdown; nothing is written until it is
// saved.
func (a *editorApp) guidanceEditor() {
	p := appPalette()
	cancel := func() { a.catalogue.editingGuidance = false }
	save := func() {
		text := a.catalogue.guidance
		if err := a.catalogueEdit("Edit brand guidance", "", func(d *ble.Document) error { d.DesignSystem().Overview = text; return nil }); err != nil {
			return
		}
		a.catalogue.editingGuidance = false
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
		components.Text("Guidance").Style(s.FontSize(18), s.FontWeight(s.Bold), s.Grow(1))
		components.Text("Markdown").Style(s.FontSize(12), s.TextColor(p.tertiary))
		components.Button("Cancel", components.ButtonGhost).Style(s.Height(28)).OnClick(cancel)
		components.Button("Save", components.ButtonPrimary).Style(s.Height(28)).OnClick(save)
	})
	field := components.TextBox(bound(func() string { return a.catalogue.guidance }, func(v string) { a.catalogue.guidance = v }), components.TextBoxOptions{Multiline: true}).Label("Brand guidance")
	field.AutoFocus().Style(s.Width(s.Fill), s.Height(360), s.Font(monoFont), s.FontSize(12), s.Background(p.raised))
	field.OnShortcut(ui.Cmd, ui.KeyS, act(save))
	field.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key != ui.KeyEscape {
			return false
		}
		cancel()
		return true
	})
	components.Text(cmdKey(ui.KeyS).String()+" saves · Esc cancels").Style(s.FontSize(12), s.TextColor(p.tertiary))
}
