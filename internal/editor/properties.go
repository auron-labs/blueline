package editor

// properties.go: the Properties panel's sections for one layer, and the
// summary of the design shown when nothing is selected. A field is filled when
// the person can edit it, with a hexagon when a token sets it; a value layout
// sets is plain muted text.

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

func tokenIcon() {
	components.Icon(lucide.Hexagon()).Style(style.Width(14), style.Height(14), style.TextColor(appPalette().accent))
}

// tokenCell shows a field whose value comes from a token. Choosing it opens
// the choices to swap the token, detach the value from it or go to where it is
// defined. leading and trailing add to the cell's two ends.
func (a *editorApp) tokenCell(key, label, name, kind, resolved string, height float32, leading, trailing func(), bind func(ref string), unlink func()) ui.Element {
	p := appPalette()
	cell := components.Button("", components.ButtonGhost).Key(key).Label("Bound "+label+" to $"+name).Tooltip("$"+name+" = "+resolved).
		Style(style.Height(height), style.Padding(0, 8), style.Radius(6), style.Background(p.raised), style.MinWidth(0))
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

// nodeInspector is the properties of one layer, grouped by what each value
// changes: its layout, what only its kind has, its appearance and then paint.
func (a *editorApp) nodeInspector(e *ble.Expanded) {
	a.layerHeader(e)
	a.layoutSection(e)
	a.overridesSection(e)
	a.slotSection(e)
	a.kindSections(e)
	a.appearanceSection(e)
	a.fillSection(e)
	a.strokeSection(e)
	a.effectsSection(e)
	if len(e.Children) > 0 {
		a.selectionColorsSection([]*ble.Expanded{e})
	}
	a.layerMetadataSection(e)
}

// layerHeader names the layer and shows what it is and how it stands in code,
// with its visibility and the actions on it as a whole.
func (a *editorApp) layerHeader(e *ble.Expanded) {
	s := a.cv
	p := appPalette()
	ref, path := s.RefOwner(e)
	kind := strings.ToUpper(e.Node.Type[:1]) + e.Node.Type[1:]
	ui.Column().Style(style.Width(style.Fill), style.Gap(2), style.Padding(0, 0, 12), style.BorderWidth(1), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Icon(layerIcon(e.Node)).Style(style.Width(16), style.Height(16), style.TextColor(p.muted))
			name := bound(func() string { return propStr(s.Session, a.fresh(e), "name") }, func(v string) {
				s.WS.Coalesce("prop:name:" + e.Path())
				a.showError(s.editProps("Set Name", a.fresh(e), func() { s.setProp(a.fresh(e), "name", v) }))
			})
			ui.TextInputBase(name).Placeholder(live(func() string { return a.fresh(e).Node.Label() })).Key("layer-name-"+e.Path()).Style(style.Grow(1), style.MinWidth(0), style.FontSize(14), style.FontWeight(500)).Label("Name")
			a.visibilityButton(e)
			components.IconButton(lucide.Ellipsis(), "Layer actions", components.IconButtonCompact).Style(style.TextColor(p.muted)).PopoverMenuButton(a.layerActions)
		})
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(22), style.Gap(8), style.Align(style.Center), style.Padding(0, 0, 0, 24)).Children(func() {
			if ref != nil {
				a.componentLink(ref)
			} else {
				components.Text(kind).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			}
			ui.Spacer().Style(style.Grow(1))
			a.implementationStatus(e)
		})
		a.implementationDetail(e)
		if path != "" {
			components.Text("Descendant "+path+" — edits write overrides").Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
		}
	})
}

// componentLink names the component an instance comes from and goes to it.
func (a *editorApp) componentLink(ref *ble.Node) {
	p := appPalette()
	name := ref.RefID()
	if origin := a.cv.Doc.Reusable(name); origin != nil {
		name = origin.Label()
	}
	link := components.Button("", components.ButtonGhost).Label("Go to component "+name).Style(style.Height(22), style.Padding(0), style.MinWidth(0), style.Shrink(1))
	link.Children(func() {
		ui.Row().Style(style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
			components.Text(name).Style(style.FontSize(12), style.TextColor(p.muted), style.MinWidth(0), style.SingleLine(true))
			components.Icon(lucide.ArrowUpRight()).Style(style.Width(12), style.Height(12), style.TextColor(p.muted))
		})
	})
	link.OnClick(a.cv.goToComponent)
}

// visibilityButton shows or hides the layer on the canvas.
func (a *editorApp) visibilityButton(e *ble.Expanded) {
	s := a.cv
	visible := func() bool { return a.fresh(e).Node.BoolOr("enabled", true) }
	ui.DynamicOn(live(visible), func(on bool) {
		icon, label := lucide.Eye(), "Hide selection"
		if !on {
			icon, label = lucide.EyeOff(), "Show selection"
		}
		components.IconButton(icon, label, components.IconButtonCompact).Style(style.TextColor(appPalette().muted)).OnClick(func() {
			e := a.fresh(e)
			a.showError(s.editProps("Set visible", e, func() { s.setProp(e, "enabled", !on) }))
		})
	})
}

// layerActions is what can be done with the selected layers as a whole: walk
// up to a layer's parents, work with the component it is an instance of,
// group, make a component, duplicate or delete.
func (a *editorApp) layerActions(m *ui.Menu) {
	s := a.cv
	sel := s.SelectionNodes()
	if len(sel) == 1 {
		var trail []*ble.Expanded
		for cur := sel[0].Parent; cur != nil && len(trail) < 2; cur = cur.Parent {
			trail = append(trail, cur)
		}
		for _, parent := range slices.Backward(trail) {
			m.Item("Select parent " + parent.Node.Label()).OnClick(act(func() {
				s.Sel = []string{parent.Path()}
				s.reveal = parent.Path()
			}))
		}
		ref, path := s.RefOwner(sel[0])
		if ref != nil && path == "" {
			m.Item("Go to component").OnClick(act(s.goToComponent))
			m.Item("Detach instance").OnClick(act(s.detachInstance))
		}
		if len(trail) > 0 || ref != nil && path == "" {
			m.Separator()
		}
	}
	m.Item("Group (⌘G)").OnClick(act(s.groupSelection))
	m.Item("Create component").Disabled(len(sel) == 1 && sel[0].Node.Reusable()).OnClick(act(s.createComponent))
	m.Item("Duplicate (⌘D)").OnClick(act(s.duplicate))
	m.Item("Delete").OnClick(act(s.deleteSelection))
}

// kindSections holds what only one kind of layer has.
func (a *editorApp) kindSections(e *ble.Expanded) {
	s := a.cv
	switch e.Node.Type {
	case "icon":
		propertySection("Icon", func() { a.iconPicker(e) })
	case "text", "note":
		propertySection("Typography", func() { a.typographyFields(e) })
	case "polygon":
		propertySection("Geometry", func() {
			fieldRow(func() { a.numField(e, "polygonCount", "Sides", 3, 24) })
		})
	case "path":
		propertySection("Geometry", func() {
			components.Button("Edit points", components.ButtonSecondary).Style(style.Width(style.Fill)).OnClick(func() { s.enterPathEdit(e) })
		})
	case "browser":
		propertySection("Browser", func() { a.browserFields(e) })
	case "script":
		propertySection("Script", func() { a.scriptFields(e) })
	}
}

// typographyFields are what a text or note layer says and how it is set.
func (a *editorApp) typographyFields(e *ble.Expanded) {
	note := e.Node.Type == "note"
	a.strField(e, "content", "Content")
	a.inspectorField(e, "fontFamily", "Font", "font", 0, 0)
	a.missingFontNote(e)
	fieldRow(func() {
		a.numField(e, "fontSize", "Size", 1, 400)
		a.numField(e, "fontWeight", "Weight", 1, 1000)
	})
	fieldRow(func() {
		a.numField(e, "lineHeight", "Line", 0, 10)
		a.numField(e, "letterSpacing", "Spacing", -20, 100)
	})
	if note {
		a.colorField(e, "fill", "Color")
		a.colorField(e, "color", "Note color")
	}
	a.strField(e, "fontStyle", "Style")
	a.selectField(e, "textAlign", "Align", "left", []string{"left", "center", "right", "justify"})
	a.selectField(e, "textGrowth", "Resize", "auto", []string{"auto", "fixed-width", "fixed-width-height"})
}

// browserFields are a browser layer's saved page and its live window.
func (a *editorApp) browserFields(e *ble.Expanded) {
	s := a.cv
	cur := a.current(e)
	a.strField(e, "url", "URL")
	fieldRow(func() { a.numField(e, "zoom", "Zoom", 0.25, 4) })
	ui.Row().Style(style.Gap(4)).Children(func() {
		for _, d := range []struct {
			label         string
			width, height float64
		}{{"Desktop", 1280, 800}, {"Tablet", 768, 1024}, {"Phone", 390, 844}} {
			components.Button(d.label, components.ButtonSecondary).Key("dev-" + d.label).OnClick(func() {
				s.SetBrowserDevice(cur(), d.width, d.height)
			})
		}
	})
	components.Button("Open live view", components.ButtonSecondary).OnClick(func() {
		s.OpenBrowserWindow(cur())
	})
	ui.Show(live(func() bool { return s.BrowserPage(cur()) != nil }), func() {
		components.Button("Import page as layers", components.ButtonSecondary).OnClick(func() {
			if e := cur(); e != nil {
				a.importNodePage(s.BrowserPage(e), e)
			}
		})
		ui.Text(live(func() string {
			if p := s.BrowserPage(cur()); p != nil {
				return "Live: " + p.URL()
			}
			return ""
		}))
	})
}

// scriptFields are a script layer's file and inputs, and its conversion to layers.
func (a *editorApp) scriptFields(e *ble.Expanded) {
	s := a.cv
	cur := a.current(e)
	a.strField(e, "scriptUri", "File")
	ui.DynamicOn(live(func() string { return a.scriptSignature(cur()) }), func(string) { a.scriptInputs(cur) })
	components.Button("Convert to layers", components.ButtonSecondary).OnClick(func() {
		if err := s.WS.ConvertScript(cur().Node, s.Measurer()); err != nil {
			s.Status = err.Error()
		}
	})
}

// appearanceSection is how the layer itself looks: how opaque and rounded it
// is, the modes its frame shows and whether it clips what it holds.
func (a *editorApp) appearanceSection(e *ble.Expanded) {
	s := a.cv
	sectionWith("Appearance", sectionOptions{quiet: true, summary: percentSummary(e.Node)}, func() {
		fieldRow(func() {
			a.inspectorField(e, "opacity", "Opacity", "percent", 0, 100)
			a.numField(e, "cornerRadius", "Radius", 0, 500)
		})
		a.frameThemeSection([]*ble.Expanded{e})
		clip := bound(func() bool { return a.fresh(e).Node.BoolOr("clip", false) }, func(v bool) {
			e := a.fresh(e)
			a.showError(s.editProps("Set clip", e, func() { s.setProp(e, "clip", v) }))
		})
		components.Checkbox(clip, "Clip content")
	})
}

// effectsSection is the layer's effects.
func (a *editorApp) effectsSection(e *ble.Expanded) {
	sectionWith("Effects", sectionOptions{
		empty:  func() bool { return len(ble.EffectList(a.fresh(e).Node.Value("effect"))) == 0 },
		action: func() { a.addEffectButton(e) },
	}, func() { a.effectSection(e) })
}

// layerMetadataSection edits the notes kept on the layer for people and agents.
func (a *editorApp) layerMetadataSection(e *ble.Expanded) {
	s := a.cv
	node := s.DocNode(e)
	if node == nil || node.ID == "" {
		return
	}
	id := node.ID
	add := func() {
		key := ble.NormalizeMetadataKey(a.layerMetaKey)
		if key == "" {
			return
		}
		if err := s.WS.SetLayerMetadata(id, key, a.layerMetaValue, ble.MetadataByPerson); err != nil {
			s.Status = err.Error()
			return
		}
		a.layerMetaKey, a.layerMetaValue, a.layerMetaAdding = "", "", ""
	}
	o := sectionOptions{
		empty: func() bool { return len(s.Doc.LayerMetadata(id)) == 0 && a.layerMetaAdding != id },
		action: func() {
			components.IconButton(lucide.Plus(), "Add metadata", components.IconButtonCompact).Style(style.TextColor(appPalette().tertiary)).OnClick(func() {
				if strings.TrimSpace(a.layerMetaKey) != "" {
					add()
					return
				}
				// A fresh key field takes the focus when it is created.
				a.layerMetaAdding = id
				a.layerMetaFocus++
				collapsedSections["Metadata"] = false
			})
		},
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
		cell := inspectorCell("layer-meta-add", cellHeight).Style(style.Width(style.Fill))
		cell.Children(func() {
			// A fresh key field takes the focus when it is created.
			ui.DynamicOn(live(func() int { return a.layerMetaFocus }), func(focus int) {
				text := bound(func() string { return a.layerMetaKey }, func(v string) { a.layerMetaKey = v })
				key := ui.TextInputBase(text).Placeholder("key").OnSubmit(add).Key("key-"+strconv.Itoa(focus)).Style(style.Width(88), style.FontSize(12)).Label("Metadata key")
				if a.layerMetaAdding == id {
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
