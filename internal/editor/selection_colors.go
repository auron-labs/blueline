package editor

// selection_colors.go: the inspector's Selection colours section. It lists each
// distinct colour used inside the selected layers, with how many places use it,
// and recolours or rebinds every one of those places in a single undo step.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
	color style.Color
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
	themes := s.Doc.NewThemeCache()
	add := func(u colorUse) {
		theme := themes.At(u.owner)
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
		if on, ok := s.Doc.EvalBool(e.Node, "enabled", themes.At(e)); ok && !on {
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
					id:      path + ":" + prop + ":" + strconv.Itoa(i) + ":" + name,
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
		kind := ble.EffectKind(effect)
		hasColor := ble.IsShadowKind(kind) || kind == ble.EffectNoise
		if !ble.EffectEnabled(effect) || !hasColor || m["color"] == nil {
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

func (s *canvas) literalColor(u colorUse) any { return s.detachedColor(u.raw, u.owner) }

// detachedColor is raw as the literal colour it resolves to where e is, or raw
// itself when it does not resolve.
func (s *canvas) detachedColor(raw any, e *ble.Expanded) any {
	if col, ok := render.EvalColor(s.Doc, raw, s.Doc.ThemeAt(e)); ok {
		return colorHex(col)
	}
	return raw
}

// selectionColorsSection lists the colours used in the selection when there
// are several. A literal colour is changed in place, and a token-bound one
// keeps its token until the person unlinks or rebinds it.
func (a *editorApp) selectionColorsSection(sel []*ble.Expanded) {
	s := a.cv
	groups := func() []colorGroup {
		cur := make([]*ble.Expanded, len(sel))
		for i, e := range sel {
			cur[i] = a.fresh(e)
		}
		return s.selectionColors(cur)
	}
	// The section is made again as colours join or leave groups, not as a
	// group's own colour changes, so a colour picker stays open while it is
	// dragged.
	ui.DynamicOn(live(func() string {
		gs := groups()
		if len(gs) < 2 {
			return ""
		}
		var b strings.Builder
		for _, g := range gs {
			fmt.Fprintf(&b, "%s,%s,%d;", g.uses[0].id, g.token, len(g.uses))
		}
		return b.String()
	}), func(structure string) {
		if structure == "" {
			return
		}
		p := palette
		// group is the group a row stands for, found again by its id as the
		// colours change.
		group := func(id string) (colorGroup, bool) {
			for _, g := range groups() {
				if g.uses[0].id == id {
					return g, true
				}
			}
			return colorGroup{}, false
		}
		a.sectionWith("Selection colours", sectionOptions{summary: strconv.Itoa(len(groups())), list: true}, func() {
			ui.ScrollView().Key("selection-colors").Style(style.Width(style.Fill), style.MaxHeight(240), style.Gap(8)).Children(func() {
				for _, g := range groups() {
					id := g.uses[0].id
					token := g.token
					uses := func() []colorUse {
						g, _ := group(id)
						return g.uses
					}
					label := colorHex(g.color) + " colors"
					if token != "" {
						label = "$" + token + " colors"
					}
					cell := inspectorCell("selcolor-"+id, colorRowHigh).Style(style.Width(style.Fill))
					cell.Children(func() {
						if token != "" {
							ui.Box().Style(style.Width(18), style.Height(18), style.Radius(4), style.BorderWidth(1), style.BorderColor(p.border),
								style.Background(live(func() style.Color { g, _ := group(id); return g.color })))
							components.Text(tokenName(token)).Label("Bound colors to $"+token).Tooltip("$"+token).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						} else {
							col := bound(func() style.Color { g, _ := group(id); return g.color }, func(c style.Color) {
								s.WS.Coalesce("selection-color:" + id)
								hex := colorHex(c)
								a.cv.showError(s.recolor("Set colors", uses(), func(colorUse) any { return hex }))
							})
							ui.ColorWell(col).Key("well").Label(live(func() string { g, _ := group(id); return "Recolor " + colorHex(g.color) })).Style(style.Width(18), style.Height(18), style.Padding(0), style.Overflow(style.Clip), style.AlignSelf(style.Center))
							ui.Text(live(func() string { g, _ := group(id); return colorHex(g.color) })).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						}
						components.Text(strconv.Itoa(len(g.uses))).Label(fmt.Sprintf("%d uses", len(g.uses))).Style(style.FontSize(12), style.TextColor(p.muted))
						tokenControls(s.Doc, cell, label, "color", token != "",
							func(ref string) { a.cv.showError(s.recolor("Bind colors", uses(), func(colorUse) any { return ref })) },
							func() { a.cv.showError(s.recolor("Unlink colors", uses(), s.literalColor)) })
					})
				}
			})
		})
	})
}
