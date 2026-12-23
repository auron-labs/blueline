package editor

// paint_popover.go: the choices a paint row opens beside the panel: a fill's
// type, its colour, gradient, mesh or image, how it blends, and the colour
// tokens.

import (
	"blueline/internal/ble"
	"blueline/internal/imagestore"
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

const paintPopoverWidth = 296

// paintTarget names a layer's painted property.
type paintTarget struct{ path, property string }

// paintOpen is whether the choices of e's property show, for its rows to set
// and their popover to follow.
func (a *editorApp) paintOpen(e *ble.Expanded, property string) *ui.Signal[bool] {
	target := paintTarget{path: e.Path(), property: property}
	return bound(func() bool { return a.paint == target }, func(open bool) {
		switch {
		case open:
			a.paint, a.paintQuery = target, ""
		case a.paint == target:
			a.paint = paintTarget{}
		}
	})
}

// paintPopover shows a paint's choices beside the inspector while open. anchor
// outlasts the rows, so the choices stay as the paint is changed.
func paintPopover(anchor ui.Element, open *ui.Signal[bool], content func()) {
	popover(anchor, open, func(panel ui.Element) {
		panel.Style(style.Width(paintPopoverWidth), style.Padding(8), style.Background(appPalette().panel))
		ui.ScrollView().Style(style.Width(style.Fill), style.Shrink(1), style.Gap(8)).Children(content)
	}, ui.Placement{Side: ui.SideLeft, Offset: 24})
}

// fillChoices edits fill i of e.
func (a *editorApp) fillChoices(e *ble.Expanded, i int) {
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
	setColor := func(label string, color any) { edit(label, ble.SetPaintColor(value(), i, color)) }
	color := func() any { return ble.PaintColor(paint()) }
	unlink := func() {
		col, _ := render.EvalColor(s.Doc, color(), s.Doc.ThemeAt(a.fresh(e)))
		setColor("Unlink fill color", colorHex(col))
	}

	ui.Column().Key("fill-detail-"+key).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		if otherPaintNames[kind] == "" {
			segments := make([]segment, len(paintChoices))
			for n, choice := range paintChoices {
				segments[n] = segment{value: choice.kind, label: choice.label, text: choice.short}
			}
			segmented("fill-type-"+key, kind, segments, func(next string) {
				if next == ble.PaintType(paint()) {
					return
				}
				s.crop.on = false
				edit("Change fill type", ble.ReplaceFill(value(), i, ble.ConvertPaint(paint(), next)))
			})
		} else {
			components.Text(paintLabel(paint()) + " fill").Style(style.TextColor(appPalette().muted))
		}

		switch kind {
		case ble.PaintColorType:
			a.colorChoices(e, "fill-color-"+key, "Color", color,
				func(v any) { setColor("Set fill color", v) },
				func(ref string) { setColor("Bind fill color", ref) }, unlink)
		case ble.PaintGradientType:
			a.gradientDetail(e, key, value, i, paintMap, edit, typed)
		case ble.PaintMeshGradientType:
			a.meshDetail(e, key, value, i, paintMap, edit)
		case ble.PaintImageType:
			a.imageDetail(e, key, value, i, paintMap, edit, typed)
		}

		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(appPalette().border))
		fieldRow(func() {
			labels := make([]string, len(ble.BlendModes))
			for k, mode := range ble.BlendModes {
				labels[k] = blendLabels[mode]
			}
			blend := bound(func() string {
				return blendLabels[ble.PaintBlendMode(paint())]
			}, func(label string) {
				edit("Set blend mode", ble.SetPaintBlendMode(value(), i, ble.BlendModes[slices.Index(labels, label)]))
			})
			inspectorCell("fill-blend-"+key, cellHeight).Style(style.Width(0), style.Grow(1), style.Padding(0, 6, 0, 8)).Children(func() {
				cellLabel("Blend")
				cellChoice(blend, labels, "Blend mode").Style(style.Grow(1), style.MinWidth(0))
			})
			editable := func() bool { _, ok := ble.PaintOpacity(paint()); return ok }
			ui.Show(live(editable), func() {
				numberCell("fill-opacity-"+key, "Opacity", func() float64 { opacity, _ := ble.PaintOpacity(paint()); return opacity * 100 },
					func(percent float64) { typed("Set fill opacity", ble.SetPaintOpacity(value(), i, percent/100)) },
					numberOptions{Name: "Fill opacity", Suffix: "%", Hi: 100, Step: 5}, nil)
			}, func() {
				// A token sets the colour and with it the opacity.
				ui.Row().Style(style.Width(0), style.Grow(1), style.Height(cellHeight), style.Padding(0, 8), style.Gap(8), style.Align(style.Center)).Children(func() {
					cellLabel("Opacity")
					ui.Text(live(func() string { return a.paintOpacity(e, paint()) })).Style(style.FontSize(13), style.TextColor(appPalette().muted))
				})
			})
		})
		if kind == ble.PaintColorType {
			a.boundColorActions(e, color, unlink)
		}
	})
}

// colorPaintChoices edits a property painted with one colour.
func (a *editorApp) colorPaintChoices(e *ble.Expanded, property, label string) {
	b := a.propertyBinding(e, property, label)
	key := "paint-" + property + "-" + e.Path()
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		a.colorChoices(e, key, label, b.raw, b.set, b.bind, b.unlink)
		a.boundColorActions(e, b.raw, b.unlink)
	})
}

// colorChoices sets a solid colour: typed or picked while it is a literal, or
// chosen from the design's colour tokens.
func (a *editorApp) colorChoices(e *ble.Expanded, key, label string, raw func() any, set func(any), bind func(ref string), unlink func()) {
	literal := func() bool { _, bound := ble.VarName(raw()); return !bound }
	ui.Show(live(literal), func() {
		ui.Column().Key(key).Style(style.Width(style.Fill)).Children(func() {
			a.colorRow(e, key, label, raw, set, bind, unlink)
		})
	})
	a.tokenList(e, raw, bind)
}

// tokenGroup is the colour tokens whose names start the same way.
type tokenGroup struct {
	name string
	refs []string
}

// colorTokenName is a colour token as the list shows it: without its library
// and the "color" its name starts with.
func colorTokenName(ref string) string {
	return strings.TrimPrefix(tokenName(strings.TrimPrefix(ref, "$")), "color.")
}

// groupColorTokens gathers the references matching query under the first part
// of their names, in the order the parts first appear.
func groupColorTokens(refs []string, query string) []tokenGroup {
	query = strings.TrimSpace(query)
	var groups []tokenGroup
	index := map[string]int{}
	for _, ref := range refs {
		name := colorTokenName(ref)
		if !matchesQuery(name, query) {
			continue
		}
		group, _, found := strings.Cut(name, ".")
		if !found {
			group = ""
		}
		i, ok := index[group]
		if !ok {
			i = len(groups)
			index[group] = i
			groups = append(groups, tokenGroup{name: optionName(group)})
		}
		groups[i].refs = append(groups[i].refs, ref)
	}
	return groups
}

// tokenList is the searchable colour tokens, with the bound one marked.
func (a *editorApp) tokenList(e *ble.Expanded, raw func() any, bind func(ref string)) {
	s := a.cv
	p := appPalette()
	refs := tokenReferences(s.Doc, "color")
	if len(refs) == 0 {
		return
	}
	// A library and the design can name tokens alike; those keep their library.
	named := map[string]int{}
	for _, ref := range refs {
		named[colorTokenName(ref)]++
	}
	query := bound(func() string { return a.paintQuery }, func(v string) { a.paintQuery = v })
	ui.TextInput(query).Placeholder("Search colour tokens").Key("paint-search").Label("Search colour tokens").Style(style.Width(style.Fill))
	chosen := func() string {
		if name, bound := ble.VarName(raw()); bound {
			return "$" + name
		}
		return ""
	}
	ui.DynamicOn(live(func() [2]string { return [2]string{a.paintQuery, chosen()} }), func(state [2]string) {
		groups := groupColorTokens(refs, state[0])
		if len(groups) == 0 {
			components.Text("No tokens match.").Style(style.FontSize(12), style.TextColor(p.muted))
			return
		}
		ui.ScrollView().Key("paint-tokens").Style(style.Width(style.Fill), style.MaxHeight(240), style.Gap(2)).Children(func() {
			for _, group := range groups {
				if group.name != "" {
					components.Text(group.name).Style(style.FontSize(12), style.TextColor(p.muted))
				}
				for _, ref := range group.refs {
					row := components.Button("", components.ButtonGhost).Key(ref).Label(ref).Tooltip(ref).Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 8), style.Radius(6))
					if ref == state[1] {
						row.Style(style.Background(p.raised))
					}
					name := colorTokenName(ref)
					if named[name] > 1 {
						name = strings.TrimPrefix(ref, "$")
					}
					row.Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
							color, _ := render.EvalColor(s.Doc, ref, s.Doc.ThemeAt(a.fresh(e)))
							ui.Box().Style(style.Width(14), style.Height(14), style.Radius(4), style.BorderWidth(1), style.BorderColor(p.border), style.Background(color))
							components.Text(name).Style(style.Font(monoFont), style.FontSize(12), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
							if ref == state[1] {
								components.Icon(lucide.Check()).Style(style.Width(14), style.Height(14), style.TextColor(p.accent))
							}
						})
					})
					row.OnClick(func() { bind(ref) })
				}
			}
		})
	})
}

// boundColorActions are what can be done with a bound colour besides choosing
// another token.
func (a *editorApp) boundColorActions(e *ble.Expanded, raw func() any, unlink func()) {
	s := a.cv
	name := func() string { name, _ := ble.VarName(raw()); return name }
	ui.Show(live(func() bool { return name() != "" }), func() {
		detach := func() string {
			color, _ := render.EvalColor(s.Doc, raw(), s.Doc.ThemeAt(a.fresh(e)))
			return "Detach as " + colorHex(color)
		}
		button := func(icon *ui.SVG, label func() string) ui.Element {
			b := components.Button("", components.ButtonGhost).Label(label).Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 4))
			b.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Icon(icon).Style(style.Width(14), style.Height(14), style.TextColor(appPalette().muted))
					ui.Text(label).Style(style.FontSize(13), style.TextColor(appPalette().muted))
				})
			})
			return b
		}
		button(lucide.Unlink(), live(detach)).OnClick(unlink)
		button(lucide.ArrowUpRight(), func() string { return "Go to token" }).OnClick(func() { a.goToToken(name()) })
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
			if stops := gradientStops(p); k < len(stops) {
				change(stops[k])
			}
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
				var kept []any
				for j, stop := range gradientStops(p) {
					if j != k {
						kept = append(kept, stop)
					}
				}
				p["colors"] = kept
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
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose image", Filters: []mygo.FileFilter{{Name: "Images", Extensions: imagestore.Extensions}}})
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
	url, _, err := imagestore.StoreFile(s.Doc.Dir(), src)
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
