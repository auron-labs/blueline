package editor

// The model button in the composer and the menu it opens: a searchable list of
// models, grouped by provider with the pinned ones on top, and, when the
// highlighted model has reasoning levels, a Reasoning column.

import (
	"blueline/internal/agent"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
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
		if p.loadingOptions {
			ui.Row(c.Key("agent-model-loading")).Gap(6).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				components.Text(c, "Loading models…").Font(monoFont).FontSize(12).FontWeight(500).TextColor(colors.faint).SingleLine()
				components.Icon(c, lucide.LoaderCircle()).Size(12, 12).TextColor(colors.muted)
			})
		}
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
	chip.OnClick(func() {
		p.modelOpen, p.modelFocus, p.modelColumn = !p.modelOpen, true, 0
		p.modelQuery, p.modelShownQuery, p.modelCursor, p.modelHover = "", "", -1, ""
	})
	return chip
}

// modelSection is one titled run of models in the menu: the pinned ones or a
// provider's group. count is the whole group, not just its matches. A model
// the agent does not group sits in a section with no title.
type modelSection struct {
	title  string
	count  int
	models []agent.Choice
}

// modelSections lists what the menu shows for query: every model, pinned ones
// first, or only the models whose name or group contains the query.
func (p *agentPanel) modelSections(query string) []modelSection {
	query = strings.ToLower(strings.TrimSpace(query))
	var sections []modelSection
	if query == "" {
		var pinned []agent.Choice
		for _, id := range appPrefs.PinnedModels[p.provider] {
			if i := slices.IndexFunc(p.options.Models, func(m agent.Choice) bool { return m.ID == id }); i >= 0 {
				pinned = append(pinned, p.options.Models[i])
			}
		}
		if len(pinned) > 0 {
			sections = append(sections, modelSection{"Pinned", len(pinned), pinned})
		}
	}
	var order []string
	totals := map[string]int{}
	shown := map[string][]agent.Choice{}
	for _, m := range p.options.Models {
		if _, ok := totals[m.Group]; !ok {
			order = append(order, m.Group)
		}
		totals[m.Group]++
		if query == "" || strings.Contains(strings.ToLower(m.Name+" "+m.Group), query) {
			shown[m.Group] = append(shown[m.Group], m)
		}
	}
	for _, group := range order {
		if len(shown[group]) > 0 {
			sections = append(sections, modelSection{group, totals[group], shown[group]})
		}
	}
	return sections
}

func (p *agentPanel) togglePin(id string) {
	pins := appPrefs.PinnedModels[p.provider]
	if slices.Contains(pins, id) {
		pins = slices.DeleteFunc(slices.Clone(pins), func(pinned string) bool { return pinned == id })
	} else {
		pins = append(slices.Clone(pins), id)
	}
	if appPrefs.PinnedModels == nil {
		appPrefs.PinnedModels = map[string][]string{}
	}
	appPrefs.PinnedModels[p.provider] = pins
	appPrefs.save()
}

// modelMenu opens upward from the composer, left-aligned with it. Typing
// filters the models, Up and Down move the highlight, and Enter picks the
// highlighted model. Choosing a model keeps the menu open for a reasoning
// level of the highlighted model; choosing a level closes it. Right and Left
// move between the two columns while the search is empty.
func (a *editorApp) modelMenu(c *ui.Context, chip, composer ui.Element) {
	p := a.panel()
	colors := appPalette(c)
	model, _ := p.selection()
	if p.modelQuery != p.modelShownQuery {
		p.modelShownQuery, p.modelCursor = p.modelQuery, 0
	}
	sections := p.modelSections(p.modelQuery)
	var rows []agent.Choice
	for _, section := range sections {
		rows = append(rows, section.models...)
	}
	if p.modelCursor < 0 {
		p.modelCursor = max(slices.IndexFunc(rows, func(m agent.Choice) bool { return m.ID == model }), 0)
	}
	p.modelCursor = min(p.modelCursor, len(rows)-1)
	highlighted := model
	if p.modelCursor >= 0 {
		highlighted = rows[p.modelCursor].ID
	}
	efforts := p.options.EffortsFor(highlighted).Choices
	// The menu opens upward, so its height must not follow the highlighted
	// model's number of levels, or the rows would move under the pointer.
	tallest := 0
	for _, m := range p.options.Models {
		tallest = max(tallest, len(p.options.EffortsFor(m.ID).Choices))
	}
	pick := func(m agent.Choice, toLevels bool) {
		p.update(func(choice *agentChoice) { choice.Model = m.ID })
		levels := len(p.options.EffortsFor(m.ID).Choices) > 0
		p.modelOpen = levels
		if levels && toLevels {
			p.modelColumn, p.modelFocus = 1, true
		}
	}
	ui.PopoverBase(c, chip, &p.modelOpen, func(panel ui.Element) {
		panel.AttachTo(composer, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, 4, 0)
		panel.Row().AlignItems(ui.Stretch).Radius(10).Border(1, colors.border).Background(colors.panel).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .4)).Clip()
		panel.OnShortcut(0, ui.KeyLeft, func() {
			if p.modelColumn == 1 {
				p.modelColumn, p.modelFocus = 0, true
			}
		})
		panel.OnShortcut(0, ui.KeyRight, func() {
			if p.modelColumn == 0 && p.modelQuery == "" && len(efforts) > 0 {
				p.modelColumn, p.modelFocus = 1, true
			}
		})
		panel.Children(func() {
			ui.Column(c.Key("models")).Width(200).MinHeight(float32(40 + 30*(tallest+1))).Padding(4).Gap(2).Children(func() {
				search := components.TextBox(c.Key("model-search"), &p.modelQuery, components.TextBoxOptions{LeadingIcon: lucide.Search()})
				search.Background(colors.raised).Border(1, colors.strong).Height(28).FontSize(14).Placeholder("Search models").Label("Search models").
					OnTextKey(func(k ui.TextKey) bool {
						switch k.Key { //nolint:exhaustive // only the navigation keys are handled here
						case ui.KeyDown:
							p.modelCursor, p.modelReveal = min(p.modelCursor+1, len(rows)-1), true
						case ui.KeyUp:
							p.modelCursor, p.modelReveal = max(p.modelCursor-1, 0), true
						case ui.KeyEnter:
							if p.modelCursor >= 0 {
								pick(rows[p.modelCursor], true)
							}
						case ui.KeyEscape:
							p.modelOpen = false
						default:
							return false
						}
						return true
					})
				if p.modelFocus && p.modelColumn == 0 {
					search.Focus()
				}
				if len(rows) == 0 {
					components.Text(c, "No models match.").FontSize(14).TextColor(colors.muted).Padding(4, 8)
					return
				}
				ui.Scroll(c.Key("model-list")).MaxHeight(380).Gap(2).Children(func() {
					index := 0
					for i, section := range sections {
						if i > 0 {
							ui.Column(c).FillWidth().Height(1).Background(colors.border)
						}
						if section.title != "" {
							ui.Row(c).FillWidth().Padding(2, 8).AlignItems(ui.Center).Children(func() {
								components.Text(c, section.title).FontSize(14).FontWeight(500).TextColor(colors.text).Grow(1).SingleLine()
								components.Text(c, strconv.Itoa(section.count)).FontSize(12).TextColor(colors.tertiary)
							})
						}
						for _, m := range section.models {
							a.modelRow(c, colors, fmt.Sprintf("%s/%d", m.ID, i), m, index, len(efforts) > 0, pick)
							index++
						}
					}
				})
			})
			if len(efforts) > 0 {
				ui.Column(c).Width(1).Background(colors.border)
				chosen := p.chosenEffort(highlighted)
				choose := func(effort string) {
					p.update(func(choice *agentChoice) { choice.Model, choice.Effort = highlighted, effort })
					p.modelOpen = false
				}
				ui.Column(c.Key("reasoning")).Width(143).Padding(4).Gap(2).FocusGroup(ui.Vertical).Children(func() {
					components.Text(c, "Reasoning").FontSize(12).FontWeight(500).TextColor(colors.muted).Padding(4, 8)
					levelRow(c, colors, "Default", chosen == "", p.modelFocus && p.modelColumn == 1, func() { choose("") })
					for _, e := range efforts {
						levelRow(c, colors, e.Name, e.ID == chosen, p.modelFocus && p.modelColumn == 1, func() { choose(e.ID) })
					}
				})
			}
		})
		p.modelFocus, p.modelReveal = false, false
	})
}

// modelRow is one model in the list: the chosen model is filled, the
// highlighted one carries a chevron when its reasoning levels are showing.
// Right-click pins or unpins it.
func (a *editorApp) modelRow(c *ui.Context, colors chromePalette, key string, m agent.Choice, index int, levels bool, pick func(agent.Choice, bool)) {
	p := a.panel()
	model, _ := p.selection()
	row := components.Button(c.Key(key), "", components.ButtonGhost).Label(m.Name).FillWidth().Height(28).Padding(0, 8).TextAlign(ui.Start)
	switch {
	case m.ID == model:
		row.Background(colors.subtle)
	case index == p.modelCursor:
		row.Background(colors.raised)
	}
	if row.Hovered() && p.modelHover != key {
		p.modelHover, p.modelCursor = key, index
	}
	if index == p.modelCursor && p.modelReveal {
		row.ScrollIntoView()
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			components.Text(c, m.Name).FontSize(14).Grow(1).MinWidth(0).SingleLine()
			if levels && index == p.modelCursor {
				components.Icon(c, lucide.ChevronRight()).Size(14, 14).TextColor(colors.accent)
			}
		})
	})
	row.OnClick(func() { pick(m, false) })
	row.ContextMenu(func(menu *ui.Menu) {
		label := "Pin"
		if slices.Contains(appPrefs.PinnedModels[p.provider], m.ID) {
			label = "Unpin"
		}
		if menu.Item(label).Chosen() {
			p.togglePin(m.ID)
		}
	})
}

// levelRow is one reasoning level; the keyboard focus moves to the chosen one
// when the arrows bring it to this column.
func levelRow(c *ui.Context, colors chromePalette, name string, selected, focus bool, pick func()) {
	row := components.Button(c.Key("level-"+name), "", components.ButtonGhost).Label(name).FillWidth().Height(28).Padding(0, 8).TextAlign(ui.Start)
	if selected {
		row.Background(colors.subtle)
		if focus {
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
}
