package editor

// fills_view.go: the inspector's Fill section. It lists every fill of a layer,
// top-most first, and edits the chosen one: its type, opacity, colour or
// gradient stops, or image and crop. Each change is one undo step.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"fmt"
	"slices"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

func (a *editorApp) fillSection(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	s.fillFocusFor(e)
	fills := ble.FillList(e.Node.Value("fill"))
	ui.Column(c.Key("fills-" + e.Path())).FillWidth().Gap(12).Children(func() {
		if len(fills) == 0 {
			components.Text(c, "No fill").TextColor(appPalette(c).muted)
		}
		for i := len(fills) - 1; i >= 0; i-- {
			a.fillRow(c, e, fills, i)
		}
		if len(fills) > 0 {
			a.fillDetail(c, e, s.fillFocus.index)
		}
	})
}

// addFillButton is the section header's button for a new fill, above the
// others.
func (a *editorApp) addFillButton(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	components.IconButton(c, lucide.Plus(), "Add fill", components.IconButtonCompact).TextColor(appPalette(c).tertiary).OnClick(func() {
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

func (a *editorApp) fillRow(c *ui.Context, e *ble.Expanded, fills []any, i int) {
	s := a.cv
	p := appPalette(c)
	paint := fills[i]
	enabled := ble.PaintEnabled(paint)
	_, bound := ble.VarName(ble.PaintColor(paint))
	bound = bound && ble.PaintType(paint) == ble.PaintColorType
	key := fmt.Sprintf("fill-%s-%d", e.Path(), i)
	var cell ui.Element
	if bound {
		cell = lockedCell(c, key, colorRowHigh)
	} else {
		cell = inspectorCell(c, key, colorRowHigh)
	}
	cell.FillWidth().Padding(0, 8).Gap(4)
	if i == s.fillFocus.index {
		cell.Border(1, p.accent)
	}
	cell.Children(func() {
		pick := components.Button(c, "", components.ButtonGhost).Label(fmt.Sprintf("Select fill %d, %s", i+1, paintLabel(paint))).Grow(1).MinWidth(0).Padding(0).Height(colorRowHigh - 2)
		pick.Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				a.paintSwatch(c, e, paint)
				components.Text(c, paintName(paint)).Grow(1).MinWidth(0).SingleLine()
				if opacity, ok := ble.PaintOpacity(paint); ok {
					components.Text(c, formatNumber(opacity*100)+"%").FontSize(12).TextColor(p.muted).SingleLine()
				}
				if bound {
					components.Text(c, "Fill").FontSize(12).TextColor(p.muted).SingleLine()
					lockIcon(c)
				}
			})
		})
		if !enabled {
			pick.Opacity(0.5)
		}
		if pick.Clicked() {
			s.fillFocus = fillFocus{path: e.Path(), index: i}
			s.crop.on = false
		}
		rowActions(c, cell, 0, func() {
			eye, label := lucide.Eye(), fmt.Sprintf("Hide fill %d", i+1)
			if !enabled {
				eye, label = lucide.EyeOff(), fmt.Sprintf("Show fill %d", i+1)
			}
			components.IconButton(c, eye, label, components.IconButtonCompact).OnClick(func() {
				s.setFill(e, "Toggle fill", ble.SetPaintEnabled(e.Node.Value("fill"), i, !enabled))
			})
			components.IconButton(c, lucide.ChevronUp(), fmt.Sprintf("Raise fill %d", i+1), components.IconButtonCompact).Disabled(i == len(fills)-1).OnClick(func() {
				s.fillFocus.index = i + 1
				s.setFill(e, "Reorder fills", ble.MoveFill(e.Node.Value("fill"), i, i+1))
			})
			components.IconButton(c, lucide.ChevronDown(), fmt.Sprintf("Lower fill %d", i+1), components.IconButtonCompact).Disabled(i == 0).OnClick(func() {
				s.fillFocus.index = i - 1
				s.setFill(e, "Reorder fills", ble.MoveFill(e.Node.Value("fill"), i, i-1))
			})
			components.IconButton(c, lucide.X(), fmt.Sprintf("Remove fill %d", i+1), components.IconButtonCompact).OnClick(func() {
				if i < s.fillFocus.index {
					s.fillFocus.index--
				}
				s.fillFocus.index = max(0, min(s.fillFocus.index, len(fills)-2))
				s.setFill(e, "Remove fill", ble.RemoveFill(e.Node.Value("fill"), i))
			})
		})
	})
}

func (a *editorApp) paintSwatch(c *ui.Context, e *ble.Expanded, paint any) {
	s := a.cv
	theme := s.Doc.ThemeAt(e)
	swatch := ui.Box(c).Width(18).Height(18).Radius(4).Border(1, appPalette(c).border)
	switch ble.PaintType(paint) {
	case ble.PaintColorType:
		if color, ok := render.EvalColor(s.Doc, ble.PaintColor(paint), theme); ok {
			swatch.Background(color)
		}
	case ble.PaintGradientType:
		m := paint.(map[string]any)
		var stops []ui.GradientStop
		for _, stop := range gradientStops(m) {
			if color, ok := render.EvalColor(s.Doc, stop["color"], theme); ok {
				pos, _ := ble.Number(stop["position"])
				stops = append(stops, ui.GradientStop{Color: color, At: float32(pos)})
			}
		}
		if len(stops) > 0 {
			swatch.LinearGradient(ui.LinearGradient{Angle: 90, Stops: stops})
		}
	case ble.PaintMeshGradientType:
		m := paint.(map[string]any)
		spec := ble.ReadMesh(m)
		var stops []ui.GradientStop
		for i, raw := range ble.MeshColors(m, spec) {
			if color, ok := render.EvalColor(s.Doc, raw, theme); ok && i < spec.Columns {
				stops = append(stops, ui.GradientStop{Color: color, At: float32(i) / float32(max(spec.Columns-1, 1))})
			}
		}
		if len(stops) > 1 {
			swatch.LinearGradient(ui.LinearGradient{Angle: 90, Stops: stops})
		}
	default:
		swatch.Background(ui.RGBA(160, 160, 170, 0.35))
	}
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

func (a *editorApp) fillDetail(c *ui.Context, e *ble.Expanded, i int) {
	s := a.cv
	value := e.Node.Value("fill")
	paint := ble.FillList(value)[i]
	kind := ble.PaintType(paint)
	key := fmt.Sprintf("%s-%d", e.Path(), i)
	edit := func(label string, next any) { s.setFill(e, label, next) }
	// typed edits to one field merge into a single undo step
	typed := func(label string, next any) {
		s.WS.Coalesce("fill:" + label + ":" + key)
		edit(label, next)
	}

	ui.Column(c.Key("fill-detail-" + key)).FillWidth().Gap(8).Children(func() {
		if otherPaintNames[kind] == "" {
			labels := make([]string, len(paintChoices))
			current := ""
			for n, choice := range paintChoices {
				labels[n] = choice.label
				if choice.kind == kind {
					current = choice.label
				}
			}
			ui.Select(c.Key("fill-type-"+key), &current, labels).Label("Fill type").FillWidth().Height(cellHeight).Background(appPalette(c).bg).OnChange(func() {
				for _, choice := range paintChoices {
					if choice.label == current && choice.kind != kind {
						s.crop.on = false
						edit("Change fill type", ble.ReplaceFill(value, i, ble.ConvertPaint(paint, choice.kind)))
					}
				}
			})
		} else {
			components.Text(c, paintLabel(paint)+" fill").TextColor(appPalette(c).muted)
		}

		if opacity, ok := ble.PaintOpacity(paint); ok {
			percent := opacity * 100
			fieldRow(c, func() {
				if numberCell(c, "fill-opacity-"+key, "Opacity", &percent, numberOptions{Name: "Fill opacity", Suffix: "%", Hi: 100, Step: 5}, nil) {
					typed("Set fill opacity", ble.SetPaintOpacity(value, i, percent/100))
				}
			})
		}

		blend := blendLabels[slices.Index(ble.BlendModes, ble.PaintBlendMode(paint))]
		ui.Select(c.Key("fill-blend-"+key), &blend, blendLabels).Label("Blend mode").FillWidth().Height(cellHeight).Background(appPalette(c).bg).OnChange(func() {
			edit("Set blend mode", ble.SetPaintBlendMode(value, i, ble.BlendModes[slices.Index(blendLabels, blend)]))
		})

		switch kind {
		case ble.PaintColorType:
			raw := ble.PaintColor(paint)
			a.paintColorField(c, e, "fill-color-"+key, "Color", raw, func(v any) {
				edit("Set fill color", ble.SetPaintColor(value, i, v))
			})
		case ble.PaintGradientType:
			a.gradientDetail(c, e, key, value, i, paint.(map[string]any), edit, typed)
		case ble.PaintMeshGradientType:
			a.meshDetail(c, e, key, value, i, paint.(map[string]any), edit)
		case ble.PaintImageType:
			a.imageDetail(c, e, key, value, i, paint.(map[string]any), edit, typed)
		}
	})
}

func (a *editorApp) gradientDetail(c *ui.Context, e *ble.Expanded, key string, value any, i int, paint map[string]any, edit, typed func(string, any)) {
	spec := ble.ReadGradient(paint)
	kind := spec.Type
	ui.Select(c.Key("gradient-type-"+key), &kind, []string{"linear", "radial", "angular"}).Label("Gradient type").FillWidth().OnChange(func() {
		edit("Set gradient type", ble.UpdateFill(value, i, func(p map[string]any) { p["gradientType"] = kind }))
	})
	angle := spec.Rotation
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Angle").Grow(1)
		components.NumberInput(c.Key("gradient-angle-"+key), &angle, 0, 360, 15).Width(88).Label("Gradient angle").OnChange(func() {
			typed("Set gradient angle", ble.UpdateFill(value, i, func(p map[string]any) {
				next := spec
				next.Rotation = angle
				ble.WriteGradient(p, next)
			}))
		})
	})
	stops := gradientStops(paint)
	for k := range stops {
		a.stopRow(c, e, key, value, i, k, stops, edit, typed)
	}
	components.Button(c, "Add stop", components.ButtonSecondary).FillWidth().OnClick(func() {
		edit("Add gradient stop", ble.UpdateFill(value, i, func(p map[string]any) {
			list, _ := p["colors"].([]any)
			color := any("#FFFFFF")
			if n := len(stops); n > 0 {
				color = stops[n-1]["color"]
			}
			p["colors"] = append(list, map[string]any{"color": color, "position": 0.5})
		}))
	})
}

func (a *editorApp) stopRow(c *ui.Context, e *ble.Expanded, key string, value any, i, k int, stops []map[string]any, edit, typed func(string, any)) {
	position, _ := ble.Number(stops[k]["position"])
	setStop := func(change func(stop map[string]any)) any {
		return ble.UpdateFill(value, i, func(p map[string]any) {
			list, _ := p["colors"].([]any)
			change(list[k].(map[string]any))
		})
	}
	ui.Row(c.Key(fmt.Sprintf("stop-%s-%d", key, k))).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
		a.paintColorField(c, e, fmt.Sprintf("stop-color-%s-%d", key, k), fmt.Sprintf("Stop %d", k+1), stops[k]["color"], func(v any) {
			edit("Set gradient stop color", setStop(func(stop map[string]any) { stop["color"] = v }))
		})
		components.NumberInput(c.Key(fmt.Sprintf("stop-pos-%s-%d", key, k)), &position, 0, 1, 0.05).Width(72).Label(fmt.Sprintf("Stop %d position", k+1)).OnChange(func() {
			typed("Move gradient stop", setStop(func(stop map[string]any) { stop["position"] = position }))
		})
		components.IconButton(c, lucide.X(), fmt.Sprintf("Remove stop %d", k+1), components.IconButtonCompact).Disabled(len(stops) <= 2).OnClick(func() {
			edit("Remove gradient stop", ble.UpdateFill(value, i, func(p map[string]any) {
				list, _ := p["colors"].([]any)
				p["colors"] = append(list[:k:k], list[k+1:]...)
			}))
		})
	})
}

// meshDetail edits a mesh gradient: its grid size and each vertex's colour.
// Vertices are moved on the canvas.
func (a *editorApp) meshDetail(c *ui.Context, e *ble.Expanded, key string, value any, i int, paint map[string]any, edit func(string, any)) {
	spec := ble.ReadMesh(paint)
	columns, rows := float64(spec.Columns), float64(spec.Rows)
	resize := func() {
		edit("Resize mesh gradient", ble.UpdateFill(value, i, func(p map[string]any) { ble.ResizeMesh(p, int(columns), int(rows)) }))
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Columns").Grow(1)
		components.NumberInput(c.Key("mesh-columns-"+key), &columns, 2, meshGridMax, 1).Width(72).Label("Mesh columns").OnChange(resize)
	})
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Rows").Grow(1)
		components.NumberInput(c.Key("mesh-rows-"+key), &rows, 2, meshGridMax, 1).Width(72).Label("Mesh rows").OnChange(resize)
	})
	for k, color := range ble.MeshColors(paint, spec) {
		label := fmt.Sprintf("Vertex %d, %d", k%spec.Columns+1, k/spec.Columns+1)
		a.paintColorField(c, e, fmt.Sprintf("mesh-color-%s-%d", key, k), label, color, func(v any) {
			edit("Set mesh vertex color", ble.UpdateFill(value, i, func(p map[string]any) { ble.SetMeshColor(p, k, v) }))
		})
	}
}

func (a *editorApp) imageDetail(c *ui.Context, e *ble.Expanded, key string, value any, i int, paint map[string]any, edit, typed func(string, any)) {
	s := a.cv
	url, _ := paint["url"].(string)
	ui.TextInput(c.Key("image-url-"+key), &url).Placeholder("Image path").Label("Image path").FillWidth().OnChange(func() {
		typed("Set image", ble.UpdateFill(value, i, func(p map[string]any) { p["url"] = url }))
	})
	components.Button(c, "Choose image…", components.ButtonSecondary).FillWidth().OnClick(func() {
		go func() {
			defer errorreport.RecoverAndRepanicWithTags("editorApp.imageDetail", "editor")
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose image", Filters: []mygo.FileFilter{{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}}}})
			if err != nil || len(paths) == 0 {
				return
			}
			a.win.Update(func() {
				if err := s.setFillImage(e, i, paths[0]); err != nil {
					reportError(err)
				}
			})
		}()
	})
	mode, _ := paint["mode"].(string)
	if mode == "" {
		mode = "cover"
	}
	ui.Select(c.Key("image-mode-"+key), &mode, []string{"cover", "contain", "stretch"}).Label("Image fit").FillWidth().OnChange(func() {
		edit("Set image fit", ble.UpdateFill(value, i, func(p map[string]any) { p["mode"] = mode }))
	})
	_, cropped := paint["transform"]
	if s.crop.active() {
		components.Text(c, "Drag the image to move it, or a corner to scale it.").Wrap().TextColor(appPalette(c).muted)
		components.Button(c, "Done", components.ButtonPrimary).FillWidth().OnClick(func() { s.crop.on = false })
	} else {
		components.Button(c, "Crop", components.ButtonSecondary).FillWidth().OnClick(func() { s.crop.on = true })
	}
	if cropped {
		components.Button(c, "Reset crop", components.ButtonGhost).FillWidth().OnClick(func() {
			edit("Reset crop", ble.UpdateFill(value, i, func(p map[string]any) { delete(p, "transform") }))
		})
	}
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
func (a *editorApp) paintColorField(c *ui.Context, e *ble.Expanded, key, label string, raw any, set func(any)) {
	ui.Column(c.Key(key)).Grow(1).MinWidth(0).Children(func() {
		a.colorRow(c, e, key, label, raw, set, nil, nil)
	})
}
