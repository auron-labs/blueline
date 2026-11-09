package editor

// selection_colors.go: the inspector's Selection colors section. It lists each
// distinct colour used inside the selected layers, with how many places use it,
// and recolours or rebinds every one of those places in a single undo step.

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/pen"
)

// colorUse is one colour value held by a layer, with the means to rewrite it.
type colorUse struct {
	owner *pen.Expanded
	prop  string // the layer property holding it: fill, stroke or effect
	id    string // stable while the colour changes, so a drag keeps its widget
	raw   any    // the value as stored: a literal or a token reference
	// rewrite returns the property value cur with this colour replaced.
	rewrite func(cur, color any) any
}

// colorGroup is the uses that share one literal colour or one token.
type colorGroup struct {
	token string // the bound token's name, empty for a literal colour
	color ui.Color
	uses  []colorUse
}

// paintSplit finds the paint list inside a property value and puts a changed
// list back, so a stroke object and a plain fill are edited alike.
type paintSplit func(cur any) (paints any, put func(paints any) any)

func wholeValue(cur any) (any, func(any) any) {
	return cur, func(paints any) any { return paints }
}

func strokeFill(cur any) (any, func(any) any) {
	if m, ok := cur.(map[string]any); ok {
		if fill, has := m["fill"]; has {
			return fill, func(paints any) any {
				out := pen.CloneValue(m).(map[string]any)
				out["fill"] = paints
				return out
			}
		}
	}
	return wholeValue(cur)
}

// selectionColors groups the colours used by the selected layers and
// everything inside them, instance contents included. Hidden layers and
// disabled paints and effects are left out. Groups are ordered by use count,
// then by first appearance.
func (s *session) selectionColors(sel []*pen.Expanded) []colorGroup {
	var groups []colorGroup
	index := map[string]int{}
	add := func(u colorUse) {
		theme := s.themeOf(u.owner)
		key, token := "", ""
		col, resolved := evalColor(s.doc, u.raw, theme)
		if name, bound := pen.VarName(u.raw); bound {
			key, token = "$"+name, name
		} else if resolved {
			key = colorHex(col)
		} else {
			return
		}
		i, ok := index[key]
		if !ok {
			i = len(groups)
			index[key] = i
			groups = append(groups, colorGroup{token: token, color: col})
		}
		groups[i].uses = append(groups[i].uses, u)
	}
	seen := map[*pen.Expanded]bool{}
	var walk func(e *pen.Expanded)
	walk = func(e *pen.Expanded) {
		if seen[e] {
			return
		}
		seen[e] = true
		if on, ok := s.doc.EvalBool(e.Node, "enabled", s.themeOf(e)); ok && !on {
			return
		}
		s.nodeColorUses(e, add)
		for _, child := range e.Children {
			walk(child)
		}
	}
	for _, e := range sel {
		walk(e)
	}
	slices.SortStableFunc(groups, func(a, b colorGroup) int { return len(b.uses) - len(a.uses) })
	return groups
}

// nodeColorUses reports each colour a layer paints with: solid fills and
// strokes, gradient and mesh stops, and shadows.
func (s *session) nodeColorUses(e *pen.Expanded, add func(colorUse)) {
	path := s.pathOf(e)
	paints := func(prop string, split paintSplit) {
		list, _ := split(e.Node.Props[prop])
		for i, paint := range pen.FillList(list) {
			if !pen.PaintEnabled(paint) {
				continue
			}
			// edit rewrites paint i inside the paint list.
			use := func(name string, raw any, edit func(list, color any) any) {
				add(colorUse{
					owner: e, prop: prop, raw: raw,
					id: fmt.Sprintf("%s:%s:%d:%s", path, prop, i, name),
					rewrite: func(cur, color any) any {
						inner, put := split(cur)
						return put(edit(inner, color))
					},
				})
			}
			m, _ := paint.(map[string]any)
			switch pen.PaintType(paint) {
			case pen.PaintColorType:
				use("", pen.PaintColor(paint), func(list, color any) any { return pen.SetPaintColor(list, i, color) })
			case pen.PaintGradientType:
				stops, _ := m["colors"].([]any)
				for k, item := range stops {
					stop, ok := item.(map[string]any)
					if !ok {
						continue
					}
					use(fmt.Sprint(k), stop["color"], func(list, color any) any {
						return pen.UpdateFill(list, i, func(p map[string]any) {
							p["colors"].([]any)[k].(map[string]any)["color"] = color
						})
					})
				}
			case pen.PaintMeshGradientType:
				for k, raw := range pen.MeshColors(m, pen.ReadMesh(m)) {
					use(fmt.Sprint(k), raw, func(list, color any) any {
						return pen.UpdateFill(list, i, func(p map[string]any) { pen.SetMeshColor(p, k, color) })
					})
				}
			}
		}
	}
	if e.Node.Has("fill") {
		paints("fill", wholeValue)
	}
	if e.Node.Has("stroke") {
		paints("stroke", strokeFill)
	}
	for i, effect := range pen.EffectList(e.Node.Props["effect"]) {
		m, _ := effect.(map[string]any)
		if !pen.EffectEnabled(effect) || !pen.IsShadowKind(pen.EffectKind(effect)) || m["color"] == nil {
			continue
		}
		add(colorUse{
			owner: e, prop: "effect", raw: m["color"], id: fmt.Sprintf("%s:effect:%d", path, i),
			rewrite: func(cur, color any) any {
				return pen.UpdateEffect(cur, i, func(m map[string]any) { m["color"] = color })
			},
		})
	}
}

// recolor rewrites every use in one undo step. Uses on the same property are
// applied to one running value, since the layers hold the old values until the
// edit is done.
func (s *session) recolor(label string, uses []colorUse, colorFor func(colorUse) any) error {
	type slot struct {
		e    *pen.Expanded
		prop string
	}
	return s.ws.EditSimple(label, func(*pen.Document) {
		next := map[slot]any{}
		var order []slot
		for _, u := range uses {
			k := slot{u.owner, u.prop}
			cur, seen := next[k]
			if !seen {
				cur = u.owner.Node.Props[u.prop]
				order = append(order, k)
			}
			next[k] = u.rewrite(cur, colorFor(u))
		}
		for _, k := range order {
			s.setProp(k.e, k.prop, next[k])
		}
	})
}

// literalColor is the colour a use shows now, as a literal.
func (s *session) literalColor(u colorUse) any {
	if col, ok := evalColor(s.doc, u.raw, s.themeOf(u.owner)); ok {
		return colorHex(col)
	}
	return u.raw
}

// selectionColorsSection lists the colours used in the selection when there
// are several. A literal colour is changed in place, and a token-bound one
// keeps its token until the person unlinks or rebinds it.
func (a *editorApp) selectionColorsSection(c *ui.Context, sel []*pen.Expanded) {
	s := a.sess
	groups := s.selectionColors(sel)
	if len(groups) < 2 {
		return
	}
	p := appPalette(c)
	inspectorSection(c, "Selection colors", func() {
		ui.Scroll(c.Key("selection-colors")).FillWidth().MaxHeight(240).Gap(6).Children(func() {
			for _, g := range groups {
				id := g.uses[0].id
				bindMenu := func(m *ui.Menu) {
					refs := tokenReferences(s.doc, "color")
					if len(refs) == 0 {
						m.Item("No applicable tokens").Disabled(true)
					}
					for _, ref := range refs {
						if m.Item(ref).Chosen() {
							a.bindingResult(s.recolor("Bind colors", g.uses, func(colorUse) any { return ref }))
						}
					}
				}
				ui.Row(c.Key("selcolor-" + id)).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
					if g.token != "" {
						components.Text(c, "$"+g.token).Label("Bound colors to $"+g.token).Grow(1).MinWidth(0).SingleLine().Padding(3, 6).Background(p.selected).Radius(4)
						components.Button(c, "×", components.ButtonGhost).Label("Unlink $"+g.token+" colors").Padding(0, 5).OnClick(func() {
							a.bindingResult(s.recolor("Unlink colors", g.uses, s.literalColor))
						})
					} else {
						col := g.color
						ui.ColorWell(c.Key("well"), &col).Label("Recolor " + colorHex(g.color)).OnChange(func() {
							s.ws.Coalesce("selection-color:" + id)
							hex := colorHex(col)
							a.bindingResult(s.recolor("Set colors", g.uses, func(colorUse) any { return hex }))
						})
						components.Text(c, colorHex(g.color)).Grow(1).MinWidth(0).SingleLine()
					}
					components.Text(c, fmt.Sprintf("×%d", len(g.uses))).Label(fmt.Sprintf("%d uses", len(g.uses))).TextColor(p.muted)
					components.Button(c, "◇", components.ButtonGhost).Label("Bind colors").Padding(0, 5).PopoverMenuButton(bindMenu)
				})
			}
		})
	})
}
