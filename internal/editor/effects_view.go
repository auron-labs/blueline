package editor

// effects_view.go: the inspector's Effects section. It lists a layer's
// effects in painting order and edits the chosen one: its kind, a shadow's
// offset, blur and colour, or a blur's radius. Each change is one undo step.

import (
	"blueline/internal/ble"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// effectFocus is the effect the inspector is editing: an index into the
// layer's effect list.
type effectFocus struct {
	path  string
	index int
}

// effectChoices are the kinds the inspector can create, in menu order.
var effectChoices = []struct{ kind, label string }{
	{ble.EffectDropShadow, "Drop shadow"},
	{ble.EffectInnerShadow, "Inner shadow"},
	{ble.EffectLayerBlur, "Layer blur"},
	{ble.EffectBackgroundBlur, "Background blur"},
}

func effectLabel(effect any) string {
	kind := ble.EffectKind(effect)
	for _, choice := range effectChoices {
		if choice.kind == kind {
			return choice.label
		}
	}
	if kind == ble.EffectShader {
		return "Shader"
	}
	return kind
}

// effectFocusFor points the focus at e's first effect, unless e is already the
// focused layer, which keeps the chosen effect.
func (cv *canvas) effectFocusFor(e *ble.Expanded) {
	path := e.Path()
	n := len(ble.EffectList(e.Node.Value("effect")))
	if cv.effectFocus.path != path {
		cv.effectFocus = effectFocus{path: path}
	}
	if cv.effectFocus.index >= n {
		cv.effectFocus.index = max(0, n-1)
	}
}

func (cv *canvas) setEffect(e *ble.Expanded, label string, effect any) {
	cv.setListProp(e, "effect", label, effect)
}

// effectStructure is what the Effects section is built around: the chosen
// effect, the kind and state of each, and which fields of the chosen one are
// bound to tokens. Edits to values leave it alone, so a field keeps the focus
// while it is typed in.
type effectStructure struct {
	focus         int
	rows, details string
}

func (a *editorApp) effectStructure(e *ble.Expanded) effectStructure {
	s := a.cv
	e = a.fresh(e)
	s.effectFocusFor(e)
	effects := ble.EffectList(e.Node.Value("effect"))
	var rows strings.Builder
	for _, effect := range effects {
		fmt.Fprintf(&rows, "%s,%t;", ble.EffectKind(effect), ble.EffectEnabled(effect))
	}
	var details strings.Builder
	if len(effects) > 0 {
		m, _ := effects[s.effectFocus.index].(map[string]any)
		offset, _ := m["offset"].(map[string]any)
		for _, raw := range []any{m["radius"], offset["x"], offset["y"], m["blur"], m["spread"]} {
			_, bound := ble.VarName(raw)
			fmt.Fprintf(&details, "%t,", bound)
		}
	}
	return effectStructure{focus: s.effectFocus.index, rows: rows.String(), details: details.String()}
}

// effectAt is effect i of e as the design has it now, nil once it is gone.
func (a *editorApp) effectAt(e *ble.Expanded, i int) any {
	effects := ble.EffectList(a.fresh(e).Node.Value("effect"))
	if i >= len(effects) {
		return nil
	}
	return effects[i]
}

func (a *editorApp) effectSection(e *ble.Expanded) {
	ui.Column().Key("effects-"+e.Path()).Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		ui.DynamicOn(live(func() effectStructure { return a.effectStructure(e) }), func(st effectStructure) {
			effects := ble.EffectList(a.fresh(e).Node.Value("effect"))
			for i := range effects {
				a.effectRow(e, len(effects), i, st.focus)
			}
			if len(effects) > 0 {
				a.effectDetail(e, st.focus)
			}
		})
	})
}

// addEffectButton is the section header's button that offers the kinds of
// effect to add.
func (a *editorApp) addEffectButton(e *ble.Expanded) {
	s := a.cv
	components.IconButton(lucide.Plus(), "Add effect", components.IconButtonCompact).Style(style.TextColor(appPalette().tertiary)).PopoverMenuButton(func(m *ui.Menu) {
		for _, choice := range effectChoices {
			m.Item(choice.label).OnClick(act(func() {
				e := a.fresh(e)
				s.effectFocus.index = len(ble.EffectList(e.Node.Value("effect")))
				s.setEffect(e, "Add effect", ble.AddEffect(e.Node.Value("effect"), ble.NewEffect(choice.kind)))
			}))
		}
	})
}

func (a *editorApp) effectRow(e *ble.Expanded, n, i, focus int) {
	s := a.cv
	p := appPalette()
	effect := a.effectAt(e, i)
	enabled := ble.EffectEnabled(effect)
	cell := inspectorCell(fmt.Sprintf("effect-%s-%d", e.Path(), i), colorRowHigh).Style(style.Width(style.Fill), style.Padding(0, 4, 0, 8), style.Gap(4))
	if i == focus {
		cell.Style(style.BorderWidth(1), style.BorderColor(p.accent))
	}
	cell.Children(func() {
		pick := components.Button("", components.ButtonGhost).Label(fmt.Sprintf("Select effect %d, %s", i+1, effectLabel(effect))).Style(style.Grow(1), style.MinWidth(0), style.Padding(0), style.Height(colorRowHigh-2))
		pick.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon(lucide.Sparkles()).Style(style.Width(16), style.Height(16), style.TextColor(p.muted))
				components.Text(effectLabel(effect)).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			})
		})
		if !enabled {
			pick.Style(style.Opacity(0.5))
		}
		pick.OnClick(func() {
			s.effectFocus = effectFocus{path: e.Path(), index: i}
		})
		eye, label := lucide.Eye(), fmt.Sprintf("Hide effect %d", i+1)
		if !enabled {
			eye, label = lucide.EyeOff(), fmt.Sprintf("Show effect %d", i+1)
		}
		components.IconButton(eye, label, components.IconButtonCompact).OnClick(func() {
			e := a.fresh(e)
			s.setEffect(e, "Toggle effect", ble.SetEffectEnabled(e.Node.Value("effect"), i, !ble.EffectEnabled(a.effectAt(e, i))))
		})
		rowActions(cell, 28, func() {
			components.IconButton(lucide.X(), fmt.Sprintf("Remove effect %d", i+1), components.IconButtonCompact).OnClick(func() {
				e := a.fresh(e)
				if i < s.effectFocus.index {
					s.effectFocus.index--
				}
				s.effectFocus.index = max(0, min(s.effectFocus.index, n-2))
				s.setEffect(e, "Remove effect", ble.RemoveEffect(e.Node.Value("effect"), i))
			})
		})
	})
}

func (a *editorApp) effectDetail(e *ble.Expanded, i int) {
	s := a.cv
	value := func() any { return a.fresh(e).Node.Value("effect") }
	effect := func() any { return a.effectAt(e, i) }
	fields := func() map[string]any { m, _ := effect().(map[string]any); return m }
	kind := ble.EffectKind(effect())
	key := fmt.Sprintf("%s-%d", e.Path(), i)
	edit := func(label string, next any) { s.setEffect(a.fresh(e), label, next) }
	// typed edits to one field merge into a single undo step
	typed := func(label string, next any) {
		s.WS.Coalesce("effect:" + label + ":" + key)
		edit(label, next)
	}

	ui.Column().Key("effect-detail-"+key).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		if kind == ble.EffectShader {
			components.Text("Shader effect").Style(style.TextColor(appPalette().muted))
			return
		}
		labels := make([]string, len(effectChoices))
		for n, choice := range effectChoices {
			labels[n] = choice.label
		}
		current := bound(func() string {
			for _, choice := range effectChoices {
				if choice.kind == ble.EffectKind(effect()) {
					return choice.label
				}
			}
			return ""
		}, func(label string) {
			for _, choice := range effectChoices {
				if choice.label == label && choice.kind != ble.EffectKind(effect()) {
					edit("Change effect type", ble.ReplaceEffect(value(), i, ble.ConvertEffect(effect(), choice.kind)))
				}
			}
		})
		ui.Select(current, labels).Key("effect-type-"+key).Label("Effect type").Style(style.Width(style.Fill), style.Height(cellHeight), style.Background(appPalette().bg))

		if !ble.IsShadowKind(kind) {
			fieldRow(func() {
				a.effectNumber(e, key+"-radius", "Radius", func() any { return fields()["radius"] }, 0, 500, func(v float64) {
					typed("Set blur radius", ble.UpdateEffect(value(), i, func(p map[string]any) { p["radius"] = v }))
				})
			})
			return
		}
		offset := func() map[string]any { o, _ := fields()["offset"].(map[string]any); return o }
		setOffset := func(axis string, v float64) any {
			return ble.UpdateEffect(value(), i, func(p map[string]any) {
				o, _ := p["offset"].(map[string]any)
				if o == nil {
					o = map[string]any{"x": 0.0, "y": 0.0}
				}
				o[axis] = v
				p["offset"] = o
			})
		}
		fieldRow(func() {
			a.effectNumber(e, key+"-x", "X", func() any { return offset()["x"] }, -1e4, 1e4, func(v float64) { typed("Set shadow X", setOffset("x", v)) })
			a.effectNumber(e, key+"-y", "Y", func() any { return offset()["y"] }, -1e4, 1e4, func(v float64) { typed("Set shadow Y", setOffset("y", v)) })
		})
		fieldRow(func() {
			a.effectNumber(e, key+"-blur", "Blur", func() any { return fields()["blur"] }, 0, 500, func(v float64) {
				typed("Set shadow blur", ble.UpdateEffect(value(), i, func(p map[string]any) { p["blur"] = v }))
			})
			a.effectNumber(e, key+"-spread", "Spread", func() any { return fields()["spread"] }, -1e4, 1e4, func(v float64) {
				typed("Set shadow spread", ble.UpdateEffect(value(), i, func(p map[string]any) { p["spread"] = v }))
			})
		})
		color := func() any {
			if c := fields()["color"]; c != nil {
				return c
			}
			return ble.DefaultShadowColor
		}
		a.paintColorField(e, "effect-color-"+key, "Shadow color", color, func(v any) {
			edit("Set shadow color", ble.UpdateEffect(value(), i, func(p map[string]any) { p["color"] = v }))
		})
	})
}

// effectNumber edits a number of an effect, showing the token a bound value
// comes from; typing writes a literal.
func (a *editorApp) effectNumber(e *ble.Expanded, key, label string, raw func() any, lo, hi float64, set func(float64)) {
	s := a.cv
	var tooltip func(cell ui.Element)
	if name, bound := ble.VarName(raw()); bound {
		tooltip = func(cell ui.Element) { cell.Tooltip("$" + name) }
	}
	value := func() float64 {
		resolved, _ := s.Doc.Eval(raw(), s.Doc.ThemeAt(a.fresh(e)))
		v, _ := ble.Number(resolved)
		return v
	}
	numberCell(key, label, value, set, numberOptions{Name: "Effect " + strings.ToLower(label), Lo: lo, Hi: hi, Step: 1}, tooltip)
}
