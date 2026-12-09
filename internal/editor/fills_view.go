package editor

// fills_view.go: the inspector's Fill section. It lists every fill of a layer,
// top-most first, and edits the chosen one: its type, opacity, colour or
// gradient stops, or image and crop. Each change is one undo step.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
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

// paintChoices are the fill types the inspector can create, in menu order.
var paintChoices = []struct{ kind, label string }{
	{ble.PaintColorType, "Solid"}, {ble.PaintGradientType, "Gradient"}, {ble.PaintMeshGradientType, "Mesh gradient"}, {ble.PaintImageType, "Image"},
}

var otherPaintNames = map[string]string{"shader": "Shader"}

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

// blendLabels name ble.BlendModes for people, in the same order.
var blendLabels = []string{
	"Normal", "Darken", "Multiply", "Linear burn", "Color burn",
	"Lighten", "Screen", "Linear dodge", "Color dodge",
	"Overlay", "Soft light", "Hard light",
	"Difference", "Exclusion",
	"Hue", "Saturation", "Color", "Luminosity",
}

// fillStructure is what the Fill section is built around: the chosen fill, the
// kind, state and token binding of each fill, and what the chosen one's
// details are made of. Edits to values leave it alone, so a field keeps the
// focus while it is typed in; the fields follow the layer through bindings.
type fillStructure struct {
	focus         int
	rows, details string
}

func (a *editorApp) fillStructure(e *ble.Expanded) fillStructure {
	s := a.cv
	e = a.fresh(e)
	s.fillFocusFor(e)
	fills := ble.FillList(e.Node.Value("fill"))
	var rows strings.Builder
	for _, paint := range fills {
		fmt.Fprintf(&rows, "%s,%t,%t;", ble.PaintType(paint), ble.PaintEnabled(paint), fillBound(paint))
	}
	details := ""
	if len(fills) > 0 {
		_, hasOpacity := ble.PaintOpacity(fills[s.fillFocus.index])
		details = fmt.Sprintf("%s,%t", ble.PaintType(fills[s.fillFocus.index]), hasOpacity)
	}
	return fillStructure{focus: s.fillFocus.index, rows: rows.String(), details: details}
}

// fillBound reports whether a fill is a colour bound to a token.
func fillBound(paint any) bool {
	_, bound := ble.VarName(ble.PaintColor(paint))
	return bound && ble.PaintType(paint) == ble.PaintColorType
}

// fillPaint is fill i of e as the design has it now, nil once it is gone.
func (a *editorApp) fillPaint(e *ble.Expanded, i int) any {
	fills := ble.FillList(a.fresh(e).Node.Value("fill"))
	if i >= len(fills) {
		return nil
	}
	return fills[i]
}

func (a *editorApp) fillSection(e *ble.Expanded) {
	ui.Column().Key("fills-"+e.Path()).Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		ui.DynamicOn(live(func() fillStructure { return a.fillStructure(e) }), func(st fillStructure) {
			fills := ble.FillList(a.fresh(e).Node.Value("fill"))
			if len(fills) == 0 {
				components.Text("No fill").Style(style.TextColor(appPalette().muted))
			}
			for i := len(fills) - 1; i >= 0; i-- {
				a.fillRow(e, len(fills), i, st.focus)
			}
			if len(fills) > 0 {
				a.fillDetail(e, st.focus)
			}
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
		s.setFill(e, "Add fill", ble.AddFill(e.Node.Value("fill"), "#D9D9D9"))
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

func (a *editorApp) fillRow(e *ble.Expanded, n, i, focus int) {
	s := a.cv
	p := appPalette()
	paint := func() any { return a.fillPaint(e, i) }
	current := paint()
	enabled := ble.PaintEnabled(current)
	bound := fillBound(current)
	key := fmt.Sprintf("fill-%s-%d", e.Path(), i)
	var cell ui.Element
	if bound {
		cell = lockedCell(key, colorRowHigh)
	} else {
		cell = inspectorCell(key, colorRowHigh)
	}
	cell.Style(style.Width(style.Fill), style.Padding(0, 8), style.Gap(4))
	if i == focus {
		cell.Style(style.BorderWidth(1), style.BorderColor(p.accent))
	}
	cell.Children(func() {
		pick := components.Button("", components.ButtonGhost).Label(live(func() string { return fmt.Sprintf("Select fill %d, %s", i+1, paintLabel(paint())) })).Style(style.Grow(1), style.MinWidth(0), style.Padding(0), style.Height(colorRowHigh-2))
		pick.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				a.paintSwatch(e, paint)
				ui.Text(live(func() string { return paintName(paint()) })).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				if _, ok := ble.PaintOpacity(current); ok {
					ui.Text(live(func() string { opacity, _ := ble.PaintOpacity(paint()); return formatNumber(opacity*100) + "%" })).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
				}
				if bound {
					components.Text("Fill").Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
					lockIcon()
				}
			})
		})
		if !enabled {
			pick.Style(style.Opacity(0.5))
		}
		pick.OnClick(func() {
			s.fillFocus = fillFocus{path: e.Path(), index: i}
			s.crop.on = false
		})
		rowActions(cell, 0, func() {
			eye, label := lucide.Eye(), fmt.Sprintf("Hide fill %d", i+1)
			if !enabled {
				eye, label = lucide.EyeOff(), fmt.Sprintf("Show fill %d", i+1)
			}
			components.IconButton(eye, label, components.IconButtonCompact).OnClick(func() {
				e := a.fresh(e)
				s.setFill(e, "Toggle fill", ble.SetPaintEnabled(e.Node.Value("fill"), i, !ble.PaintEnabled(a.fillPaint(e, i))))
			})
			components.IconButton(lucide.ChevronUp(), fmt.Sprintf("Raise fill %d", i+1), components.IconButtonCompact).Disabled(i == n-1).OnClick(func() {
				e := a.fresh(e)
				s.fillFocus.index = i + 1
				s.setFill(e, "Reorder fills", ble.MoveFill(e.Node.Value("fill"), i, i+1))
			})
			components.IconButton(lucide.ChevronDown(), fmt.Sprintf("Lower fill %d", i+1), components.IconButtonCompact).Disabled(i == 0).OnClick(func() {
				e := a.fresh(e)
				s.fillFocus.index = i - 1
				s.setFill(e, "Reorder fills", ble.MoveFill(e.Node.Value("fill"), i, i-1))
			})
			components.IconButton(lucide.X(), fmt.Sprintf("Remove fill %d", i+1), components.IconButtonCompact).OnClick(func() {
				e := a.fresh(e)
				if i < s.fillFocus.index {
					s.fillFocus.index--
				}
				s.fillFocus.index = max(0, min(s.fillFocus.index, n-2))
				s.setFill(e, "Remove fill", ble.RemoveFill(e.Node.Value("fill"), i))
			})
		})
	})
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

func (a *editorApp) fillDetail(e *ble.Expanded, i int) {
	s := a.cv
	value := func() any { return a.fresh(e).Node.Value("fill") }
	paint := func() any { return a.fillPaint(e, i) }
	paintMap := func() map[string]any { m, _ := paint().(map[string]any); return m }
	kind := ble.PaintType(paint())
	key := fmt.Sprintf("%s-%d", e.Path(), i)
	edit := func(label string, next any) { s.setFill(a.fresh(e), label, next) }
	// typed edits to one field merge into a single undo step
	typed := func(label string, next any) {
		s.WS.Coalesce("fill:" + label + ":" + key)
		edit(label, next)
	}

	ui.Column().Key("fill-detail-"+key).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		if otherPaintNames[kind] == "" {
			labels := make([]string, len(paintChoices))
			for n, choice := range paintChoices {
				labels[n] = choice.label
			}
			current := bound(func() string {
				for _, choice := range paintChoices {
					if choice.kind == ble.PaintType(paint()) {
						return choice.label
					}
				}
				return ""
			}, func(label string) {
				for _, choice := range paintChoices {
					if choice.label == label && choice.kind != ble.PaintType(paint()) {
						s.crop.on = false
						edit("Change fill type", ble.ReplaceFill(value(), i, ble.ConvertPaint(paint(), choice.kind)))
					}
				}
			})
			ui.Select(current, labels).Key("fill-type-"+key).Label("Fill type").Style(style.Width(style.Fill), style.Height(cellHeight), style.Background(appPalette().bg))
		} else {
			components.Text(paintLabel(paint()) + " fill").Style(style.TextColor(appPalette().muted))
		}

		if _, ok := ble.PaintOpacity(paint()); ok {
			fieldRow(func() {
				numberCell("fill-opacity-"+key, "Opacity", func() float64 { opacity, _ := ble.PaintOpacity(paint()); return opacity * 100 },
					func(percent float64) { typed("Set fill opacity", ble.SetPaintOpacity(value(), i, percent/100)) },
					numberOptions{Name: "Fill opacity", Suffix: "%", Hi: 100, Step: 5}, nil)
			})
		}

		blend := bound(func() string {
			return blendLabels[max(0, slices.Index(ble.BlendModes, ble.PaintBlendMode(paint())))]
		}, func(label string) {
			edit("Set blend mode", ble.SetPaintBlendMode(value(), i, ble.BlendModes[slices.Index(blendLabels, label)]))
		})
		ui.Select(blend, blendLabels).Key("fill-blend-"+key).Label("Blend mode").Style(style.Width(style.Fill), style.Height(cellHeight), style.Background(appPalette().bg))

		switch kind {
		case ble.PaintColorType:
			a.paintColorField(e, "fill-color-"+key, "Color", func() any { return ble.PaintColor(paint()) }, func(v any) {
				edit("Set fill color", ble.SetPaintColor(value(), i, v))
			})
		case ble.PaintGradientType:
			a.gradientDetail(e, key, value, i, paintMap, edit, typed)
		case ble.PaintMeshGradientType:
			a.meshDetail(e, key, value, i, paintMap, edit)
		case ble.PaintImageType:
			a.imageDetail(e, key, value, i, paintMap, edit, typed)
		}
	})
}

func (a *editorApp) gradientDetail(e *ble.Expanded, key string, value func() any, i int, paint func() map[string]any, edit, typed func(string, any)) {
	gradientType := bound(func() string { return ble.ReadGradient(paint()).Type }, func(v string) {
		edit("Set gradient type", ble.UpdateFill(value(), i, func(p map[string]any) { p["gradientType"] = v }))
	})
	ui.Select(gradientType, []string{"linear", "radial", "angular"}).Key("gradient-type-" + key).Label("Gradient type").Style(style.Width(style.Fill))
	angle := bound(func() float64 { return ble.ReadGradient(paint()).Rotation }, func(v float64) {
		typed("Set gradient angle", ble.UpdateFill(value(), i, func(p map[string]any) {
			next := ble.ReadGradient(p)
			next.Rotation = v
			ble.WriteGradient(p, next)
		}))
	})
	ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
		components.Text("Angle").Style(style.Grow(1))
		components.NumberInput(angle, 0, 360, 15).Key("gradient-angle-" + key).Style(style.Width(88)).Label("Gradient angle")
	})
	ui.DynamicOn(live(func() int { return len(gradientStops(paint())) }), func(n int) {
		for k := range n {
			a.stopRow(e, key, value, i, k, n, paint, edit, typed)
		}
	})
	components.Button("Add stop", components.ButtonSecondary).Style(style.Width(style.Fill)).OnClick(func() {
		stops := gradientStops(paint())
		edit("Add gradient stop", ble.UpdateFill(value(), i, func(p map[string]any) {
			list, _ := p["colors"].([]any)
			color := any("#FFFFFF")
			if n := len(stops); n > 0 {
				color = stops[n-1]["color"]
			}
			p["colors"] = append(list, map[string]any{"color": color, "position": 0.5})
		}))
	})
}

func (a *editorApp) stopRow(e *ble.Expanded, key string, value func() any, i, k, n int, paint func() map[string]any, edit, typed func(string, any)) {
	stop := func() map[string]any {
		if stops := gradientStops(paint()); k < len(stops) {
			return stops[k]
		}
		return nil
	}
	setStop := func(change func(stop map[string]any)) any {
		return ble.UpdateFill(value(), i, func(p map[string]any) {
			list, _ := p["colors"].([]any)
			change(list[k].(map[string]any))
		})
	}
	position := bound(func() float64 { v, _ := ble.Number(stop()["position"]); return v }, func(v float64) {
		typed("Move gradient stop", setStop(func(stop map[string]any) { stop["position"] = v }))
	})
	ui.Row().Key(fmt.Sprintf("stop-%s-%d", key, k)).Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Children(func() {
		a.paintColorField(e, fmt.Sprintf("stop-color-%s-%d", key, k), fmt.Sprintf("Stop %d", k+1), func() any { return stop()["color"] }, func(v any) {
			edit("Set gradient stop color", setStop(func(stop map[string]any) { stop["color"] = v }))
		})
		components.NumberInput(position, 0, 1, 0.05).Key(fmt.Sprintf("stop-pos-%s-%d", key, k)).Style(style.Width(72)).Label(fmt.Sprintf("Stop %d position", k+1))
		components.IconButton(lucide.X(), fmt.Sprintf("Remove stop %d", k+1), components.IconButtonCompact).Disabled(n <= 2).OnClick(func() {
			edit("Remove gradient stop", ble.UpdateFill(value(), i, func(p map[string]any) {
				list, _ := p["colors"].([]any)
				p["colors"] = append(list[:k:k], list[k+1:]...)
			}))
		})
	})
}

// meshDetail edits a mesh gradient: its grid size and each vertex's colour.
// Vertices are moved on the canvas.
func (a *editorApp) meshDetail(e *ble.Expanded, key string, value func() any, i int, paint func() map[string]any, edit func(string, any)) {
	resize := func(columns, rows int) {
		edit("Resize mesh gradient", ble.UpdateFill(value(), i, func(p map[string]any) { ble.ResizeMesh(p, columns, rows) }))
	}
	columns := bound(func() float64 { return float64(ble.ReadMesh(paint()).Columns) }, func(v float64) { resize(int(v), ble.ReadMesh(paint()).Rows) })
	rows := bound(func() float64 { return float64(ble.ReadMesh(paint()).Rows) }, func(v float64) { resize(ble.ReadMesh(paint()).Columns, int(v)) })
	ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
		components.Text("Columns").Style(style.Grow(1))
		components.NumberInput(columns, 2, meshGridMax, 1).Key("mesh-columns-" + key).Style(style.Width(72)).Label("Mesh columns")
	})
	ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
		components.Text("Rows").Style(style.Grow(1))
		components.NumberInput(rows, 2, meshGridMax, 1).Key("mesh-rows-" + key).Style(style.Width(72)).Label("Mesh rows")
	})
	vertices := func() []any { m := paint(); return ble.MeshColors(m, ble.ReadMesh(m)) }
	ui.DynamicOn(live(func() [2]int { spec := ble.ReadMesh(paint()); return [2]int{spec.Columns, spec.Rows} }), func(grid [2]int) {
		for k := range vertices() {
			label := fmt.Sprintf("Vertex %d, %d", k%grid[0]+1, k/grid[0]+1)
			a.paintColorField(e, fmt.Sprintf("mesh-color-%s-%d", key, k), label, func() any { return vertices()[k] }, func(v any) {
				edit("Set mesh vertex color", ble.UpdateFill(value(), i, func(p map[string]any) { ble.SetMeshColor(p, k, v) }))
			})
		}
	})
}

func (a *editorApp) imageDetail(e *ble.Expanded, key string, value func() any, i int, paint func() map[string]any, edit, typed func(string, any)) {
	s := a.cv
	url := bound(func() string { u, _ := paint()["url"].(string); return u }, func(v string) {
		typed("Set image", ble.UpdateFill(value(), i, func(p map[string]any) { p["url"] = v }))
	})
	ui.TextInput(url).Placeholder("Image path").Key("image-url-" + key).Label("Image path").Style(style.Width(style.Fill))
	components.Button("Choose image…", components.ButtonSecondary).Style(style.Width(style.Fill)).OnClick(func() {
		go func() {
			defer errorreport.RecoverAndRepanicWithTags("editorApp.imageDetail", "editor")
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose image", Filters: []mygo.FileFilter{{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}}}})
			if err != nil || len(paths) == 0 {
				return
			}
			update(a.win, func() {
				if err := s.setFillImage(a.fresh(e), i, paths[0]); err != nil {
					reportError(err)
				}
			})
		}()
	})
	mode := bound(func() string {
		if m, _ := paint()["mode"].(string); m != "" {
			return m
		}
		return "cover"
	}, func(v string) {
		edit("Set image fit", ble.UpdateFill(value(), i, func(p map[string]any) { p["mode"] = v }))
	})
	ui.Select(mode, []string{"cover", "contain", "stretch"}).Key("image-mode-" + key).Label("Image fit").Style(style.Width(style.Fill))
	type cropState struct{ cropped, active bool }
	ui.DynamicOn(live(func() cropState { _, cropped := paint()["transform"]; return cropState{cropped, s.crop.active()} }), func(st cropState) {
		if st.active {
			components.Text("Drag the image to move it, or a corner to scale it.").Style(style.TextColor(appPalette().muted))
			components.Button("Done", components.ButtonPrimary).Style(style.Width(style.Fill)).OnClick(func() { s.crop.on = false })
		} else {
			components.Button("Crop", components.ButtonSecondary).Style(style.Width(style.Fill)).OnClick(func() { s.crop.on = true })
		}
		if st.cropped {
			components.Button("Reset crop", components.ButtonGhost).Style(style.Width(style.Fill)).OnClick(func() {
				edit("Reset crop", ble.UpdateFill(value(), i, func(p map[string]any) { delete(p, "transform") }))
			})
		}
	})
}

// setFillImage points image fill i at a file, stored with the document.
func (s *canvas) setFillImage(e *ble.Expanded, i int, src string) error {
	url, _, err := s.StoreImageFile(src)
	if err != nil {
		return err
	}
	s.setFill(e, "Set image", ble.UpdateFill(e.Node.Value("fill"), i, func(p map[string]any) {
		p["url"] = url
		delete(p, "transform")
	}))
	return nil
}

// paintColorField edits a colour value that may be bound to a token, in the
// same way as the inspector's other colour fields.
// Typing merges into one undo step; binding and unlinking are steps of their own.
func (a *editorApp) paintColorField(e *ble.Expanded, key, label string, raw func() any, set func(any)) {
	ui.Column().Key(key).Style(style.Grow(1), style.MinWidth(0)).Children(func() {
		a.colorRow(e, key, label, raw, set, nil, nil)
	})
}
