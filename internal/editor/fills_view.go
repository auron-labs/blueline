package editor

// fills_view.go: the inspector's Fill and Stroke sections. Each paint is one
// row, whose choices open beside the panel; a layer's fills are listed top-most
// first. Each change is one undo step.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/textfmt"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// hasFillList reports whether the layer's fill is edited as a list; notes and
// icons use their fill as a single ink colour.
func hasFillList(e *ble.Expanded) bool {
	switch e.Node.Type {
	case "note", "icon":
		return false
	}
	return true
}

// meshGridMax is the largest grid the inspector sets; files may hold bigger ones.
const meshGridMax = 8

// paintChoices are the fill types the inspector can create, as the popover
// orders them; short is what its segment shows.
var paintChoices = []struct{ kind, label, short string }{
	{ble.PaintColorType, "Solid", "Solid"}, {ble.PaintGradientType, "Gradient", "Gradient"}, {ble.PaintImageType, "Image", "Image"}, {ble.PaintMeshGradientType, "Mesh gradient", "Mesh"},
}

var otherPaintNames = map[string]string{ble.PaintShaderType: "Shader"}

func paintLabel(paint any) string {
	t := ble.PaintType(paint)
	if t == ble.PaintGradientType {
		kind, _ := paint.(map[string]any)["gradientType"].(string)
		switch kind {
		case "radial":
			return "Radial gradient"
		case "angular":
			return "Angular gradient"
		}
		return "Linear gradient"
	}
	if t == ble.PaintColorType {
		if color, ok := ble.PaintColor(paint).(string); ok {
			return color
		}
	}
	for _, choice := range paintChoices {
		if choice.kind == t {
			return choice.label
		}
	}
	if name, ok := otherPaintNames[t]; ok {
		return name
	}
	return t
}

// blendLabels name ble.BlendModes for people.
var blendLabels = map[string]string{
	"normal": "Normal", "darken": "Darken", "multiply": "Multiply", "linearBurn": "Linear burn", "colorBurn": "Color burn",
	"light": "Lighten", "screen": "Screen", "linearDodge": "Linear dodge", "colorDodge": "Color dodge",
	"overlay": "Overlay", "softLight": "Soft light", "hardLight": "Hard light",
	"difference": "Difference", "exclusion": "Exclusion",
	"hue": "Hue", "saturation": "Saturation", "color": "Color", "luminosity": "Luminosity",
}

// fillStructure is what the Fill section is built around: the chosen fill and
// the kind, state and token binding of each fill. Edits to values leave it
// alone, so a field keeps the focus while it is typed in; the fields follow the
// layer through bindings.
type fillStructure struct {
	focus int
	rows  string
}

func (a *editorApp) fillStructure(e *ble.Expanded) fillStructure {
	s := a.cv
	e = a.fresh(e)
	s.fillFocusFor(e)
	var rows strings.Builder
	for _, paint := range ble.FillList(e.Node.Value("fill")) {
		fmt.Fprintf(&rows, "%s,%t,%t;", ble.PaintType(paint), ble.PaintEnabled(paint), fillBound(paint))
	}
	return fillStructure{focus: s.fillFocus.index, rows: rows.String()}
}

// fillBound reports whether a fill is a colour bound to a token.
func fillBound(paint any) bool {
	_, bound := ble.VarName(ble.PaintColor(paint))
	return bound && ble.PaintType(paint) == ble.PaintColorType
}

// fillPaint is fill i of e as the design has it now, nil once it is gone.
func (a *editorApp) fillPaint(e *ble.Expanded, i int) any {
	return entryAt(ble.FillList(a.fresh(e).Node.Value("fill")), i)
}

// fillSection is the layer's fills; an icon has a single ink colour, and a
// note's colours are with its text.
func (a *editorApp) fillSection(e *ble.Expanded) {
	switch {
	case hasFillList(e):
		a.fillListSection(e)
	case e.Node.Type == "icon":
		a.colorPaintSection(e, "fill", "Fill", nil)
	}
}

func (a *editorApp) fillListSection(e *ble.Expanded) {
	o := sectionOptions{
		empty:  func() bool { return len(ble.FillList(a.fresh(e).Node.Value("fill"))) == 0 },
		action: func() { a.addFillButton(e) },
	}
	sectionWith("Fill", o, func() {
		open := a.paintOpen(e, "fill")
		structure := func() fillStructure { return a.fillStructure(e) }
		list := ui.Column().Key("fills-"+e.Path()).Style(style.Width(style.Fill), style.Gap(8))
		// The rows also follow the names of bound tokens, for their tooltips.
		rows := func() [2]any {
			var names strings.Builder
			for _, paint := range ble.FillList(a.fresh(e).Node.Value("fill")) {
				if fillBound(paint) {
					names.WriteString(paintName(paint) + ";")
				}
			}
			return [2]any{structure(), names.String()}
		}
		list.Children(func() {
			ui.DynamicOn(live(rows), func([2]any) {
				n := len(ble.FillList(a.fresh(e).Node.Value("fill")))
				for i := n - 1; i >= 0; i-- {
					a.fillRow(e, n, i, open)
				}
			})
		})
		paintPopover(list, open, func() {
			ui.DynamicOn(live(structure), func(st fillStructure) {
				if st.focus < len(ble.FillList(a.fresh(e).Node.Value("fill"))) {
					a.fillChoices(e, st.focus)
				}
			})
		})
	})
}

// addFillButton is the section header's button for a new fill, above the
// others.
func (a *editorApp) addFillButton(e *ble.Expanded) {
	s := a.cv
	components.IconButton(lucide.Plus(), "Add fill", components.IconButtonCompact).Style(style.TextColor(appPalette().tertiary)).OnClick(func() {
		e := a.fresh(e)
		s.fillFocus.index = len(ble.FillList(e.Node.Value("fill")))
		s.setFill(e, "Add fill", ble.AddFill(e.Node.Value("fill"), ble.DefaultFillColor))
	})
}

// paintName is what a fill row calls its paint: the token a colour is bound to,
// else its value or kind.
func paintName(paint any) string {
	if ble.PaintType(paint) == ble.PaintColorType {
		if name, bound := ble.VarName(ble.PaintColor(paint)); bound {
			return tokenName(name)
		}
	}
	return paintLabel(paint)
}

// fillRow is fill i of n. Choosing it opens its choices, and shows its handles
// on the canvas.
func (a *editorApp) fillRow(e *ble.Expanded, n, i int, open *ui.Signal[bool]) {
	s := a.cv
	row := paintRow{
		key:   fmt.Sprintf("fill-%s-%d", e.Path(), i),
		name:  fmt.Sprintf("fill %d", i+1),
		paint: func() any { return a.fillPaint(e, i) },
		// With one fill there is nothing to tell apart until its choices show.
		chosen: func() bool { return s.fillFocus.index == i && (open.Get() || n > 1) },
		pick: func() {
			if s.fillFocus.path == e.Path() && s.fillFocus.index == i {
				open.Set(!open.Peek())
				return
			}
			s.fillFocus = listFocus{path: e.Path(), index: i}
			s.crop.on = false
			open.Set(true)
		},
		toggle: func() {
			e := a.fresh(e)
			s.setFill(e, "Toggle fill", ble.SetPaintEnabled(e.Node.Value("fill"), i, !ble.PaintEnabled(a.fillPaint(e, i))))
		},
		remove: func() {
			e := a.fresh(e)
			open.Set(false)
			s.fillFocus.removing(i, n)
			s.setFill(e, "Remove fill", ble.RemoveFill(e.Node.Value("fill"), i))
		},
	}
	if n > 1 {
		move := func(to int) {
			e := a.fresh(e)
			s.fillFocus.index = to
			s.setFill(e, "Reorder fills", ble.MoveFill(e.Node.Value("fill"), i, to))
		}
		row.reorder = func() {
			components.IconButton(lucide.ChevronUp(), fmt.Sprintf("Raise fill %d", i+1), components.IconButtonCompact).Disabled(i == n-1).OnClick(func() { move(i + 1) })
			components.IconButton(lucide.ChevronDown(), fmt.Sprintf("Lower fill %d", i+1), components.IconButtonCompact).Disabled(i == 0).OnClick(func() { move(i - 1) })
		}
	}
	a.paintRowView(e, row)
}

// strokeSection is the stroke's colour, width and position.
func (a *editorApp) strokeSection(e *ble.Expanded) {
	a.colorPaintSection(e, "stroke", "Stroke", func() { a.strokeGeometry(e) })
}

// colorPaintSection is a section for a property painted with one colour, with
// below under its row.
func (a *editorApp) colorPaintSection(e *ble.Expanded, property, title string, below func()) {
	s := a.cv
	name := strings.ToLower(title)
	value := func() any { return a.fresh(e).Node.Value(property) }
	paint := func() any {
		if list := ble.FillList(value()); len(list) > 0 {
			return list[0]
		}
		return nil
	}
	none := func() bool { return paint() == nil }
	add := func() {
		e := a.fresh(e)
		a.showError(s.editProps("Add "+name, func() {
			s.setProp(e, property, "#000000")
			if property == "stroke" && !e.Node.Has("strokeWidth") {
				s.setProp(e, "strokeWidth", 1.0)
			}
		}))
	}
	o := sectionOptions{empty: none, action: func() {
		ui.Show(live(none), func() {
			components.IconButton(lucide.Plus(), "Add "+name, components.IconButtonCompact).Style(style.TextColor(appPalette().tertiary)).OnClick(add)
		})
	}}
	sectionWith(title, o, func() {
		open := a.paintOpen(e, property)
		cell := ui.Column().Key(property + "-paint-" + e.Path()).Style(style.Width(style.Fill))
		cell.Children(func() {
			type state struct {
				bound, enabled bool
				token          string // named by the row's tooltip
			}
			current := func() state {
				st := state{bound: fillBound(paint()), enabled: ble.PaintEnabled(paint())}
				if st.bound {
					st.token = paintName(paint())
				}
				return st
			}
			ui.DynamicOn(live(current), func(state) {
				row := paintRow{
					key:    property + "-" + e.Path(),
					name:   name,
					paint:  paint,
					chosen: open.Get,
					pick:   func() { open.Set(!open.Peek()) },
					remove: func() {
						open.Set(false)
						s.setListProp(a.fresh(e), property, "Remove "+name, ble.RemoveFill(value(), 0))
					},
				}
				// An icon's ink is drawn whether or not its paint is enabled.
				if e.Node.Type != "icon" || property != "fill" {
					row.toggle = func() {
						s.setListProp(a.fresh(e), property, "Toggle "+name, ble.SetPaintEnabled(value(), 0, !ble.PaintEnabled(paint())))
					}
				}
				a.paintRowView(e, row)
			})
		})
		paintPopover(cell, open, func() { a.colorPaintChoices(e, property, title) })
		if below != nil {
			below()
		}
	})
}

// paintRow is what one paint's row shows and does. name completes the
// accessible names of its buttons; toggle is nil when the paint cannot be
// hidden.
type paintRow struct {
	key, name            string
	paint                func() any
	chosen               func() bool // outlines the row
	pick, toggle, remove func()
	reorder              func() // buttons over the row, nil when the paint cannot move
}

// paintRowView is a paint's swatch, token or value and opacity, with its
// visibility and removal.
func (a *editorApp) paintRowView(e *ble.Expanded, row paintRow) {
	p := appPalette()
	current := row.paint()
	enabled := ble.PaintEnabled(current)
	bound := fillBound(current)
	cell := inspectorCell(row.key, colorRowHigh).Style(style.Width(style.Fill), style.Padding(0, 4, 0, 8), style.Gap(4), style.Dynamic(live(func() style.Attr {
		if row.chosen() {
			return style.BorderColor(p.accent)
		}
		return style.Of()
	})))
	cell.Children(func() {
		pick := components.Button("", components.ButtonGhost).Label(live(func() string { return "Select " + row.name + ", " + paintLabel(row.paint()) })).Style(style.Grow(1), style.MinWidth(0), style.Padding(0), style.Height(colorRowHigh-2))
		pick.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				a.paintSwatch(e, row.paint)
				if bound {
					tokenIcon()
				}
				text := ui.Text(live(func() string { return paintName(row.paint()) })).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				if bound {
					text.Style(style.Font(monoFont), style.FontSize(12)).Tooltip(paintLabel(current))
				}
				ui.Text(live(func() string { return a.paintOpacity(e, row.paint()) })).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			})
		})
		if !enabled {
			pick.Style(style.Opacity(0.5))
		}
		pick.OnClick(row.pick)
		if row.toggle != nil {
			eye, label := lucide.Eye(), "Hide "+row.name
			if !enabled {
				eye, label = lucide.EyeOff(), "Show "+row.name
			}
			components.IconButton(eye, label, components.IconButtonCompact).Style(style.TextColor(p.muted)).OnClick(row.toggle)
		}
		components.IconButton(lucide.Minus(), "Remove "+row.name, components.IconButtonCompact).Style(style.TextColor(p.muted)).OnClick(row.remove)
		if row.reorder != nil {
			// Beside the two buttons that always show.
			rowActions(cell, 52, row.reorder)
		}
	})
}

// paintOpacity is a paint's opacity as a percentage: a solid colour's alpha,
// and "" when it has none to show.
func (a *editorApp) paintOpacity(e *ble.Expanded, paint any) string {
	opacity, ok := ble.PaintOpacity(paint)
	if ble.PaintType(paint) == ble.PaintColorType {
		var color style.Color
		color, ok = render.EvalColor(a.cv.Doc, ble.PaintColor(paint), a.cv.Doc.ThemeAt(a.fresh(e)))
		opacity = float64(color.A) / 255
	}
	if !ok {
		return ""
	}
	return textfmt.Percent(opacity)
}

// paintSwatch previews a fill, following it as it is edited.
func (a *editorApp) paintSwatch(e *ble.Expanded, paint func() any) {
	s := a.cv
	ui.Box().Style(style.Width(18), style.Height(18), style.Radius(4), style.BorderWidth(1), style.BorderColor(appPalette().border),
		style.Dynamic(live(func() style.Attr {
			theme := s.Doc.ThemeAt(a.fresh(e))
			paint := paint()
			switch ble.PaintType(paint) {
			case ble.PaintColorType:
				if color, ok := render.EvalColor(s.Doc, ble.PaintColor(paint), theme); ok {
					return style.Background(color)
				}
			case ble.PaintGradientType:
				m, _ := paint.(map[string]any)
				var stops []ui.GradientStop
				for _, stop := range gradientStops(m) {
					if color, ok := render.EvalColor(s.Doc, stop["color"], theme); ok {
						pos, _ := ble.Number(stop["position"])
						stops = append(stops, ui.GradientStop{Color: color, At: float32(pos)})
					}
				}
				if len(stops) > 0 {
					return ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: stops})
				}
			case ble.PaintMeshGradientType:
				m, _ := paint.(map[string]any)
				spec := ble.ReadMesh(m)
				var stops []ui.GradientStop
				for i, raw := range ble.MeshColors(m, spec) {
					if color, ok := render.EvalColor(s.Doc, raw, theme); ok && i < spec.Columns {
						stops = append(stops, ui.GradientStop{Color: color, At: float32(i) / float32(max(spec.Columns-1, 1))})
					}
				}
				if len(stops) > 1 {
					return ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: stops})
				}
			default:
				return style.Background(style.RGBA(160, 160, 170, 0.35))
			}
			return style.Of()
		})))
}

func gradientStops(paint map[string]any) []map[string]any {
	list, _ := paint["colors"].([]any)
	stops := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if stop, ok := item.(map[string]any); ok {
			stops = append(stops, stop)
		}
	}
	return stops
}
