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
func (a *editorApp) modelChip(c *ui.Context, colors agentPalette) ui.Element {
	p := a.panel()
	label, ok := p.modelLabel()
	if !ok {
		p.modelOpen = false
		return ui.Element{}
	}
	chip := components.Button(c.Key("agent-model"), "", components.ButtonGhost).Label("Model").Height(24).Padding(0, 6).Radius(4).MinWidth(0).Disabled(p.running)
	if p.modelOpen {
		chip.Background(colors.raised)
	}
	chevron := lucide.ChevronDown()
	if p.modelOpen {
		chevron = lucide.ChevronUp()
	}
	text := colors.secondary
	if p.running {
		text = colors.faint
	}
	chip.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			components.Text(c, label).Font(monoFont).FontSize(12).FontWeight(500).TextColor(text).SingleLine()
			components.Icon(c, chevron).Size(12, 12).TextColor(colors.muted)
		})
	})
	chip.OnClick(func() { p.modelOpen, p.modelFocus, p.modelColumn = !p.modelOpen, true, 0 })
	return chip
}

// modelMenu opens upward from the model button, right-aligned to the
// composer. Choosing a model keeps it open for a reasoning level; choosing a
// level closes it. Up and Down move within a column, Left and Right between
// them, and Enter chooses.
func (a *editorApp) modelMenu(c *ui.Context, chip, composer ui.Element) {
	p := a.panel()
	colors := appPalette(c)
	model, _ := p.selection()
	efforts := p.options.EffortsFor(model).Choices
	ui.PopoverBase(c, chip, &p.modelOpen, func(panel ui.Element) {
		panel.AttachTo(composer, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 4, 0)
		panel.Row().AlignItems(ui.Stretch).Radius(10).Border(1, colors.border).Background(colors.panel).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .4)).Clip()
		columns := 0
		if len(p.options.Models) > 0 {
			columns++
		}
		if len(efforts) > 0 {
			columns++
		}
		moveColumn := func(to int) {
			if to >= 0 && to < columns {
				p.modelColumn, p.modelFocus = to, true
			}
		}
		panel.OnShortcut(0, ui.KeyLeft, func() { moveColumn(p.modelColumn - 1) })
		panel.OnShortcut(0, ui.KeyRight, func() { moveColumn(p.modelColumn + 1) })
		panel.Children(func() {
			column := 0
			if len(p.options.Models) > 0 {
				width := float32(200)
				if len(efforts) > 0 {
					width = 160
				}
				a.menuColumn(c, colors, "MODEL", width, column, func(row func(name string, selected bool, pick func())) {
					for _, m := range p.options.Models {
						row(m.Name, m.ID == model, func() { p.update(func(choice *agentChoice) { choice.Model = m.ID }) })
					}
				})
				column++
			}
			if len(p.options.Models) > 0 && len(efforts) > 0 {
				ui.Column(c).Width(1).Background(colors.border)
			}
			if len(efforts) > 0 {
				chosen := p.chosenEffort(model)
				a.menuColumn(c, colors, "REASONING", 143, column, func(row func(name string, selected bool, pick func())) {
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
		p.modelFocus = false
	})
}

// menuColumn is one titled list of choices in the model menu; the row
// callback adds a choice, marking the selected one. The keyboard focus moves
// to the selected choice when the menu opens or the arrows bring it to this
// column.
func (a *editorApp) menuColumn(c *ui.Context, colors chromePalette, title string, width float32, index int, rows func(row func(name string, selected bool, pick func()))) {
	p := a.panel()
	ui.Column(c.Key(title)).Width(width).Padding(4).Gap(2).FocusGroup(ui.Vertical).Children(func() {
		components.Text(c, title).FontSize(12).FontWeight(500).TextColor(colors.muted).Padding(4, 8)
		rows(func(name string, selected bool, pick func()) {
			row := components.Button(c.Key(name), "", components.ButtonGhost).Label(name).FillWidth().Height(28).Padding(0, 8).TextAlign(ui.Start)
			if selected {
				row.Background(colors.subtle)
				if p.modelFocus && p.modelColumn == index {
					row.Focus()
				}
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
