package editor

// The model button in the composer and the menu it opens: the local agent, then
// a searchable list of its models, grouped by provider with the pinned ones on top, and, when the
// highlighted model has reasoning levels, a Reasoning column.

import (
	"blueline/internal/agent"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// modelLabel is the model and reasoning level chosen, "Model · Reasoning", or
// false when the selected agent reports neither.
func (p *agentPanel) modelLabel(prefs *prefs) (string, bool) {
	model, _ := p.selection(prefs)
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
		if chosen := p.chosenEffort(prefs, model); chosen != "" {
			effort = choiceName(efforts, chosen)
		}
		parts = append(parts, effort)
	}
	return strings.Join(parts, " · "), true
}

// modelStatus is how far the panel is in knowing what can be chosen.
type modelStatus int

const (
	modelsKnown   modelStatus = iota
	agentsSought              // looking for the installed agents
	agentMissing              // there is none
	modelsLoading             // the agent is still reporting its models
	modelsNone                // the agent offers nothing to choose
)

func (p *agentPanel) modelStatus() modelStatus {
	_, chosen := p.selectedProvider()
	switch {
	case p.discovering:
		return agentsSought
	case !chosen:
		return agentMissing
	case p.loadingOptions:
		return modelsLoading
	case len(p.options.Models) == 0 && len(p.options.EffortsFor("").Choices) == 0:
		return modelsNone
	}
	return modelsKnown
}

// modelChipText is what the model button says, and whether that is something in
// progress.
func (p *agentPanel) modelChipText(prefs *prefs) (text string, busy bool) {
	switch p.modelStatus() {
	case agentsSought:
		return "Looking for agents…", true
	case agentMissing:
		return "No agent found", false
	case modelsLoading:
		return "Loading models…", true
	case modelsKnown:
		if label, ok := p.modelLabel(prefs); ok {
			return label, false
		}
	case modelsNone:
	}
	return p.provider, false
}

// modelChip is the composer's button for the agent, model and reasoning level.
func (a *editorApp) modelChip(open *ui.Signal[bool]) {
	p, prefs := a.panel(), a.cv.sh.prefs
	text := live(func() string { text, _ := p.modelChipText(prefs); return text })
	ui.DynamicOn(live(func() bool { _, busy := p.modelChipText(prefs); return busy }), func(busy bool) {
		options := chat.ChipOptions{Caret: true}
		if busy {
			options.Leading = func(float32) { agentSpinner("In progress", 12) }
		}
		chip := chat.Chip(text, options).Key("agent-model").Label("Model").Value(text).Style(s.When(open.Get, s.Background(agentColors.raised))).
			Disabled(live(func() bool { return p.running })).OnClick(func() {
			p.modelOpen, p.modelFocus, p.modelColumn = !p.modelOpen, true, 0
			p.resetModelSearch()
		})
		components.Tooltip(chip, text) // a narrow panel cuts the label short
	})
}

// resetModelSearch empties the menu's search and highlights the chosen model.
func (p *agentPanel) resetModelSearch() {
	p.modelQuery, p.modelShownQuery, p.modelCursor, p.modelHover, p.modelReveal = "", "", -1, "", false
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
func (p *agentPanel) modelSections(prefs *prefs, query string) []modelSection {
	query = strings.ToLower(strings.TrimSpace(query))
	var sections []modelSection
	if query == "" {
		var pinned []agent.Choice
		for _, id := range prefs.PinnedModels[p.provider] {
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
		if query == "" || matchesQuery(m.Name+" "+m.Group, query) {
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

func (p *agentPanel) togglePin(prefs *prefs, id string) {
	pins := prefs.PinnedModels[p.provider]
	if slices.Contains(pins, id) {
		pins = slices.DeleteFunc(slices.Clone(pins), func(pinned string) bool { return pinned == id })
	} else {
		pins = append(slices.Clone(pins), id)
	}
	if prefs.PinnedModels == nil {
		prefs.PinnedModels = map[string][]string{}
	}
	prefs.PinnedModels[p.provider] = pins
	prefs.save()
}

// modelMenuState lays out the menu for the current search: the models it
// lists in order, the highlighted one and the reasoning levels that one
// offers. It settles the highlight first, so call it wherever the menu reads
// the highlight.
func (p *agentPanel) modelMenuState(prefs *prefs) (rows []agent.Choice, highlighted string, efforts []agent.Choice) {
	model, _ := p.selection(prefs)
	if p.modelQuery != p.modelShownQuery {
		p.modelShownQuery, p.modelCursor = p.modelQuery, 0
	}
	for _, section := range p.modelSections(prefs, p.modelQuery) {
		rows = append(rows, section.models...)
	}
	if p.modelCursor < 0 {
		p.modelCursor = max(slices.IndexFunc(rows, func(m agent.Choice) bool { return m.ID == model }), 0)
	}
	p.modelCursor = min(p.modelCursor, len(rows)-1)
	highlighted = model
	if p.modelCursor >= 0 {
		highlighted = rows[p.modelCursor].ID
	}
	return rows, highlighted, p.options.EffortsFor(highlighted).Choices
}

// modelListKey changes with what the model list shows.
type modelListKey struct {
	query, pinned string
	models        int
}

// modelMenu opens upward from the composer, left-aligned with it: the agent,
// then the models it offers.
func (a *editorApp) modelMenu(composer ui.Element, open *ui.Signal[bool]) {
	p, colors := a.panel(), palette
	// Anchored to the composer, a press inside it outside the model button leaves the menu open.
	ui.PopoverBase(composer, open, func(panel ui.Element) {
		observeChanges(panel)
		panel.Style(s.Direction(s.Vertical), s.MinWidth(264), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.border), s.Background(colors.panel), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, .4)}), s.Overflow(s.Clip))
		a.agentPicker(colors)
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(colors.border))
		ui.DynamicOn(live(p.modelStatus), func(status modelStatus) {
			note := func(text string, busy bool) {
				ui.Row().Style(s.Padding(10, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
					if busy {
						agentSpinner(text, 14)
					}
					components.Text(text).Style(s.MaxWidth(240), s.FontSize(13), s.TextColor(colors.muted))
				})
			}
			switch status {
			case agentsSought:
				note("Looking for agents…", true)
			case agentMissing:
				note("Install a local agent, sign in with its CLI, then refresh.", false)
			case modelsLoading:
				note("Loading models…", true)
			case modelsNone:
				note("This agent has no models to choose from.", false)
			case modelsKnown:
				a.modelColumns()
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 4})
}

// agentPicker chooses the local agent and looks for installed ones again.
func (a *editorApp) agentPicker(colors chromePalette) {
	p := a.panel()
	ui.Row().Style(s.Width(s.Fill), s.Height(40), s.NoShrink(true), s.Padding(0, 6, 0, 12), s.Gap(4), s.Align(s.Center)).Children(func() {
		components.Text("Agent").Style(s.Grow(1), s.FontSize(12), s.FontWeight(500), s.TextColor(colors.muted), s.SingleLine(true))
		name := live(func() string {
			if p.provider == "" {
				return "None"
			}
			return p.provider
		})
		picker := chat.Chip(name, chat.ChipOptions{Icon: lucide.Bot, Caret: true}).Key("agent-provider").Label("Local agent").Value(name).
			Disabled(live(func() bool { return p.running || p.discovering || len(p.providers) == 0 }))
		picker.PopoverMenuButton(func(m *ui.Menu) {
			for _, provider := range p.providers {
				m.Item(provider.Name).Radio(provider.Name == p.provider).OnClick(act(func() {
					if p.provider == provider.Name {
						return
					}
					p.endSession()
					p.provider = provider.Name
					p.resetModelSearch()
					a.loadAgentOptions()
				}))
			}
		})
		components.IconButton(lucide.RotateCw(), "Refresh local agents", components.IconButtonPlain).Style(s.Width(28), s.Height(28), s.NoShrink(true), s.Radius(6), s.TextColor(colors.muted)).
			Disabled(live(func() bool { return p.running || p.discovering || a.win == nil })).OnClick(a.refreshAgentProviders)
	})
}

// modelColumns are the models and, for the highlighted one, its reasoning
// levels. Typing filters the models, Up and Down move the highlight, and Enter
// picks the highlighted model. Choosing a model keeps the menu open for a
// reasoning level of the highlighted model; choosing a level closes it. Right
// and Left move between the two columns while the search is empty.
func (a *editorApp) modelColumns() {
	p, prefs := a.panel(), a.cv.sh.prefs
	colors := palette
	// The menu opens upward, so its height must not follow the highlighted
	// model's number of levels, or the rows would move under the pointer.
	tallest := func() int {
		tallest := 0
		for _, m := range p.options.Models {
			tallest = max(tallest, len(p.options.EffortsFor(m.ID).Choices))
		}
		return tallest
	}
	pick := func(m agent.Choice, toLevels bool) {
		p.update(prefs, func(choice *agentChoice) { choice.Model = m.ID })
		levels := len(p.options.EffortsFor(m.ID).Choices) > 0
		p.modelOpen = levels
		if levels && toLevels {
			p.modelColumn, p.modelFocus = 1, true
		}
	}
	var search *components.TextBoxControl
	var chosenLevel ui.Element
	var rowEls []ui.Element
	// The keyboard focus moves to a column once its keys ask for it; the
	// column it moves to is built after the menu opens or the levels change.
	ui.Watch(live(func() bool { return p.modelFocus }), func(focus, _ bool) {
		if !focus {
			return
		}
		switch {
		case p.modelColumn == 0 && search != nil:
			search.Focus()
		case p.modelColumn == 1 && chosenLevel.Valid():
			chosenLevel.Focus()
		}
		ui.Current().Post(func() { p.modelFocus = false })
	})
	ui.Watch(live(func() int { p.modelMenuState(prefs); return p.modelCursor }), func(cursor, _ int) {
		if p.modelReveal && cursor >= 0 && cursor < len(rowEls) {
			rowEls[cursor].ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
		p.modelReveal = false
	})
	columns := ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch))
	columns.OnShortcut(0, ui.KeyLeft, func() {
		if p.modelColumn == 1 {
			p.modelColumn, p.modelFocus = 0, true
		}
	})
	columns.OnShortcut(0, ui.KeyRight, func() {
		if _, _, efforts := p.modelMenuState(prefs); p.modelColumn == 0 && p.modelQuery == "" && len(efforts) > 0 {
			p.modelColumn, p.modelFocus = 1, true
		}
	})
	columns.Children(func() {
		ui.Column().Key("models").Style(s.Grow(1), s.MinWidth(200), s.MinHeight(float32(40+30*(tallest()+1))), s.Padding(4), s.Gap(2)).Children(func() {
			query := bound(func() string { return p.modelQuery }, func(v string) { p.modelQuery = v })
			search = components.TextBox(query, components.TextBoxOptions{LeadingIcon: lucide.Search()}).Label("Search models").Placeholder("Search models")
			if p.modelColumn == 0 {
				search.AutoFocus()
			}
			search.Style(s.Background(colors.raised), s.BorderWidth(1), s.BorderColor(colors.strong), s.Height(28), s.FontSize(14)).
				OnKey(func(k ui.KeyEvent) bool {
					rows, _, _ := p.modelMenuState(prefs)
					if stepHighlight(k.Key, &p.modelCursor, len(rows)) {
						p.modelReveal = true
						return true
					}
					switch k.Key { //nolint:exhaustive // only the navigation keys are handled here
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
			ui.DynamicOn(live(func() bool { rows, _, _ := p.modelMenuState(prefs); return len(rows) == 0 }), func(none bool) {
				if none {
					components.Text("No models match.").Style(s.FontSize(14), s.TextColor(colors.muted), s.Padding(4, 8))
					return
				}
				key := live(func() modelListKey {
					return modelListKey{query: p.modelQuery, pinned: strings.Join(prefs.PinnedModels[p.provider], "\n"), models: len(p.options.Models)}
				})
				ui.ScrollView().Key("model-list").Style(s.MaxHeight(380), s.Gap(2)).Children(func() {
					ui.DynamicOn(key, func(k modelListKey) {
						rowEls = rowEls[:0]
						index := 0
						for i, section := range p.modelSections(prefs, k.query) {
							if i > 0 {
								ui.Column().Style(s.Width(s.Fill), s.Height(1), s.Background(colors.border))
							}
							if section.title != "" {
								ui.Row().Style(s.Width(s.Fill), s.Padding(2, 8), s.Align(s.Center)).Children(func() {
									components.Text(section.title).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(colors.text), s.Grow(1), s.SingleLine(true))
									components.Text(strconv.Itoa(section.count)).Style(s.FontSize(12), s.TextColor(colors.tertiary))
								})
							}
							for _, m := range section.models {
								rowEls = append(rowEls, a.modelRow(colors, fmt.Sprintf("%s/%d", m.ID, i), m, index, pick))
								index++
							}
						}
					})
				})
			})
		})
		type levelsKey struct{ highlighted, chosen, efforts string }
		key := live(func() levelsKey {
			_, highlighted, efforts := p.modelMenuState(prefs)
			ids := make([]string, len(efforts))
			for i, e := range efforts {
				ids[i] = e.ID
			}
			return levelsKey{highlighted: highlighted, chosen: p.chosenEffort(prefs, highlighted), efforts: strings.Join(ids, "\n")}
		})
		ui.DynamicOn(key, func(k levelsKey) {
			chosenLevel = ui.Element{}
			_, highlighted, efforts := p.modelMenuState(prefs)
			if len(efforts) == 0 {
				return
			}
			ui.Column().Style(s.Width(1), s.Background(colors.border))
			focus := p.modelFocus && p.modelColumn == 1
			choose := func(effort string) {
				p.update(prefs, func(choice *agentChoice) { choice.Model, choice.Effort = highlighted, effort })
				p.modelOpen = false
			}
			ui.Column().Key("reasoning").Style(s.Width(143), s.Padding(4), s.Gap(2)).FocusGroup(ui.Vertical).Children(func() {
				components.Text("Reasoning").Style(s.FontSize(12), s.FontWeight(500), s.TextColor(colors.muted), s.Padding(4, 8))
				for _, level := range append([]agent.Choice{{Name: "Default"}}, efforts...) {
					selected := level.ID == k.chosen
					row := levelRow(colors, level.Name, selected, focus, func() { choose(level.ID) })
					if selected {
						chosenLevel = row
					}
				}
			})
		})
	})
}

// modelRow is one model in the list: the chosen model is filled, the
// highlighted one carries a chevron when its reasoning levels are showing.
// Right-click pins or unpins it.
func (a *editorApp) modelRow(colors chromePalette, key string, m agent.Choice, index int, pick func(agent.Choice, bool)) ui.Element {
	p, prefs := a.panel(), a.cv.sh.prefs
	chosen := live(func() bool { model, _ := p.selection(prefs); return m.ID == model })
	highlighted := live(func() bool { model, _ := p.selection(prefs); return m.ID != model && index == p.modelCursor })
	row := components.Button("", components.ButtonGhost).Key(key).Label(m.Name).Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.TextAlign(s.Start),
		s.When(chosen, s.Background(colors.subtle)), s.When(highlighted, s.Background(colors.raised)))
	row.OnHover(func(in bool) {
		if in && p.modelHover != key {
			p.modelHover, p.modelCursor, p.modelReveal = key, index, false
			changed()
		}
	})
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			components.Text(m.Name).Style(s.FontSize(14), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			ui.Show(live(func() bool {
				_, _, efforts := p.modelMenuState(prefs)
				return len(efforts) > 0 && index == p.modelCursor
			}), func() {
				components.Icon(lucide.ChevronRight()).Style(s.Width(14), s.Height(14), s.TextColor(colors.accent))
			})
		})
	})
	row.OnClick(func() { pick(m, false) })
	row.ContextMenu(func(menu *ui.Menu) {
		label := "Pin"
		if slices.Contains(prefs.PinnedModels[p.provider], m.ID) {
			label = "Unpin"
		}
		menu.Item(label).OnClick(act(func() { p.togglePin(prefs, m.ID) }))
	})
	return row
}

// levelRow is one reasoning level; the keyboard focus moves to the chosen one
// when the arrows bring it to this column.
func levelRow(colors chromePalette, name string, selected, focus bool, pick func()) ui.Element {
	row := components.Button("", components.ButtonGhost).Key("level-"+name).Label(name).Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.TextAlign(s.Start))
	if selected {
		row.Style(s.Background(colors.subtle))
		if focus {
			row.AutoFocus()
		}
	}
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			components.Text(name).Style(s.FontSize(14), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if selected {
				components.Icon(lucide.Check()).Style(s.Width(14), s.Height(14), s.TextColor(colors.accent))
			}
		})
	})
	row.OnClick(pick)
	return row
}
