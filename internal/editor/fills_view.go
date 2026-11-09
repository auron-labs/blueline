package editor

// fills_view.go: the inspector's Fill section. It lists every fill of a layer,
// top-most first, and edits the chosen one: its type, opacity, colour or
// gradient stops, or image and crop. Each change is one undo step.

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"penpoc/internal/errreport"
	"penpoc/internal/pen"
)

// hasFillList reports whether the layer's fill is edited as a list; notes and
// icons use their fill as a single ink colour.
func hasFillList(e *pen.Expanded) bool {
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
	{pen.PaintColorType, "Solid"}, {pen.PaintGradientType, "Gradient"}, {pen.PaintMeshGradientType, "Mesh gradient"}, {pen.PaintImageType, "Image"},
}

var otherPaintNames = map[string]string{"shader": "Shader"}

func paintLabel(paint any) string {
	t := pen.PaintType(paint)
	if t == pen.PaintGradientType {
		kind, _ := paint.(map[string]any)["gradientType"].(string)
		switch kind {
		case "radial":
			return "Radial gradient"
		case "angular":
			return "Angular gradient"
		}
		return "Linear gradient"
	}
	if t == pen.PaintColorType {
		if color, ok := pen.PaintColor(paint).(string); ok {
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

// blendLabels name pen.BlendModes for people, in the same order.
var blendLabels = []string{
	"Normal", "Darken", "Multiply", "Linear burn", "Color burn",
	"Lighten", "Screen", "Linear dodge", "Color dodge",
	"Overlay", "Soft light", "Hard light",
	"Difference", "Exclusion",
	"Hue", "Saturation", "Color", "Luminosity",
}

func (a *editorApp) fillSection(c *ui.Context, e *pen.Expanded) {
	s := a.sess
	s.fillFocusFor(e)
	fills := pen.FillList(e.Node.Props["fill"])
	ui.Column(c.Key("fills-" + s.pathOf(e))).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			components.Text(c, "Fill").Grow(1)
			components.IconButton(c, lucide.Plus(), "Add fill", components.IconButtonCompact).OnClick(func() {
				s.fillFocus.index = len(fills)
				s.setFill(e, "Add fill", pen.AddFill(e.Node.Props["fill"], "#D9D9D9"))
			})
		})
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

func (a *editorApp) fillRow(c *ui.Context, e *pen.Expanded, fills []any, i int) {
	s := a.sess
	p := appPalette(c)
	paint := fills[i]
	enabled := pen.PaintEnabled(paint)
	row := ui.Row(c.Key(fmt.Sprintf("fill-%s-%d", s.pathOf(e), i))).FillWidth().Gap(2).AlignItems(ui.Center).Padding(0, 2).Radius(6)
	if i == s.fillFocus.index {
		row.Background(p.selected)
	}
	row.Children(func() {
		eye, label := lucide.Eye(), fmt.Sprintf("Hide fill %d", i+1)
		if !enabled {
			eye, label = lucide.EyeOff(), fmt.Sprintf("Show fill %d", i+1)
		}
		components.IconButton(c, eye, label, components.IconButtonCompact).OnClick(func() {
			s.setFill(e, "Toggle fill", pen.SetPaintEnabled(e.Node.Props["fill"], i, !enabled))
		})
		pick := components.Button(c, "", components.ButtonGhost).Label(fmt.Sprintf("Select fill %d, %s", i+1, paintLabel(paint))).Grow(1).MinWidth(0).Padding(0, 4).Height(26)
		pick.Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				a.paintSwatch(c, e, paint)
				components.Text(c, paintLabel(paint)).Grow(1).MinWidth(0).SingleLine()
			})
		})
		if !enabled {
			pick.Opacity(0.5)
		}
		if pick.Clicked() {
			s.fillFocus = fillFocus{path: s.pathOf(e), index: i}
		}
		components.IconButton(c, lucide.ChevronUp(), fmt.Sprintf("Raise fill %d", i+1), components.IconButtonCompact).Disabled(i == len(fills)-1).OnClick(func() {
			s.fillFocus.index = i + 1
			s.setFill(e, "Reorder fills", pen.MoveFill(e.Node.Props["fill"], i, i+1))
		})
		components.IconButton(c, lucide.ChevronDown(), fmt.Sprintf("Lower fill %d", i+1), components.IconButtonCompact).Disabled(i == 0).OnClick(func() {
			s.fillFocus.index = i - 1
			s.setFill(e, "Reorder fills", pen.MoveFill(e.Node.Props["fill"], i, i-1))
		})
		components.IconButton(c, lucide.X(), fmt.Sprintf("Remove fill %d", i+1), components.IconButtonCompact).OnClick(func() {
			s.fillFocus.index = max(0, min(s.fillFocus.index, len(fills)-2))
			s.setFill(e, "Remove fill", pen.RemoveFill(e.Node.Props["fill"], i))
		})
	})
}

// paintSwatch is a small preview of a paint.
func (a *editorApp) paintSwatch(c *ui.Context, e *pen.Expanded, paint any) {
	s := a.sess
	theme := s.themeOf(e)
	swatch := ui.Box(c).Width(18).Height(18).Radius(4).Border(1, appPalette(c).border)
	switch pen.PaintType(paint) {
	case pen.PaintColorType:
		if color, ok := evalColor(s.doc, pen.PaintColor(paint), theme); ok {
			swatch.Background(color)
		}
	case pen.PaintGradientType:
		m := paint.(map[string]any)
		var stops []ui.GradientStop
		for _, stop := range gradientStops(m) {
			if color, ok := evalColor(s.doc, stop["color"], theme); ok {
				pos, _ := pen.Number(stop["position"])
				stops = append(stops, ui.GradientStop{Color: color, At: float32(pos)})
			}
		}
		if len(stops) > 0 {
			swatch.LinearGradient(ui.LinearGradient{Angle: 90, Stops: stops})
		}
	case pen.PaintMeshGradientType:
		m := paint.(map[string]any)
		spec := pen.ReadMesh(m)
		var stops []ui.GradientStop
		for i, raw := range pen.MeshColors(m, spec) {
			if color, ok := evalColor(s.doc, raw, theme); ok && i < spec.Columns {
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

// fillDetail edits fill i of the layer.
func (a *editorApp) fillDetail(c *ui.Context, e *pen.Expanded, i int) {
	s := a.sess
	value := e.Node.Props["fill"]
	paint := pen.FillList(value)[i]
	kind := pen.PaintType(paint)
	key := fmt.Sprintf("%s-%d", s.pathOf(e), i)
	edit := func(label string, next any) { s.setFill(e, label, next) }
	// typed edits to one field merge into a single undo step
	typed := func(label string, next any) {
		s.ws.Coalesce("fill:" + label + ":" + key)
		edit(label, next)
	}

	ui.Column(c.Key("fill-detail-"+key)).FillWidth().Gap(6).Padding(6, 0, 0, 22).Children(func() {
		if otherPaintNames[kind] == "" {
			labels := make([]string, len(paintChoices))
			current := ""
			for n, choice := range paintChoices {
				labels[n] = choice.label
				if choice.kind == kind {
					current = choice.label
				}
			}
			ui.Select(c.Key("fill-type-"+key), &current, labels).Label("Fill type").FillWidth().OnChange(func() {
				for _, choice := range paintChoices {
					if choice.label == current && choice.kind != kind {
						s.fillFocus.crop = false
						edit("Change fill type", pen.ReplaceFill(value, i, pen.ConvertPaint(paint, choice.kind)))
					}
				}
			})
		} else {
			components.Text(c, paintLabel(paint)+" fill").TextColor(appPalette(c).muted)
		}

		if opacity, ok := pen.PaintOpacity(paint); ok {
			percent := opacity * 100
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				components.Text(c, "Opacity").Grow(1)
				components.NumberInput(c.Key("fill-opacity-"+key), &percent, 0, 100, 5).Width(88).Label("Fill opacity").OnChange(func() {
					typed("Set fill opacity", pen.SetPaintOpacity(value, i, percent/100))
				})
			})
		}

		blend := blendLabels[slices.Index(pen.BlendModes, pen.PaintBlendMode(paint))]
		ui.Select(c.Key("fill-blend-"+key), &blend, blendLabels).Label("Blend mode").FillWidth().OnChange(func() {
			edit("Set blend mode", pen.SetPaintBlendMode(value, i, pen.BlendModes[slices.Index(blendLabels, blend)]))
		})

		switch kind {
		case pen.PaintColorType:
			raw := pen.PaintColor(paint)
			a.paintColorField(c, e, "fill-color-"+key, "Color", raw, func(v any) {
				edit("Set fill color", pen.SetPaintColor(value, i, v))
			})
		case pen.PaintGradientType:
			a.gradientDetail(c, e, key, value, i, paint.(map[string]any), edit, typed)
		case pen.PaintMeshGradientType:
			a.meshDetail(c, e, key, value, i, paint.(map[string]any), edit)
		case pen.PaintImageType:
			a.imageDetail(c, e, key, value, i, paint.(map[string]any), edit, typed)
		}
	})
}

func (a *editorApp) gradientDetail(c *ui.Context, e *pen.Expanded, key string, value any, i int, paint map[string]any, edit, typed func(string, any)) {
	spec := pen.ReadGradient(paint)
	kind := spec.Type
	ui.Select(c.Key("gradient-type-"+key), &kind, []string{"linear", "radial", "angular"}).Label("Gradient type").FillWidth().OnChange(func() {
		edit("Set gradient type", pen.UpdateFill(value, i, func(p map[string]any) { p["gradientType"] = kind }))
	})
	angle := spec.Rotation
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Angle").Grow(1)
		components.NumberInput(c.Key("gradient-angle-"+key), &angle, 0, 360, 15).Width(88).Label("Gradient angle").OnChange(func() {
			typed("Set gradient angle", pen.UpdateFill(value, i, func(p map[string]any) {
				next := spec
				next.Rotation = angle
				pen.WriteGradient(p, next)
			}))
		})
	})
	stops := gradientStops(paint)
	for k := range stops {
		a.stopRow(c, e, key, value, i, k, stops, edit, typed)
	}
	components.Button(c, "Add stop", components.ButtonSecondary).FillWidth().OnClick(func() {
		edit("Add gradient stop", pen.UpdateFill(value, i, func(p map[string]any) {
			list, _ := p["colors"].([]any)
			color := any("#FFFFFF")
			if n := len(stops); n > 0 {
				color = stops[n-1]["color"]
			}
			p["colors"] = append(list, map[string]any{"color": color, "position": 0.5})
		}))
	})
}

func (a *editorApp) stopRow(c *ui.Context, e *pen.Expanded, key string, value any, i, k int, stops []map[string]any, edit, typed func(string, any)) {
	position, _ := pen.Number(stops[k]["position"])
	setStop := func(change func(stop map[string]any)) any {
		return pen.UpdateFill(value, i, func(p map[string]any) {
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
			edit("Remove gradient stop", pen.UpdateFill(value, i, func(p map[string]any) {
				list, _ := p["colors"].([]any)
				p["colors"] = append(list[:k:k], list[k+1:]...)
			}))
		})
	})
}

// meshDetail edits a mesh gradient: its grid size and each vertex's colour.
// Vertices are moved on the canvas.
func (a *editorApp) meshDetail(c *ui.Context, e *pen.Expanded, key string, value any, i int, paint map[string]any, edit func(string, any)) {
	spec := pen.ReadMesh(paint)
	columns, rows := float64(spec.Columns), float64(spec.Rows)
	resize := func() {
		edit("Resize mesh gradient", pen.UpdateFill(value, i, func(p map[string]any) { pen.ResizeMesh(p, int(columns), int(rows)) }))
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Columns").Grow(1)
		components.NumberInput(c.Key("mesh-columns-"+key), &columns, 2, meshGridMax, 1).Width(72).Label("Mesh columns").OnChange(resize)
	})
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Rows").Grow(1)
		components.NumberInput(c.Key("mesh-rows-"+key), &rows, 2, meshGridMax, 1).Width(72).Label("Mesh rows").OnChange(resize)
	})
	for k, color := range pen.MeshColors(paint, spec) {
		label := fmt.Sprintf("Vertex %d, %d", k%spec.Columns+1, k/spec.Columns+1)
		a.paintColorField(c, e, fmt.Sprintf("mesh-color-%s-%d", key, k), label, color, func(v any) {
			edit("Set mesh vertex color", pen.UpdateFill(value, i, func(p map[string]any) { pen.SetMeshColor(p, k, v) }))
		})
	}
}

func (a *editorApp) imageDetail(c *ui.Context, e *pen.Expanded, key string, value any, i int, paint map[string]any, edit, typed func(string, any)) {
	s := a.sess
	url, _ := paint["url"].(string)
	ui.TextInput(c.Key("image-url-"+key), &url).Placeholder("Image path").Label("Image path").FillWidth().OnChange(func() {
		typed("Set image", pen.UpdateFill(value, i, func(p map[string]any) { p["url"] = url }))
	})
	components.Button(c, "Choose image…", components.ButtonSecondary).FillWidth().OnClick(func() {
		go func() {
			defer errreport.Recover()
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose image", Filters: []mygo.FileFilter{{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}}}})
			if err != nil || len(paths) == 0 {
				return
			}
			if err := s.setFillImage(e, i, paths[0]); err != nil {
				reportError(err)
			}
		}()
	})
	mode, _ := paint["mode"].(string)
	if mode == "" {
		mode = "cover"
	}
	ui.Select(c.Key("image-mode-"+key), &mode, []string{"cover", "contain", "stretch"}).Label("Image fit").FillWidth().OnChange(func() {
		edit("Set image fit", pen.UpdateFill(value, i, func(p map[string]any) { p["mode"] = mode }))
	})
	_, cropped := paint["transform"]
	if s.fillFocus.crop {
		components.Text(c, "Drag the image to move it, or a corner to scale it.").Wrap().TextColor(appPalette(c).muted)
		components.Button(c, "Done", components.ButtonPrimary).FillWidth().OnClick(func() { s.fillFocus.crop = false })
	} else {
		components.Button(c, "Crop", components.ButtonSecondary).FillWidth().OnClick(func() { s.fillFocus.crop = true })
	}
	if cropped {
		components.Button(c, "Reset crop", components.ButtonGhost).FillWidth().OnClick(func() {
			edit("Reset crop", pen.UpdateFill(value, i, func(p map[string]any) { delete(p, "transform") }))
		})
	}
}

// setFillImage points image fill i at a file, copied next to the document.
func (s *session) setFillImage(e *pen.Expanded, i int, src string) error {
	name, _, err := s.copyImageBeside(src)
	if err != nil {
		return err
	}
	s.setFill(e, "Set image", pen.UpdateFill(e.Node.Props["fill"], i, func(p map[string]any) {
		p["url"] = name
		delete(p, "transform")
	}))
	return nil
}

// paintColorField edits a colour value that may be bound to a token, in the
// same way as the inspector's other colour fields.
// Typing merges into one undo step; binding and unlinking are steps of their own.
func (a *editorApp) paintColorField(c *ui.Context, e *pen.Expanded, key, label string, raw any, set func(any)) {
	s := a.sess
	name, bound := pen.VarName(raw)
	value, err := s.doc.Eval(raw, s.themeOf(e))
	text := fmt.Sprint(value)
	if value == nil {
		text = ""
	}
	if err != nil {
		text = err.Error()
	}
	ui.Column(c.Key(key)).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
			if bound {
				components.Text(c, "$"+name).Label("Bound "+label+" to $"+name).Grow(1).MinWidth(0).SingleLine().Padding(3, 6).Background(appPalette(c).selected).Radius(4)
				components.Button(c, "×", components.ButtonGhost).Label("Unlink "+label).Padding(0, 5).OnClick(func() { set(value) })
			} else {
				ui.TextInput(c.Key("value-"+key), &text).Grow(1).MinWidth(0).Label(label).OnChange(func() {
					s.ws.Coalesce("fill-color:" + key)
					set(text)
				})
			}
			components.Button(c, "◇", components.ButtonGhost).Label("Bind "+label).Padding(0, 5).PopoverMenuButton(func(m *ui.Menu) {
				refs := tokenReferences(s.doc, "color")
				if len(refs) == 0 {
					m.Item("No applicable tokens").Disabled(true)
				}
				for _, ref := range refs {
					if m.Item(ref).Chosen() {
						set(ref)
					}
				}
			})
		})
		if bound {
			components.Text(c, text).FontSize(11).TextColor(appPalette(c).muted).Wrap()
		}
	})
}
