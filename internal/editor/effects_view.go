package editor

// effects_view.go: the inspector's Effects section. It lists a layer's
// effects in painting order and edits the chosen one: its kind, a shadow's
// offset, blur and colour, or a blur's radius. Each change is one undo step.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"penpoc/internal/pen"
)

// effectFocus is the effect the inspector is editing: an index into the
// layer's effect list.
type effectFocus struct {
	path  string
	index int
}

// effectChoices are the kinds the inspector can create, in menu order.
var effectChoices = []struct{ kind, label string }{
	{pen.EffectDropShadow, "Drop shadow"}, {pen.EffectInnerShadow, "Inner shadow"},
	{pen.EffectLayerBlur, "Layer blur"}, {pen.EffectBackgroundBlur, "Background blur"},
}

func effectLabel(effect any) string {
	kind := pen.EffectKind(effect)
	for _, choice := range effectChoices {
		if choice.kind == kind {
			return choice.label
		}
	}
	if kind == pen.EffectShader {
		return "Shader"
	}
	return kind
}

// effectFocusFor points the focus at e's first effect, unless e is already the
// focused layer, which keeps the chosen effect.
func (s *session) effectFocusFor(e *pen.Expanded) {
	path := s.pathOf(e)
	n := len(pen.EffectList(e.Node.Props["effect"]))
	if s.effectFocus.path != path {
		s.effectFocus = effectFocus{path: path}
	}
	if s.effectFocus.index >= n {
		s.effectFocus.index = max(0, n-1)
	}
}

// setEffect writes a layer's effect value as one undo step.
func (s *session) setEffect(e *pen.Expanded, label string, effect any) {
	s.setListProp(e, "effect", label, effect)
}

func (a *editorApp) effectSection(c *ui.Context, e *pen.Expanded) {
	s := a.sess
	s.effectFocusFor(e)
	effects := pen.EffectList(e.Node.Props["effect"])
	ui.Column(c.Key("effects-" + s.pathOf(e))).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			components.Text(c, "Effects").Grow(1)
			components.IconButton(c, lucide.Plus(), "Add effect", components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
				for _, choice := range effectChoices {
					if m.Item(choice.label).Chosen() {
						s.effectFocus.index = len(effects)
						s.setEffect(e, "Add effect", pen.AddEffect(e.Node.Props["effect"], pen.NewEffect(choice.kind)))
					}
				}
			})
		})
		for i := range effects {
			a.effectRow(c, e, effects, i)
		}
		if len(effects) > 0 {
			a.effectDetail(c, e, s.effectFocus.index)
		}
	})
}

func (a *editorApp) effectRow(c *ui.Context, e *pen.Expanded, effects []any, i int) {
	s := a.sess
	effect := effects[i]
	enabled := pen.EffectEnabled(effect)
	row := ui.Row(c.Key(fmt.Sprintf("effect-%s-%d", s.pathOf(e), i))).FillWidth().Gap(2).AlignItems(ui.Center).Padding(0, 2).Radius(6)
	if i == s.effectFocus.index {
		row.Background(appPalette(c).selected)
	}
	row.Children(func() {
		eye, label := lucide.Eye(), fmt.Sprintf("Hide effect %d", i+1)
		if !enabled {
			eye, label = lucide.EyeOff(), fmt.Sprintf("Show effect %d", i+1)
		}
		components.IconButton(c, eye, label, components.IconButtonCompact).OnClick(func() {
			s.setEffect(e, "Toggle effect", pen.SetEffectEnabled(e.Node.Props["effect"], i, !enabled))
		})
		pick := components.Button(c, "", components.ButtonGhost).Label(fmt.Sprintf("Select effect %d, %s", i+1, effectLabel(effect))).Grow(1).MinWidth(0).Padding(0, 4).Height(26)
		pick.Children(func() {
			components.Text(c, effectLabel(effect)).Grow(1).MinWidth(0).SingleLine()
		})
		if !enabled {
			pick.Opacity(0.5)
		}
		if pick.Clicked() {
			s.effectFocus = effectFocus{path: s.pathOf(e), index: i}
		}
		components.IconButton(c, lucide.X(), fmt.Sprintf("Remove effect %d", i+1), components.IconButtonCompact).OnClick(func() {
			s.effectFocus.index = max(0, min(s.effectFocus.index, len(effects)-2))
			s.setEffect(e, "Remove effect", pen.RemoveEffect(e.Node.Props["effect"], i))
		})
	})
}

// effectDetail edits effect i of the layer.
func (a *editorApp) effectDetail(c *ui.Context, e *pen.Expanded, i int) {
	s := a.sess
	value := e.Node.Props["effect"]
	effect := pen.EffectList(value)[i]
	m, _ := effect.(map[string]any)
	kind := pen.EffectKind(effect)
	key := fmt.Sprintf("%s-%d", s.pathOf(e), i)
	edit := func(label string, next any) { s.setEffect(e, label, next) }
	// typed edits to one field merge into a single undo step
	typed := func(label string, next any) {
		s.ws.Coalesce("effect:" + label + ":" + key)
		edit(label, next)
	}

	ui.Column(c.Key("effect-detail-"+key)).FillWidth().Gap(6).Padding(6, 0, 0, 22).Children(func() {
		if kind == pen.EffectShader {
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
		ui.Select(c.Key("effect-type-"+key), &current, labels).Label("Effect type").FillWidth().OnChange(func() {
			for _, choice := range effectChoices {
				if choice.label == current && choice.kind != kind {
					edit("Change effect type", pen.ReplaceEffect(value, i, pen.ConvertEffect(effect, choice.kind)))
				}
			}
		})

		if !pen.IsShadowKind(kind) {
			a.effectNumber(c, e, key+"-radius", "Radius", m["radius"], 0, 500, func(v float64) {
				typed("Set blur radius", pen.UpdateEffect(value, i, func(p map[string]any) { p["radius"] = v }))
			})
			return
		}
		offset, _ := m["offset"].(map[string]any)
		setOffset := func(axis string, v float64) any {
			return pen.UpdateEffect(value, i, func(p map[string]any) {
				o, _ := p["offset"].(map[string]any)
				if o == nil {
					o = map[string]any{"x": 0.0, "y": 0.0}
				}
				o[axis] = v
				p["offset"] = o
			})
		}
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			a.effectNumber(c, e, key+"-x", "X", offset["x"], -1e4, 1e4, func(v float64) { typed("Set shadow X", setOffset("x", v)) })
			a.effectNumber(c, e, key+"-y", "Y", offset["y"], -1e4, 1e4, func(v float64) { typed("Set shadow Y", setOffset("y", v)) })
		})
		a.effectNumber(c, e, key+"-blur", "Blur", m["blur"], 0, 500, func(v float64) {
			typed("Set shadow blur", pen.UpdateEffect(value, i, func(p map[string]any) { p["blur"] = v }))
		})
		color := m["color"]
		if color == nil {
			color = "#00000040"
		}
		a.paintColorField(c, e, "effect-color-"+key, "Shadow color", color, func(v any) {
			edit("Set shadow color", pen.UpdateEffect(value, i, func(p map[string]any) { p["color"] = v }))
		})
	})
}

// effectNumber edits a number of an effect, showing the token a bound value
// comes from; typing writes a literal.
func (a *editorApp) effectNumber(c *ui.Context, e *pen.Expanded, key, label string, raw any, lo, hi float64, set func(float64)) {
	s := a.sess
	name, bound := pen.VarName(raw)
	resolved, _ := s.doc.Eval(raw, s.themeOf(e))
	val, _ := pen.Number(resolved)
	ui.Column(c.Key(key)).Grow(1).MinWidth(0).Gap(2).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
			components.Text(c, label)
			input := components.NumberInput(c.Key("value"), &val, lo, hi, 1).Label("Effect " + strings.ToLower(label))
			input.Grow(1).MinWidth(0)
			if input.Changed() {
				set(val)
			}
		})
		if bound {
			components.Text(c, "$"+name).FontSize(11).TextColor(appPalette(c).muted).SingleLine()
		}
	})
}
