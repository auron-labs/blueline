package editor

// The model button in the composer and the menu it opens: a MODEL column and,
// when the selected model has reasoning levels, a REASONING column.

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// modelLabel is the text of the model button, "Model · Reasoning", or false
// when the selected agent reports neither models nor reasoning levels.
func (p *agentPanel) modelLabel() (string, bool) {
	model, _ := p.selection()
	efforts := p.options.EffortsFor(model).Choices
	if len(p.options.Models) == 0 && len(efforts) == 0 {
		return "", false
	}
	var parts []string
	if name := choiceName(p.options.Models, model); name != "" {
		parts = append(parts, name)
	}
	if len(efforts) > 0 {
		effort := "Default"
		if chosen := p.chosenEffort(model); chosen != "" {
			effort = choiceName(efforts, chosen)
		}
		parts = append(parts, effort)
	}
	return strings.Join(parts, " · "), true
}

// modelChip is the composer's model button; it is invalid when there is
// nothing to choose.
func (a *editorApp) modelChip(c *ui.Context, colors chromePalette) ui.Element {
	p := a.panel()
	label, ok := p.modelLabel()
	if !ok {
		p.modelOpen = false
		return ui.Element{}
	}
	chip := components.Button(c.Key("agent-model"), "", components.ButtonGhost).Label("Model").Height(28).Padding(4, 8).Disabled(p.running)
	if p.modelOpen {
		chip.Background(colors.selected)
	}
	chevron := lucide.ChevronDown()
	if p.modelOpen {
		chevron = lucide.ChevronUp()
	}
	chip.Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			components.Icon(c, lucide.Sparkles()).Size(14, 14).TextColor(colors.muted)
			components.Text(c, label).FontSize(12).SingleLine()
			components.Icon(c, chevron).Size(12, 12).TextColor(colors.muted)
		})
	})
	chip.OnClick(func() { p.modelOpen = !p.modelOpen })
	return chip
}

// modelMenu opens upward from the model button, right-aligned to the
// composer. Choosing a model keeps it open for a reasoning level; choosing a
// level closes it.
func (a *editorApp) modelMenu(c *ui.Context, colors chromePalette, chip, composer ui.Element) {
	p := a.panel()
	model, _ := p.selection()
	efforts := p.options.EffortsFor(model).Choices
	ui.PopoverBase(c, chip, &p.modelOpen, func(panel ui.Element) {
		panel.AttachTo(composer, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(4, 0, 0, 0)
		panel.Row().AlignItems(ui.Stretch).Radius(10).Border(1, colors.border).Background(colors.panel).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .4)).Clip()
		panel.Children(func() {
			if len(p.options.Models) > 0 {
				width := float32(200)
				if len(efforts) > 0 {
					width = 160
				}
				a.menuColumn(c, colors, "MODEL", width, func(row func(name string, selected bool, pick func())) {
					for _, m := range p.options.Models {
						row(m.Name, m.ID == model, func() { p.update(func(choice *agentChoice) { choice.Model = m.ID }) })
					}
				})
			}
			if len(p.options.Models) > 0 && len(efforts) > 0 {
				ui.Column(c).Width(1).Background(colors.border)
			}
			if len(efforts) > 0 {
				chosen := p.chosenEffort(model)
				a.menuColumn(c, colors, "REASONING", 143, func(row func(name string, selected bool, pick func())) {
					row("Default", chosen == "", func() {
						p.update(func(choice *agentChoice) { choice.Effort = "" })
						p.modelOpen = false
					})
					for _, e := range efforts {
						row(e.Name, e.ID == chosen, func() {
							p.update(func(choice *agentChoice) { choice.Effort = e.ID })
							p.modelOpen = false
						})
					}
				})
			}
		})
	})
}

// menuColumn is one titled list of choices in the model menu; the row
// callback adds a choice, marking the selected one.
func (a *editorApp) menuColumn(c *ui.Context, colors chromePalette, title string, width float32, rows func(row func(name string, selected bool, pick func()))) {
	ui.Column(c.Key(title)).Width(width).Padding(4).Gap(2).Children(func() {
		components.Text(c, title).FontSize(12).TextColor(colors.muted).Padding(4, 8)
		rows(func(name string, selected bool, pick func()) {
			row := components.Button(c.Key(name), "", components.ButtonGhost).Label(name).FillWidth().Height(28).Padding(0, 8).TextAlign(ui.Start)
			if selected {
				row.Background(colors.subtle)
			}
			row.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					components.Text(c, name).FontSize(14).Grow(1).MinWidth(0).SingleLine()
					if selected {
						components.Icon(c, lucide.Check()).Size(14, 14).TextColor(colors.accent)
					}
				})
			})
			row.OnClick(pick)
		})
	})
}
