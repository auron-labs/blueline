package editor

// effects_view.go: the inspector's Effects section. It lists a layer's
// effects in painting order and edits the chosen one: its kind, a shadow's
// offset, blur and colour, or a blur's radius. Each change is one undo step.

import (
	"fmt"
	"maquette/internal/mqt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// effectFocus is the effect the inspector is editing: an index into the
// layer's effect list.
type effectFocus struct {
	path  string
	index int
}

// effectChoices are the kinds the inspector can create, in menu order.
var effectChoices = []struct{ kind, label string }{
	{mqt.EffectDropShadow, "Drop shadow"},
	{mqt.EffectInnerShadow, "Inner shadow"},
	{mqt.EffectLayerBlur, "Layer blur"},
	{mqt.EffectBackgroundBlur, "Background blur"},
}

func effectLabel(effect any) string {
	kind := mqt.EffectKind(effect)
	for _, choice := range effectChoices {
		if choice.kind == kind {
			return choice.label
		}
	}
	if kind == mqt.EffectShader {
		return "Shader"
	}
	return kind
}

// effectFocusFor points the focus at e's first effect, unless e is already the
// focused layer, which keeps the chosen effect.
func (cv *canvas) effectFocusFor(e *mqt.Expanded) {
	path := e.Path()
	n := len(mqt.EffectList(e.Node.Props["effect"]))
	if cv.effectFocus.path != path {
		cv.effectFocus = effectFocus{path: path}
	}
	if cv.effectFocus.index >= n {
		cv.effectFocus.index = max(0, n-1)
	}
}

func (s *canvas) setEffect(e *mqt.Expanded, label string, effect any) {
	s.setListProp(e, "effect", label, effect)
}

func (a *editorApp) effectSection(c *ui.Context, e *mqt.Expanded) {
	s := a.cv
	s.effectFocusFor(e)
	effects := mqt.EffectList(e.Node.Props["effect"])
	ui.Column(c.Key("effects-" + e.Path())).FillWidth().Gap(12).Children(func() {
		for i := range effects {
			a.effectRow(c, e, effects, i)
		}
		if len(effects) > 0 {
			a.effectDetail(c, e, s.effectFocus.index)
		}
		addButton(c, "Add effect").PopoverMenuButton(func(m *ui.Menu) {
			for _, choice := range effectChoices {
				if m.Item(choice.label).Chosen() {
					s.effectFocus.index = len(effects)
					s.setEffect(e, "Add effect", mqt.AddEffect(e.Node.Props["effect"], mqt.NewEffect(choice.kind)))
				}
			}
		})
	})
}

func (a *editorApp) effectRow(c *ui.Context, e *mqt.Expanded, effects []any, i int) {
	s := a.cv
	p := appPalette(c)
	effect := effects[i]
	enabled := mqt.EffectEnabled(effect)
	cell := inspectorCell(c, fmt.Sprintf("effect-%s-%d", e.Path(), i), colorRowHigh).FillWidth().Padding(0, 4, 0, 8).Gap(4)
	if i == s.effectFocus.index {
		cell.Border(1, p.accent)
	}
	cell.Children(func() {
		pick := components.Button(c, "", components.ButtonGhost).Label(fmt.Sprintf("Select effect %d, %s", i+1, effectLabel(effect))).Grow(1).MinWidth(0).Padding(0).Height(colorRowHigh - 2)
		pick.Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Sparkles()).Size(16, 16).TextColor(p.muted)
				components.Text(c, effectLabel(effect)).Grow(1).MinWidth(0).SingleLine()
			})
		})
		if !enabled {
			pick.Opacity(0.5)
		}
		if pick.Clicked() {
			s.effectFocus = effectFocus{path: e.Path(), index: i}
		}
		eye, label := lucide.Eye(), fmt.Sprintf("Hide effect %d", i+1)
		if !enabled {
			eye, label = lucide.EyeOff(), fmt.Sprintf("Show effect %d", i+1)
		}
		components.IconButton(c, eye, label, components.IconButtonCompact).OnClick(func() {
			s.setEffect(e, "Toggle effect", mqt.SetEffectEnabled(e.Node.Props["effect"], i, !enabled))
		})
		rowActions(c, cell, 28, func() {
			components.IconButton(c, lucide.X(), fmt.Sprintf("Remove effect %d", i+1), components.IconButtonCompact).OnClick(func() {
				if i < s.effectFocus.index {
					s.effectFocus.index--
				}
				s.effectFocus.index = max(0, min(s.effectFocus.index, len(effects)-2))
				s.setEffect(e, "Remove effect", mqt.RemoveEffect(e.Node.Props["effect"], i))
			})
		})
	})
}

func (a *editorApp) effectDetail(c *ui.Context, e *mqt.Expanded, i int) {
	s := a.cv
	value := e.Node.Props["effect"]
	effect := mqt.EffectList(value)[i]
	m, _ := effect.(map[string]any)
	kind := mqt.EffectKind(effect)
	key := fmt.Sprintf("%s-%d", e.Path(), i)
	edit := func(label string, next any) { s.setEffect(e, label, next) }
	// typed edits to one field merge into a single undo step
	typed := func(label string, next any) {
		s.WS.Coalesce("effect:" + label + ":" + key)
		edit(label, next)
	}

	ui.Column(c.Key("effect-detail-" + key)).FillWidth().Gap(8).Children(func() {
		if kind == mqt.EffectShader {
			components.Text(c, "Shader effect").TextColor(appPalette(c).muted)
			return
		}
		labels := make([]string, len(effectChoices))
		current := ""
		for n, choice := range effectChoices {
			labels[n] = choice.label
			if choice.kind == kind {
				current = choice.label
			}
		}
		ui.Select(c.Key("effect-type-"+key), &current, labels).Label("Effect type").FillWidth().Height(cellHeight).Background(appPalette(c).bg).OnChange(func() {
			for _, choice := range effectChoices {
				if choice.label == current && choice.kind != kind {
					edit("Change effect type", mqt.ReplaceEffect(value, i, mqt.ConvertEffect(effect, choice.kind)))
				}
			}
		})

		if !mqt.IsShadowKind(kind) {
			fieldRow(c, func() {
				a.effectNumber(c, e, key+"-radius", "Radius", m["radius"], 0, 500, func(v float64) {
					typed("Set blur radius", mqt.UpdateEffect(value, i, func(p map[string]any) { p["radius"] = v }))
				})
			})
			return
		}
		offset, _ := m["offset"].(map[string]any)
		setOffset := func(axis string, v float64) any {
			return mqt.UpdateEffect(value, i, func(p map[string]any) {
				o, _ := p["offset"].(map[string]any)
				if o == nil {
					o = map[string]any{"x": 0.0, "y": 0.0}
				}
				o[axis] = v
				p["offset"] = o
			})
		}
		fieldRow(c, func() {
			a.effectNumber(c, e, key+"-x", "X", offset["x"], -1e4, 1e4, func(v float64) { typed("Set shadow X", setOffset("x", v)) })
			a.effectNumber(c, e, key+"-y", "Y", offset["y"], -1e4, 1e4, func(v float64) { typed("Set shadow Y", setOffset("y", v)) })
		})
		fieldRow(c, func() {
			a.effectNumber(c, e, key+"-blur", "Blur", m["blur"], 0, 500, func(v float64) {
				typed("Set shadow blur", mqt.UpdateEffect(value, i, func(p map[string]any) { p["blur"] = v }))
			})
			a.effectNumber(c, e, key+"-spread", "Spread", m["spread"], -1e4, 1e4, func(v float64) {
				typed("Set shadow spread", mqt.UpdateEffect(value, i, func(p map[string]any) { p["spread"] = v }))
			})
		})
		color := m["color"]
		if color == nil {
			color = "#00000040"
		}
		a.paintColorField(c, e, "effect-color-"+key, "Shadow color", color, func(v any) {
			edit("Set shadow color", mqt.UpdateEffect(value, i, func(p map[string]any) { p["color"] = v }))
		})
	})
}

// effectNumber edits a number of an effect, showing the token a bound value
// comes from; typing writes a literal.
func (a *editorApp) effectNumber(c *ui.Context, e *mqt.Expanded, key, label string, raw any, lo, hi float64, set func(float64)) {
	s := a.cv
	name, bound := mqt.VarName(raw)
	resolved, _ := s.Doc.Eval(raw, s.Doc.ThemeAt(e))
	val, _ := mqt.Number(resolved)
	var tooltip func(cell ui.Element)
	if bound {
		tooltip = func(cell ui.Element) { cell.Tooltip("$" + name) }
	}
	if numberCell(c, key, label, &val, numberOptions{Name: "Effect " + strings.ToLower(label), Lo: lo, Hi: hi, Step: 1}, tooltip) {
		set(val)
	}
}
