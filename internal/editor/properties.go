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

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// lockedCell is the surface of a field the person cannot type into: outlined,
// with no fill.
func lockedCell(key string, height float32) ui.Element {
	return ui.Row().Key(key).Style(style.MinWidth(0), style.Height(height), style.Padding(0, 8), style.Gap(8), style.Align(style.Center), style.Radius(6), style.BorderWidth(1), style.BorderColor(appPalette().border))
}

func lockIcon() {
	components.Icon(lucide.Lock()).Style(style.Width(14), style.Height(14), style.TextColor(appPalette().tertiary))
}

func tokenIcon() {
	components.Icon(lucide.Hexagon()).Style(style.Width(14), style.Height(14), style.TextColor(appPalette().accent))
}

// tokenCell shows a field whose value comes from a token. Choosing it opens
// the choices to swap the token, detach the value from it or go to where it is
// defined. leading and trailing add to the cell's two ends.
func (a *editorApp) tokenCell(key, label, name, kind, resolved string, height float32, leading, trailing func(), bind func(ref string), unlink func()) ui.Element {
	p := appPalette()
	cell := components.Button("", components.ButtonGhost).Key(key).Label("Bound "+label+" to $"+name).Tooltip("$"+name+" = "+resolved).
		Style(style.Height(height), style.Padding(0, 8), style.Radius(6), style.BorderWidth(1), style.BorderColor(p.border), style.MinWidth(0))
	cell.PopoverMenuButton(func(m *ui.Menu) {
		m.Submenu("Change token…", func(m *ui.Menu) {
			refs := tokenReferences(a.cv.Doc, kind)
			if len(refs) == 0 {
				m.Item("No applicable tokens").Disabled(true)
			}
			for _, ref := range refs {
				m.Item(ref).Checked("$"+name == ref).OnClick(act(func() { bind(ref) }))
			}
		})
		m.Item("Detach").OnClick(act(unlink))
		m.Item("Go to token").OnClick(act(func() { a.goToToken(name) }))
	})
	cell.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
			if leading != nil {
				leading()
			}
			tokenIcon()
			components.Text(tokenName(name)).Style(style.Font(monoFont), style.FontSize(12), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if trailing != nil {
				trailing()
			}
			lockIcon()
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
func cellSelect(key, label string, current func() string, options []string, choose func(value string)) {
	names := make([]string, len(options))
	for i, option := range options {
		names[i] = optionName(option)
	}
	shown := bound(func() string { return optionName(current()) }, func(name string) {
		choose(options[slices.Index(names, name)])
	})
	inspectorCell("cell-"+key, cellHeight).Style(style.Width(0), style.Grow(1)).Children(func() {
		cellLabel(label)
		ui.Select(shown, names).Key("value").Style(style.Grow(1), style.MinWidth(0), style.Height(cellHeight-2), style.Background(appPalette().raised), style.BorderWidth(1), style.BorderColor(appPalette().raised)).Label(label)
	})
}

// layerHeader names the layer and offers what to do with it as a whole: walk
// up to its parents, make it a component, or work with the component it is an
// instance of.
func (a *editorApp) layerHeader(e *ble.Expanded) {
	s := a.cv
	p := appPalette()
	var trail []*ble.Expanded
	for cur := e.Parent; cur != nil && len(trail) < 2; cur = cur.Parent {
		trail = append(trail, cur)
	}
	ref, path := s.RefOwner(e)
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		components.Icon(layerIcon(e.Node)).Style(style.Width(16), style.Height(16), style.TextColor(p.muted))
		name := bound(func() string { return propStr(s.Session, a.fresh(e), "name") }, func(v string) {
			s.WS.Coalesce("prop:name:" + e.Path())
			a.showError(s.editProps("Set Name", a.fresh(e), func() { s.setProp(a.fresh(e), "name", v) }))
		})
		ui.TextInputBase(name).Placeholder(live(func() string { return a.fresh(e).Node.Label() })).Key("layer-name-"+e.Path()).Style(style.Grow(1), style.MinWidth(0), style.FontSize(14), style.FontWeight(500)).Label("Name")
		components.Text(strings.ToUpper(e.Node.Type[:1])+e.Node.Type[1:]).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
		ui.DynamicOn(live(func() string {
			switch cur := a.fresh(e); {
			case cur.Node.Reusable():
				return "component"
			case s.canCreateComponent(cur):
				return "create"
			}
			return ""
		}), func(state string) {
			switch state {
			case "component":
				components.Icon(lucide.Component()).Style(style.Width(16), style.Height(16), style.TextColor(p.accent)).Label("Component")
			case "create":
				components.IconButton(lucide.Component(), "Create component", components.IconButtonCompact).Style(style.TextColor(p.muted)).OnClick(s.createComponent)
			}
		})
		components.IconButton(lucide.Ellipsis(), "Layer actions", components.IconButtonCompact).Style(style.TextColor(p.muted)).PopoverMenuButton(func(m *ui.Menu) {
			items := 0
			for i := len(trail) - 1; i >= 0; i-- {
				parent := trail[i]
				items++
				m.Item("Select parent " + parent.Node.Label()).OnClick(act(func() {
					s.Sel = []string{parent.Path()}
					s.reveal = parent.Path()
				}))
			}
			if ref != nil && path == "" {
				items += 2
				m.Item("Go to component").OnClick(act(s.goToComponent))
				m.Item("Detach instance").OnClick(act(s.detachInstance))
			}
			if items == 0 {
				m.Item("No actions").Disabled(true)
			}
		})
	})
}

// fieldLegend explains how fields are drawn.
func (a *editorApp) fieldLegend() {
	p := appPalette()
	item := func(mark func(), label string) {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			mark()
			components.Text(label).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
		})
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(16), style.Align(style.Center)).Children(func() {
		item(func() {
			ui.Box().Style(style.Width(12), style.Height(12), style.Radius(3), style.Background(p.raised))
		}, "Editable")
		item(func() { tokenIcon() }, "Token, locked")
		item(func() { lockIcon() }, "Set by layout")
	})
}

// layoutNumber is a position or size as layout placed it.
func (s *canvas) layoutNumber(e *ble.Expanded, property string) float64 {
	v, _ := s.computedNumber(e, property, nil)
	return v
}

// layoutCell shows a value layout sets, so it cannot be typed.
func layoutCell(key, label string, value func() string) {
	p := appPalette()
	ui.Row().Key(key).Style(style.Width(0), style.Grow(1), style.MinWidth(0), style.Height(cellHeight), style.Padding(0, 8), style.Gap(8), style.Align(style.Center)).Children(func() {
		cellLabel(label)
		ui.Text(live(value)).Style(style.FontSize(13), style.TextColor(p.muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Label(label + " set by layout")
		lockIcon()
	})
}

// positionStructure is what decides which fields the Position and size
// section shows.
type positionStructure struct {
	flow, inLayout, widthFill, heightFill bool
}

// positionSection is where the layer sits and how big it is.
func (a *editorApp) positionSection(e *ble.Expanded) {
	s := a.cv
	structure := func() positionStructure {
		e := a.fresh(e)
		flow := s.inFlow(e)
		return positionStructure{
			flow:       flow,
			inLayout:   e.Parent != nil && e.Parent.Node.Type == "frame" && (flow || e.Node.Str("layoutPosition") == "absolute"),
			widthFill:  sizingMode(e.Node, "width") == sizeFill,
			heightFill: sizingMode(e.Node, "height") == sizeFill,
		}
	}
	o := sectionOptions{}
	if structure().flow {
		o.hint = "In auto layout"
	}
	sectionWith("Position and size", o, func() {
		ui.DynamicOn(live(structure), func(st positionStructure) {
			e := a.fresh(e)
			fieldRow(func() {
				if st.flow {
					layoutCell("x", "X", func() string { return formatNumber(s.layoutNumber(a.fresh(e), "x")) })
					layoutCell("y", "Y", func() string { return formatNumber(s.layoutNumber(a.fresh(e), "y")) })
					return
				}
				a.numField(e, "x", "X", -1e6, 1e6)
				a.numField(e, "y", "Y", -1e6, 1e6)
			})
			fieldRow(func() {
				a.sizeField(e, "width", "W", st.widthFill)
				a.sizeField(e, "height", "H", st.heightFill)
			})
			a.sizingModes(e, st.flow)
			fieldRow(func() {
				a.numField(e, "rotation", "Rotate", -360, 360)
				a.numField(e, "cornerRadius", "Radius", 0, 500)
			})
			if st.inLayout {
				absolute := bound(func() bool { return !s.inFlow(a.fresh(e)) }, func(on bool) {
					e := a.fresh(e)
					box := s.layout().Boxes[e]
					a.showError(s.WS.EditSimple("Set absolute position", func(_ *ble.Document) {
						if on {
							s.setProp(e, "layoutPosition", "absolute")
							s.setPosition(e, box.X, box.Y)
						} else {
							s.setProp(e, "layoutPosition", nil)
						}
					}))
				})
				ui.Checkbox(absolute, "Absolute position")
			}
		})
	})
}

// sizeField edits a width or height, or shows it locked when it fills the
// space layout gives it.
func (a *editorApp) sizeField(e *ble.Expanded, property, label string, fill bool) {
	if fill {
		layoutCell(property, label, func() string { return formatNumber(a.cv.layoutNumber(a.fresh(e), property)) + " · " + sizeFill })
		return
	}
	a.numField(e, property, label, 0, 1e6)
}

// autoLayoutStructure is what decides which fields the Auto layout section
// shows.
type autoLayoutStructure struct {
	layout string
	sides  bool
}

// autoLayoutSection is how a frame or group lays out its children.
func (a *editorApp) autoLayoutSection(e *ble.Expanded) {
	s := a.cv
	if e.Node.Type != "frame" && e.Node.Type != "group" {
		return
	}
	structure := func() autoLayoutStructure {
		e := a.fresh(e)
		// An absent layout is horizontal on a frame, as the format defines it.
		def := "horizontal"
		if e.Node.Type == "group" {
			def = "none"
		}
		lay, _ := s.Doc.EvalStr(e.Node, "layout", s.Doc.ThemeAt(e))
		if lay == "" {
			lay = def
		}
		_, sides := e.Node.Value("padding").([]any)
		return autoLayoutStructure{layout: lay, sides: sides}
	}
	setLayout := func(value string) {
		e := a.fresh(e)
		a.showError(s.editProps("Set Direction", e, func() { s.setProp(e, "layout", value) }))
	}
	action := func() {
		tertiary := appPalette().tertiary
		ui.DynamicOn(live(structure), func(st autoLayoutStructure) {
			if st.layout == "none" {
				components.IconButton(lucide.Plus(), "Add auto layout", components.IconButtonCompact).Style(style.TextColor(tertiary)).OnClick(func() { setLayout("vertical") })
				return
			}
			if !st.sides {
				components.IconButton(lucide.Maximize(), "Set padding per side", components.IconButtonCompact).Style(style.TextColor(tertiary)).OnClick(func() {
					e := a.fresh(e)
					v, _ := s.Doc.EvalNum(e.Node, "padding", s.Doc.ThemeAt(e))
					a.showError(s.editProps("Set padding", e, func() { s.setProp(e, "padding", []any{v, v, v, v}) }))
				})
			}
			components.IconButton(lucide.Minus(), "Remove auto layout", components.IconButtonCompact).Style(style.TextColor(tertiary)).OnClick(func() { setLayout("none") })
		})
	}
	sectionWith("Auto layout", sectionOptions{action: action}, func() {
		ui.DynamicOn(live(structure), func(st autoLayoutStructure) {
			e := a.fresh(e)
			if st.layout != "none" {
				a.directionSwitch(st.layout, setLayout)
				fieldRow(func() {
					a.numField(e, "gap", "Gap", 0, 400)
					if !st.sides {
						a.numField(e, "padding", "Pad", 0, 400)
					}
				})
				if st.sides {
					a.paddingSides(e)
				}
				fieldRow(func() {
					a.choiceCell(e, "justifyContent", "Justify", "start", []string{"start", "center", "end", "space_between", "space_around"})
					a.choiceCell(e, "alignItems", "Align", "start", []string{"start", "center", "end"})
				})
			}
			fieldRow(func() {
				clip := func() string {
					if a.fresh(e).Node.BoolOr("clip", false) {
						return "on"
					}
					return "off"
				}
				cellSelect("clip", "Clip", clip, []string{"off", "on"}, func(value string) {
					e := a.fresh(e)
					a.showError(s.editProps("Set clip", e, func() { s.setProp(e, "clip", value == "on") }))
				})
				ui.Row().Style(style.Width(0), style.Grow(1))
			})
		})
	})
}

// directionSwitch chooses whether a layout runs down or across.
func (a *editorApp) directionSwitch(current string, choose func(value string)) {
	p := appPalette()
	ui.Row().Key("direction").Style(style.Width(style.Fill), style.Padding(2), style.Gap(2), style.Radius(6), style.Background(p.raised)).Children(func() {
		for _, d := range []struct {
			value, label string
			icon         func() *ui.SVG
		}{{"vertical", "Vertical layout", lucide.ArrowDown}, {"horizontal", "Horizontal layout", lucide.ArrowRight}} {
			b := components.IconButton(d.icon(), d.label, components.IconButtonPlain).Style(style.Width(0), style.Grow(1), style.Height(28), style.Radius(5), style.TextColor(p.muted))
			if current == d.value {
				b.Style(style.Background(p.bg), style.TextColor(p.text))
			}
			b.OnClick(func() { choose(d.value) })
		}
	})
}

// choiceCell edits a choice stored on the layer.
func (a *editorApp) choiceCell(e *ble.Expanded, key, label, def string, options []string) {
	s := a.cv
	current := func() string {
		if v := propStr(s.Session, a.fresh(e), key); v != "" {
			return v
		}
		return def
	}
	cellSelect(key, label, current, options, func(value string) {
		e := a.fresh(e)
		a.showError(s.editProps("Set "+label, e, func() { s.setProp(e, key, value) }))
	})
}

// paddingSides edits padding one side at a time.
func (a *editorApp) paddingSides(e *ble.Expanded) {
	s := a.cv
	pad := func() [4]float64 {
		e := a.fresh(e)
		return s.Doc.Padding(e.Node, s.Doc.ThemeAt(e))
	}
	side := func(i int, label string) {
		numberCell("pad-"+label, label, func() float64 { return pad()[i] }, func(v float64) {
			next := pad()
			next[i] = v
			e := a.fresh(e)
			s.WS.Coalesce("prop:padding:" + e.Path())
			a.showError(s.editProps("Set padding", e, func() { s.setProp(e, "padding", []any{next[0], next[1], next[2], next[3]}) }))
		}, numberOptions{Name: "Padding " + label, Hi: 400, Step: 1}, nil)
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
		components.Text("Padding").Style(style.FontSize(12), style.TextColor(appPalette().muted), style.Grow(1))
		components.Button("All sides", components.ButtonGhost).Label("Set one padding for all sides").Style(style.Height(22), style.Padding(0, 4)).OnClick(func() {
			e := a.fresh(e)
			a.showError(s.editProps("Set padding", e, func() { s.setProp(e, "padding", pad()[0]) }))
		})
	})
	fieldRow(func() { side(0, "T"); side(1, "R") })
	fieldRow(func() { side(2, "B"); side(3, "L") })
}

// fillStrokeSection is the layer's fills and its stroke.
func (a *editorApp) fillStrokeSection(e *ble.Expanded) {
	list := hasFillList(e)
	o := sectionOptions{}
	if list {
		o.action = func() { a.addFillButton(e) }
	}
	sectionWith("Fill & stroke", o, func() {
		switch {
		case list:
			a.fillSection(e)
		case e.Node.Type == "icon":
			a.colorField(e, "fill", "Color")
		}
		a.strokeSection(e)
	})
}

// effectsSection is the layer's effects.
func (a *editorApp) effectsSection(e *ble.Expanded) {
	n := len(ble.EffectList(e.Node.Value("effect")))
	o := sectionOptions{action: func() { a.addEffectButton(e) }}
	if n > 0 {
		o.count = strconv.Itoa(n)
	}
	sectionWith("Effects", o, func() { a.effectSection(e) })
}

// layerMetadataSection edits the notes kept on the layer for people and agents.
func (a *editorApp) layerMetadataSection(e *ble.Expanded) {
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
		components.IconButton(lucide.Plus(), "Add metadata", components.IconButtonCompact).Style(style.TextColor(appPalette().tertiary)).OnClick(func() {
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
	p := appPalette()
	metaKeys := func() string { return strings.Join(slices.Sorted(maps.Keys(s.Doc.LayerMetadata(id))), "\x00") }
	sectionWith("Metadata", o, func() {
		ui.DynamicOn(live(metaKeys), func(keys string) {
			if keys == "" {
				return
			}
			for _, key := range strings.Split(keys, "\x00") {
				a.metadataRow(id, key)
			}
		})
		cell := lockedCell("layer-meta-add", cellHeight).Style(style.Width(style.Fill))
		cell.Children(func() {
			// A fresh key field takes the focus when it is created.
			ui.DynamicOn(live(func() int { return a.layerMetaFocus }), func(focus int) {
				text := bound(func() string { return a.layerMetaKey }, func(v string) { a.layerMetaKey = v })
				key := ui.TextInputBase(text).Placeholder("key").OnSubmit(add).Key("key-"+strconv.Itoa(focus)).Style(style.Width(88), style.FontSize(12)).Label("Metadata key")
				if focus > 0 {
					key.AutoFocus()
				}
			})
			text := bound(func() string { return a.layerMetaValue }, func(v string) { a.layerMetaValue = v })
			ui.TextInputBase(text).Placeholder("value").OnSubmit(add).Key("value").Style(style.Grow(1), style.MinWidth(0)).Label("Metadata value")
			components.Icon(lucide.CornerDownLeft()).Style(style.Width(14), style.Height(14), style.TextColor(p.tertiary))
		})
	})
}

// metadataRow edits the value kept under key on layer id. A person's
// pointer over the row swaps who set it for the button that removes it.
func (a *editorApp) metadataRow(id, key string) {
	s := a.cv
	p := appPalette()
	entry := func() ble.MetadataEntry { return s.Doc.LayerMetadata(id)[key] }
	cell := inspectorCell("layer-meta-"+id+"-"+key, cellHeight).Style(style.Width(style.Fill), style.Gap(8))
	cell.Children(func() {
		components.Text(key).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(p.muted), style.Width(88), style.SingleLine(true))
		value := bound(func() string { return entry().Value }, func(v string) {
			s.WS.Coalesce("layermeta:" + id + ":" + key)
			if err := s.WS.SetLayerMetadata(id, key, v, ble.MetadataByPerson); err != nil {
				s.Status = err.Error()
			}
		})
		ui.TextInputBase(value).Key("value").Style(style.Grow(1), style.MinWidth(0)).Label(key)
		ui.Row().Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.DynamicOn(live(func() string { return entry().By }), func(by string) {
				icon, label := lucide.User(), "Set by a person"
				if by == ble.MetadataByAgent {
					icon, label = lucide.Bot(), "Set by an agent"
				}
				components.Icon(icon).Style(style.Width(14), style.Height(14), style.TextColor(p.tertiary), style.GroupHover(style.Opacity(0))).Label(label)
			})
			components.IconButton(lucide.X(), "Remove "+key, components.IconButtonCompact).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.TextColor(p.tertiary), style.Opacity(0), style.GroupHover(style.Opacity(1)), style.FocusVisible(style.Opacity(1))).OnClick(func() {
				if err := s.WS.RemoveLayerMetadata(id, key); err != nil {
					s.Status = err.Error()
				}
			})
		})
	})
}

// designSummary is what the Properties panel shows with nothing selected.
func (a *editorApp) designSummary() { rebuilt(a.designSummaryRows) }

func (a *editorApp) designSummaryRows() {
	s := a.cv
	p := appPalette()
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
	ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.BorderWidth(1), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border), style.Padding(0, 0, 16)).Children(func() {
		components.Text("Design").Style(style.FontSize(13), style.FontWeight(500))
		for _, row := range [][2]string{{"Design system", system}, {"Imports", imports}} {
			ui.Row().Key("design-"+row[0]).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				components.Text(row[0]).Style(style.FontSize(13), style.TextColor(p.muted), style.Grow(1), style.SingleLine(true))
				components.Text(row[1]).Style(style.FontSize(13), style.MinWidth(0), style.SingleLine(true)).Tooltip(row[1])
			})
		}
	})
}
