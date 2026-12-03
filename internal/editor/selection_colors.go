package editor

// selection_colors.go: the inspector's Selection colors section. It lists each
// distinct colour used inside the selected layers, with how many places use it,
// and recolours or rebinds every one of those places in a single undo step.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"slices"
	"strconv"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/egoist/mygo/ui"
)

type colorUse struct {
	owner *ble.Expanded
	prop  string // the layer property holding it: fill, stroke or effect
	id    string // stable while the colour changes, so a drag keeps its widget
	raw   any    // the value as stored: a literal or a token reference
	// rewrite returns the property value cur with this colour replaced.
	rewrite func(cur, color any) any
}

type colorGroup struct {
	token string // the bound token's name, empty for a literal colour
	color ui.Color
	uses  []colorUse
}

// selectionColors groups the colours used by the selected layers and
// everything inside them, instance contents included. Hidden layers and
// disabled paints and effects are left out. Groups are ordered by use count,
// then by first appearance.
func (s *canvas) selectionColors(sel []*ble.Expanded) []colorGroup {
	// The inspector asks every frame; the colours change only with the
	// document, its theme or the selection, each of which lays it out again.
	if c := &s.selColors; c.set && c.gen == s.LayoutGen() && slices.Equal(c.sel, sel) {
		return c.groups
	}
	groups := s.gatherSelectionColors(sel)
	s.selColors = selectionColorsCache{set: true, gen: s.LayoutGen(), sel: slices.Clone(sel), groups: groups}
	return groups
}

// selectionColorsCache is selectionColors for the selection sel at layout
// generation gen, once set. Callers must not modify groups.
type selectionColorsCache struct {
	set    bool
	gen    uint64
	sel    []*ble.Expanded
	groups []colorGroup
}

func (s *canvas) gatherSelectionColors(sel []*ble.Expanded) []colorGroup {
	var groups []colorGroup
	index := map[string]int{}
	add := func(u colorUse) {
		theme := s.Doc.ThemeAt(u.owner)
		var key, token string
		col, resolved := render.EvalColor(s.Doc, u.raw, theme)
		if name, bound := ble.VarName(u.raw); bound {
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
	seen := map[*ble.Expanded]bool{}
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		if seen[e] {
			return
		}
		seen[e] = true
		if on, ok := s.Doc.EvalBool(e.Node, "enabled", s.Doc.ThemeAt(e)); ok && !on {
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
func (s *canvas) nodeColorUses(e *ble.Expanded, add func(colorUse)) {
	path := e.Path()
	paints := func(prop string) {
		for i, paint := range ble.FillList(e.Node.Value(prop)) {
			if !ble.PaintEnabled(paint) {
				continue
			}
			use := func(name string, raw any, edit func(list, color any) any) {
				add(colorUse{
					owner: e, prop: prop, raw: raw,
					id:      fmt.Sprintf("%s:%s:%d:%s", path, prop, i, name),
					rewrite: edit,
				})
			}
			m, _ := paint.(map[string]any)
			switch ble.PaintType(paint) {
			case ble.PaintColorType:
				use("", ble.PaintColor(paint), func(list, color any) any { return ble.SetPaintColor(list, i, color) })
			case ble.PaintGradientType:
				stops, _ := m["colors"].([]any)
				for k, item := range stops {
					stop, ok := item.(map[string]any)
					if !ok {
						continue
					}
					use(strconv.Itoa(k), stop["color"], func(list, color any) any {
						return ble.UpdateFill(list, i, func(p map[string]any) {
							p["colors"].([]any)[k].(map[string]any)["color"] = color
						})
					})
				}
			case ble.PaintMeshGradientType:
				for k, raw := range ble.MeshColors(m, ble.ReadMesh(m)) {
					use(strconv.Itoa(k), raw, func(list, color any) any {
						return ble.UpdateFill(list, i, func(p map[string]any) { ble.SetMeshColor(p, k, color) })
					})
				}
			}
		}
	}
	if e.Node.Has("fill") {
		paints("fill")
	}
	if e.Node.Has("stroke") {
		paints("stroke")
	}
	for i, effect := range ble.EffectList(e.Node.Value("effect")) {
		m, _ := effect.(map[string]any)
		if !ble.EffectEnabled(effect) || !ble.IsShadowKind(ble.EffectKind(effect)) || m["color"] == nil {
			continue
		}
		add(colorUse{
			owner: e, prop: "effect", raw: m["color"], id: fmt.Sprintf("%s:effect:%d", path, i),
			rewrite: func(cur, color any) any {
				return ble.UpdateEffect(cur, i, func(m map[string]any) { m["color"] = color })
			},
		})
	}
}

// recolor rewrites every use in one undo step. Uses on the same property are
// applied to one running value, since the layers hold the old values until the
// edit is done.
func (s *canvas) recolor(label string, uses []colorUse, colorFor func(colorUse) any) error {
	type slot struct {
		e    *ble.Expanded
		prop string
	}
	return s.WS.EditSimple(label, func(*ble.Document) {
		next := map[slot]any{}
		var order []slot
		for _, u := range uses {
			k := slot{u.owner, u.prop}
			cur, seen := next[k]
			if !seen {
				cur = u.owner.Node.Value(u.prop)
				order = append(order, k)
			}
			next[k] = u.rewrite(cur, colorFor(u))
		}
		for _, k := range order {
			s.setProp(k.e, k.prop, next[k])
		}
	})
}

func (s *canvas) literalColor(u colorUse) any {
	if col, ok := render.EvalColor(s.Doc, u.raw, s.Doc.ThemeAt(u.owner)); ok {
		return colorHex(col)
	}
	return u.raw
}

// selectionColorsSection lists the colours used in the selection when there
// are several. A literal colour is changed in place, and a token-bound one
// keeps its token until the person unlinks or rebinds it.
func (a *editorApp) selectionColorsSection(c *ui.Context, sel []*ble.Expanded) {
	s := a.cv
	groups := s.selectionColors(sel)
	if len(groups) < 2 {
		return
	}
	p := appPalette(c)
	inspectorSectionSummary(c, "Selection colors", strconv.Itoa(len(groups)), func() {
		ui.Scroll(c.Key("selection-colors")).FillWidth().MaxHeight(240).Gap(8).Children(func() {
			for _, g := range groups {
				id := g.uses[0].id
				label := colorHex(g.color) + " colors"
				if g.token != "" {
					label = "$" + g.token + " colors"
				}
				cell := inspectorCell(c, "selcolor-"+id, colorRowHigh).FillWidth()
				cell.Children(func() {
					if g.token != "" {
						ui.Box(c).Width(18).Height(18).Radius(4).Border(1, p.border).Background(g.color)
						components.Text(c, tokenName(g.token)).Label("Bound colors to $" + g.token).Tooltip("$" + g.token).Grow(1).MinWidth(0).SingleLine()
					} else {
						col := g.color
						ui.ColorWell(c.Key("well"), &col).Label("Recolor " + colorHex(g.color)).Width(18).Height(18).OnChange(func() {
							s.WS.Coalesce("selection-color:" + id)
							hex := colorHex(col)
							a.showError(s.recolor("Set colors", g.uses, func(colorUse) any { return hex }))
						})
						components.Text(c, colorHex(g.color)).Grow(1).MinWidth(0).SingleLine()
					}
					components.Text(c, strconv.Itoa(len(g.uses))).Label(fmt.Sprintf("%d uses", len(g.uses))).FontSize(12).TextColor(p.muted)
					tokenControls(c, s.Doc, cell, label, "color", g.token != "", false,
						func(ref string) { a.showError(s.recolor("Bind colors", g.uses, func(colorUse) any { return ref })) },
						func() { a.showError(s.recolor("Unlink colors", g.uses, s.literalColor)) })
				})
			}
		})
	})
}
