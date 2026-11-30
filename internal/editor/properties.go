package editor

// properties.go: the Properties panel's sections for one layer, and the
// summary of the design shown when nothing is selected. A field is filled when
// the person can edit it, outlined with a hexagon when a token sets it, and
// muted with a lock when layout sets it.

import (
	"blueline/internal/ble"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// lockedCell is the surface of a field the person cannot type into: outlined,
// with no fill.
func lockedCell(c *ui.Context, key string, height float32) ui.Element {
	return ui.Row(c.Key(key)).MinWidth(0).Height(height).Padding(0, 8).Gap(8).AlignItems(ui.Center).Radius(6).Border(1, appPalette(c).border)
}

func lockIcon(c *ui.Context) {
	components.Icon(c, lucide.Lock()).Size(14, 14).TextColor(appPalette(c).tertiary)
}

func tokenIcon(c *ui.Context) {
	components.Icon(c, lucide.Hexagon()).Size(14, 14).TextColor(appPalette(c).accent)
}

// tokenCell shows a field whose value comes from a token. Choosing it opens
// the choices to swap the token, detach the value from it or go to where it is
// defined. leading and trailing add to the cell's two ends.
func (a *editorApp) tokenCell(c *ui.Context, key, label, name, kind, resolved string, height float32, leading, trailing func(), bind func(ref string), unlink func()) ui.Element {
	p := appPalette(c)
	cell := components.Button(c.Key(key), "", components.ButtonGhost).Label("Bound "+label+" to $"+name).Tooltip("$"+name+" = "+resolved).
		Height(height).Padding(0, 8).Radius(6).Border(1, p.border).MinWidth(0)
	cell.PopoverMenuButton(func(m *ui.Menu) {
		m.Submenu("Change token…", func(m *ui.Menu) {
			refs := tokenReferences(a.cv.Doc, kind)
			if len(refs) == 0 {
				m.Item("No applicable tokens").Disabled(true)
			}
			for _, ref := range refs {
				if m.Item(ref).Checked("$"+name == ref).Chosen() {
					bind(ref)
				}
			}
		})
		if m.Item("Detach").Chosen() {
			unlink()
		}
		if m.Item("Go to token").Chosen() {
			a.goToToken(name)
		}
	})
	cell.Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			if leading != nil {
				leading()
			}
			tokenIcon(c)
			components.Text(c, tokenName(name)).Font(monoFont).FontSize(12).Grow(1).MinWidth(0).SingleLine()
			if trailing != nil {
				trailing()
			}
			lockIcon(c)
		})
	})
	return cell
}

// goToToken opens the design system that defines the token.
func (a *editorApp) goToToken(name string) {
	alias, _, found := strings.Cut(name, ":")
	if !found {
		a.cv.Status = "This token is defined in this design."
		return
	}
	if a.cv.Doc.Library(alias) == nil {
		a.cv.Status = "The library " + alias + " is not available."
		return
	}
	a.openNavigationDocument(a.cv.Doc.ImportPath(alias))
}

// optionName is how a stored choice such as "space_between" is shown.
func optionName(value string) string {
	value = strings.ReplaceAll(value, "_", " ")
	if value == "" {
		return value
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

// cellSelect is a choice with its label inside the cell, sharing the row.
func cellSelect(c *ui.Context, key, label, current string, options []string, choose func(value string)) {
	names := make([]string, len(options))
	for i, option := range options {
		names[i] = optionName(option)
	}
	shown := optionName(current)
	inspectorCell(c, "cell-"+key, cellHeight).Width(0).Grow(1).Children(func() {
		cellLabel(c, label)
		ui.Select(c.Key("value"), &shown, names).Grow(1).MinWidth(0).Height(cellHeight-2).Background(appPalette(c).raised).Border(1, appPalette(c).raised).Label(label).OnChange(func() {
			choose(options[slices.Index(names, shown)])
		})
	})
}

// layerHeader names the layer and offers what to do with it as a whole: walk
// up to its parents, make it a component, or work with the component it is an
// instance of.
func (a *editorApp) layerHeader(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	p := appPalette(c)
	var trail []*ble.Expanded
	for cur := e.Parent; cur != nil && len(trail) < 2; cur = cur.Parent {
		trail = append(trail, cur)
	}
	ref, path := s.RefOwner(e)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Icon(c, layerIcon(e.Node)).Size(16, 16).TextColor(p.muted)
		name := propStr(s.Session, e, "name")
		ui.TextInputBase(c.Key("layer-name-"+e.Path()), &name).Grow(1).MinWidth(0).Label("Name").Placeholder(e.Node.Label()).FontSize(14).FontWeight(500).OnChange(func() {
			s.WS.Coalesce("prop:name:" + e.Path())
			a.showError(s.editProps("Set Name", e, func() { s.setProp(e, "name", name) }))
		})
		components.Text(c, strings.ToUpper(e.Node.Type[:1])+e.Node.Type[1:]).FontSize(12).TextColor(p.muted).SingleLine()
		switch {
		case e.Node.Reusable():
			components.Icon(c, lucide.Component()).Size(16, 16).TextColor(p.accent).Label("Component")
		case s.canCreateComponent(e):
			components.IconButton(c, lucide.Component(), "Create component", components.IconButtonCompact).TextColor(p.muted).OnClick(s.createComponent)
		}
		components.IconButton(c, lucide.Ellipsis(), "Layer actions", components.IconButtonCompact).TextColor(p.muted).PopoverMenuButton(func(m *ui.Menu) {
			items := 0
			for i := len(trail) - 1; i >= 0; i-- {
				parent := trail[i]
				items++
				if m.Item("Select parent " + parent.Node.Label()).Chosen() {
					s.Sel = []string{parent.Path()}
					s.reveal = parent.Path()
				}
			}
			if ref != nil && path == "" {
				items += 2
				if m.Item("Go to component").Chosen() {
					s.goToComponent()
				}
				if m.Item("Detach instance").Chosen() {
					s.detachInstance()
				}
			}
			if items == 0 {
				m.Item("No actions").Disabled(true)
			}
		})
	})
}

// fieldLegend explains how fields are drawn.
func (a *editorApp) fieldLegend(c *ui.Context) {
	p := appPalette(c)
	item := func(mark func(), label string) {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			mark()
			components.Text(c, label).FontSize(12).TextColor(p.muted).SingleLine()
		})
	}
	ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
		item(func() { ui.Box(c).Size(12, 12).Radius(3).Background(p.raised) }, "Editable")
		item(func() { tokenIcon(c) }, "Token, locked")
		item(func() { lockIcon(c) }, "Set by layout")
	})
}

// layoutNumber is a position or size as layout placed it.
func (s *canvas) layoutNumber(e *ble.Expanded, property string) float64 {
	v, _ := s.computedNumber(e, property, nil)
	return v
}

// layoutCell shows a value layout sets, so it cannot be typed.
func layoutCell(c *ui.Context, key, label, value string) {
	p := appPalette(c)
	ui.Row(c.Key(key)).Width(0).Grow(1).MinWidth(0).Height(cellHeight).Padding(0, 8).Gap(8).AlignItems(ui.Center).Children(func() {
		cellLabel(c, label)
		components.Text(c, value).FontSize(13).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Label(label + " set by layout")
		lockIcon(c)
	})
}

// positionSection is where the layer sits and how big it is.
func (a *editorApp) positionSection(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	flow := s.inFlow(e)
	inLayout := e.Parent != nil && e.Parent.Node.Type == "frame" && (flow || e.Node.Str("layoutPosition") == "absolute")
	o := sectionOptions{}
	if flow {
		o.hint = "In auto layout"
	}
	sectionWith(c, "Position and size", o, func() {
		fieldRow(c, func() {
			if flow {
				layoutCell(c, "x", "X", formatNumber(s.layoutNumber(e, "x")))
				layoutCell(c, "y", "Y", formatNumber(s.layoutNumber(e, "y")))
				return
			}
			a.numField(c, e, "x", "X", -1e6, 1e6)
			a.numField(c, e, "y", "Y", -1e6, 1e6)
		})
		fieldRow(c, func() {
			a.sizeField(c, e, "width", "W")
			a.sizeField(c, e, "height", "H")
		})
		a.sizingModes(c, e, flow)
		fieldRow(c, func() {
			a.numField(c, e, "rotation", "Rotate", -360, 360)
			a.numField(c, e, "cornerRadius", "Radius", 0, 500)
		})
		if inLayout {
			absolute := !flow
			ui.Checkbox(c, &absolute, "Absolute position").OnChange(func() {
				box := s.layout().Boxes[e]
				a.showError(s.WS.EditSimple("Set absolute position", func(_ *ble.Document) {
					if absolute {
						s.setProp(e, "layoutPosition", "absolute")
						s.setPosition(e, box.X, box.Y)
					} else {
						s.setProp(e, "layoutPosition", nil)
					}
				}))
			})
		}
	})
}

// sizeField edits a width or height, or shows it locked when it fills the
// space layout gives it.
func (a *editorApp) sizeField(c *ui.Context, e *ble.Expanded, property, label string) {
	if sizingMode(e.Node, property) == sizeFill {
		layoutCell(c, property, label, formatNumber(a.cv.layoutNumber(e, property))+" · "+sizeFill)
		return
	}
	a.numField(c, e, property, label, 0, 1e6)
}

// autoLayoutSection is how a frame or group lays out its children.
func (a *editorApp) autoLayoutSection(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	if e.Node.Type != "frame" && e.Node.Type != "group" {
		return
	}
	// An absent layout is horizontal on a frame, as the format defines it.
	def := "horizontal"
	if e.Node.Type == "group" {
		def = "none"
	}
	lay, _ := s.Doc.EvalStr(e.Node, "layout", s.Doc.ThemeAt(e))
	if lay == "" {
		lay = def
	}
	auto := lay != "none"
	setLayout := func(value string) {
		a.showError(s.editProps("Set Direction", e, func() { s.setProp(e, "layout", value) }))
	}
	_, sides := e.Node.Value("padding").([]any)
	action := func() {
		tertiary := appPalette(c).tertiary
		if !auto {
			components.IconButton(c, lucide.Plus(), "Add auto layout", components.IconButtonCompact).TextColor(tertiary).OnClick(func() { setLayout("vertical") })
			return
		}
		if !sides {
			components.IconButton(c, lucide.Maximize(), "Set padding per side", components.IconButtonCompact).TextColor(tertiary).OnClick(func() {
				v, _ := s.Doc.EvalNum(e.Node, "padding", s.Doc.ThemeAt(e))
				a.showError(s.editProps("Set padding", e, func() { s.setProp(e, "padding", []any{v, v, v, v}) }))
			})
		}
		components.IconButton(c, lucide.Minus(), "Remove auto layout", components.IconButtonCompact).TextColor(tertiary).OnClick(func() { setLayout("none") })
	}
	sectionWith(c, "Auto layout", sectionOptions{action: action}, func() {
		if auto {
			a.directionSwitch(c, lay, setLayout)
			fieldRow(c, func() {
				a.numField(c, e, "gap", "Gap", 0, 400)
				if !sides {
					a.numField(c, e, "padding", "Pad", 0, 400)
				}
			})
			if sides {
				a.paddingSides(c, e)
			}
			fieldRow(c, func() {
				a.choiceCell(c, e, "justifyContent", "Justify", "start", []string{"start", "center", "end", "space_between", "space_around"})
				a.choiceCell(c, e, "alignItems", "Align", "start", []string{"start", "center", "end"})
			})
		}
		fieldRow(c, func() {
			clip := "off"
			if e.Node.BoolOr("clip", false) {
				clip = "on"
			}
			cellSelect(c, "clip", "Clip", clip, []string{"off", "on"}, func(value string) {
				a.showError(s.editProps("Set clip", e, func() { s.setProp(e, "clip", value == "on") }))
			})
			ui.Row(c).Width(0).Grow(1)
		})
	})
}

// directionSwitch chooses whether a layout runs down or across.
func (a *editorApp) directionSwitch(c *ui.Context, current string, choose func(value string)) {
	p := appPalette(c)
	ui.Row(c.Key("direction")).FillWidth().Padding(2).Gap(2).Radius(6).Background(p.raised).Children(func() {
		for _, d := range []struct {
			value, label string
			icon         func() *ui.SVG
		}{{"vertical", "Vertical layout", lucide.ArrowDown}, {"horizontal", "Horizontal layout", lucide.ArrowRight}} {
			b := components.IconButton(c, d.icon(), d.label, components.IconButtonPlain).Width(0).Grow(1).Height(28).Radius(5).TextColor(p.muted)
			if current == d.value {
				b.Background(p.bg).TextColor(p.text)
			}
			b.OnClick(func() { choose(d.value) })
		}
	})
}

// choiceCell edits a choice stored on the layer.
func (a *editorApp) choiceCell(c *ui.Context, e *ble.Expanded, key, label, def string, options []string) {
	s := a.cv
	current := propStr(s.Session, e, key)
	if current == "" {
		current = def
	}
	cellSelect(c, key, label, current, options, func(value string) {
		a.showError(s.editProps("Set "+label, e, func() { s.setProp(e, key, value) }))
	})
}

// paddingSides edits padding one side at a time.
func (a *editorApp) paddingSides(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	pad := s.Doc.Padding(e.Node, s.Doc.ThemeAt(e))
	side := func(i int, label string) {
		val := pad[i]
		if numberCell(c, "pad-"+label, label, &val, numberOptions{Name: "Padding " + label, Hi: 400, Step: 1}, nil) {
			next := []any{pad[0], pad[1], pad[2], pad[3]}
			next[i] = val
			s.WS.Coalesce("prop:padding:" + e.Path())
			a.showError(s.editProps("Set padding", e, func() { s.setProp(e, "padding", next) }))
		}
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Padding").FontSize(12).TextColor(appPalette(c).muted).Grow(1)
		components.Button(c, "All sides", components.ButtonGhost).Label("Set one padding for all sides").Height(22).Padding(0, 4).OnClick(func() {
			a.showError(s.editProps("Set padding", e, func() { s.setProp(e, "padding", pad[0]) }))
		})
	})
	fieldRow(c, func() { side(0, "T"); side(1, "R") })
	fieldRow(c, func() { side(2, "B"); side(3, "L") })
}

// fillStrokeSection is the layer's fills and its stroke.
func (a *editorApp) fillStrokeSection(c *ui.Context, e *ble.Expanded) {
	list := hasFillList(e)
	o := sectionOptions{}
	if list {
		o.action = func() { a.addFillButton(c, e) }
	}
	sectionWith(c, "Fill & stroke", o, func() {
		switch {
		case list:
			a.fillSection(c, e)
		case e.Node.Type == "icon":
			a.colorField(c, e, "fill", "Color")
		}
		a.strokeSection(c, e)
	})
}

// effectsSection is the layer's effects.
func (a *editorApp) effectsSection(c *ui.Context, e *ble.Expanded) {
	n := len(ble.EffectList(e.Node.Value("effect")))
	o := sectionOptions{action: func() { a.addEffectButton(c, e) }}
	if n > 0 {
		o.count = strconv.Itoa(n)
	}
	sectionWith(c, "Effects", o, func() { a.effectSection(c, e) })
}

// layerMetadata is the text kept with one layer, such as a ticket or a status,
// and who set it.
type layerMetadata struct{ text string }

// layerMetadataSection edits the notes kept on the layer for people and agents.
func (a *editorApp) layerMetadataSection(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	node := s.DocNode(e)
	if node == nil || node.ID == "" {
		return
	}
	id := node.ID
	meta := s.Doc.LayerMetadata(id)
	add := func() {
		key := ble.NormalizeMetadataKey(a.layerMetaKey)
		if key == "" {
			return
		}
		if err := s.WS.SetLayerMetadata(id, key, a.layerMetaValue, ble.MetadataByPerson); err != nil {
			s.Status = err.Error()
			return
		}
		a.layerMetaKey, a.layerMetaValue = "", ""
	}
	o := sectionOptions{action: func() {
		components.IconButton(c, lucide.Plus(), "Add metadata", components.IconButtonCompact).TextColor(appPalette(c).tertiary).OnClick(func() {
			if strings.TrimSpace(a.layerMetaKey) != "" {
				add()
				return
			}
			// A fresh key field takes the focus when it is created.
			a.layerMetaFocus++
		})
	}}
	if len(meta) > 0 {
		o.count = strconv.Itoa(len(meta))
	}
	p := appPalette(c)
	sectionWith(c, "Metadata", o, func() {
		for _, key := range slices.Sorted(maps.Keys(meta)) {
			entry := meta[key]
			cell := inspectorCell(c, "layer-meta-"+id+"-"+key, cellHeight).FillWidth().Gap(8)
			cell.Children(func() {
				components.Text(c, key).Font(monoFont).FontSize(12).TextColor(p.muted).Width(88).SingleLine()
				draft := ui.Local(cell, "draft", func() layerMetadata { return layerMetadata{text: entry.Value} })
				value := ui.Local(cell, "value", func() string { return entry.Value })
				if *value != entry.Value {
					*value, draft.text = entry.Value, entry.Value
				}
				input := ui.TextInputBase(c.Key("value"), &draft.text).Grow(1).MinWidth(0).Label(key)
				if input.Changed() {
					s.WS.Coalesce("layermeta:" + id + ":" + key)
					if err := s.WS.SetLayerMetadata(id, key, draft.text, ble.MetadataByPerson); err != nil {
						s.Status = err.Error()
					}
					*value = draft.text
				}
				if !input.Focused() {
					draft.text = entry.Value
				}
				ui.Row(c).Size(24, 24).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					if cell.Hovered() {
						components.IconButton(c, lucide.X(), "Remove "+key, components.IconButtonCompact).TextColor(p.tertiary).OnClick(func() {
							if err := s.WS.RemoveLayerMetadata(id, key); err != nil {
								s.Status = err.Error()
							}
						})
						return
					}
					icon, label := lucide.User(), "Set by a person"
					if entry.By == ble.MetadataByAgent {
						icon, label = lucide.Bot(), "Set by an agent"
					}
					components.Icon(c, icon).Size(14, 14).TextColor(p.tertiary).Label(label)
				})
			})
		}
		cell := lockedCell(c, "layer-meta-add", cellHeight).FillWidth()
		cell.Children(func() {
			key := ui.TextInputBase(c.Key("key-"+strconv.Itoa(a.layerMetaFocus)), &a.layerMetaKey).Width(88).Label("Metadata key").Placeholder("key").FontSize(12)
			if a.layerMetaFocus > 0 {
				key.AutoFocus()
			}
			value := ui.TextInputBase(c.Key("value"), &a.layerMetaValue).Grow(1).MinWidth(0).Label("Metadata value").Placeholder("value")
			if key.Submitted() || value.Submitted() {
				add()
			}
			components.Icon(c, lucide.CornerDownLeft()).Size(14, 14).TextColor(p.tertiary)
		})
	})
}

// designSummary is what the Properties panel shows with nothing selected.
func (a *editorApp) designSummary(c *ui.Context) {
	s := a.cv
	p := appPalette(c)
	system, imports := "None", "None"
	if own := s.Doc.DesignSystem(); own != nil {
		system = own.Title
	}
	files := make([]string, 0, len(s.Doc.Imports))
	for _, alias := range slices.Sorted(maps.Keys(s.Doc.Imports)) {
		files = append(files, filepath.Base(s.Doc.Imports[alias]))
		if lib := s.Doc.Library(alias); lib != nil && lib.DesignSystem() != nil && system == "None" {
			system = lib.DesignSystem().Title
		}
	}
	if len(files) > 0 {
		imports = strings.Join(files, ", ")
	}
	mode := "None"
	theme := s.Doc.DefaultTheme()
	for _, alias := range slices.Sorted(maps.Keys(s.Doc.Imports)) {
		if lib := s.Doc.Library(alias); lib != nil && len(theme) == 0 {
			theme = lib.DefaultTheme()
		}
	}
	if values := slices.Sorted(maps.Values(theme)); len(values) > 0 {
		mode = strings.Join(values, ", ")
	}
	ui.Column(c).FillWidth().Gap(8).Padding(0, 0, 16).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		components.Text(c, "Design").FontSize(13).FontWeight(500)
		for _, row := range [][2]string{{"Design system", system}, {"Imports", imports}, {"Mode", mode}} {
			ui.Row(c.Key("design-" + row[0])).FillWidth().Gap(8).Children(func() {
				components.Text(c, row[0]).FontSize(13).TextColor(p.muted).Grow(1).SingleLine()
				components.Text(c, row[1]).FontSize(13).MinWidth(0).SingleLine().Tooltip(row[1])
			})
		}
	})
}
