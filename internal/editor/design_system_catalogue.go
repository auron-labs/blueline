package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// Catalogue drafts and preview choices belong to the view, never the saved library.
type catalogueState struct {
	view                                          int
	section, query, details                       string
	preview                                       ble.Theme
	fields                                        map[string]*catalogueDraft
	newType, newAxis, newMode, copyMode, newStyle string
	contractName                                  string
	surface                                       string
	prompt                                        *tokenPrompt
	matrixAxis                                    string
	initialized                                   bool
	revealNotes                                   bool
	picking                                       string // key of the token value whose colour picker is open
}

type catalogueDraft struct{ value, source, err string }

var catalogueSections = []string{"Overview", "Colors", "Typography", "Spacing and shape", "Components"}

// catalogueSectionNames adds the token contract for a component library.
func (a *editorApp) catalogueSectionNames() []string {
	if a.cv.Doc.ComponentLibrary() == nil {
		return catalogueSections
	}
	return append(slices.Clone(catalogueSections), "Contract")
}

func (a *editorApp) systemViewSwitch(c *ui.Context) {
	p := appPalette(c)
	ui.Row(c.Key("system-switch")).FillWidth().Height(48).Padding(0, 16).Gap(12).AlignItems(ui.Center).Background(p.panel).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		components.Tabs(c, &a.catalogue.view, components.TabsSegmented, "Design system", "Canvas")
		ui.Spacer(c).Grow(1)
		components.Button(c, "Import tokens", components.ButtonGhost).OnClick(a.chooseTokenImport)
		components.Button(c, "Export tokens", components.ButtonGhost).OnClick(a.beginTokenExport)
		if a.catalogue.view == 0 {
			components.IconButton(c, lucide.Undo2(), "Undo", components.IconButtonPlain).Disabled(a.cv.WS.UndoLabel() == "").OnClick(func() { a.cv.WS.Undo() })
			components.IconButton(c, lucide.Redo2(), "Redo", components.IconButtonPlain).Disabled(a.cv.WS.RedoLabel() == "").OnClick(func() { a.cv.WS.Redo() })
		}
	})
}

func (a *editorApp) catalogueTheme() ble.Theme {
	theme := ble.Theme{}
	if a.catalogue.preview == nil {
		a.catalogue.preview = ble.Theme{}
	}
	for axis, values := range a.cv.Doc.Themes {
		if len(values) == 0 {
			continue
		}
		mode := a.catalogue.preview[axis]
		if !slices.Contains(values, mode) {
			mode = values[0]
			a.catalogue.preview[axis] = mode
		}
		theme[axis] = mode
	}
	return theme
}

func (a *editorApp) designSystemView(c *ui.Context) {
	p := appPalette(c)
	if !a.catalogue.initialized {
		if a.catalogue.newType == "" {
			a.catalogue.newType = "number"
		}
		if a.catalogue.newAxis == "" {
			a.catalogue.newAxis = "mode"
		}
		if a.catalogue.newStyle == "" {
			a.catalogue.newStyle = "body"
		}
		if a.catalogue.surface == "" {
			a.catalogue.surface = "Auto"
		}
		a.catalogue.initialized = true
	}
	if a.catalogue.section == "" {
		a.catalogue.section = "Overview"
	}
	ui.Column(c.Key("catalogue-sidebar")).Width(240).FillHeight().Background(p.panel).Border(1, p.border).BorderWidth(0, 1, 0, 0).Children(func() {
		ui.Column(c).FillWidth().Padding(16).Children(func() { a.projectNavigation(c) })
		ui.Row(c).Padding(8, 12).Gap(4).Children(func() {
			for _, tab := range []string{"Catalogue", "Agent"} {
				variant := components.ButtonGhost
				if a.sidebarTab == tab || tab == "Catalogue" && a.sidebarTab != "Agent" {
					variant = components.ButtonSecondary
				}
				components.Button(c, tab, variant).OnClick(func() { a.sidebarTab = tab })
			}
		})
		if a.sidebarTab == "Agent" {
			a.agentView(c)
		} else {
			ui.Scroll(c.Key("catalogue-navigation")).Grow(1).FillWidth().Padding(16).Gap(8).Children(func() {
				components.TextBox(c.Key("catalogue-search"), &a.catalogue.query, components.TextBoxOptions{LeadingIcon: lucide.Search()}).Label("Search design system").Placeholder("Search names, groups, notes").FillWidth().MinWidth(0)
				components.Text(c, "Design system").FontSize(10).TextColor(p.muted).Margin(12, 0, 4)
				for _, section := range a.catalogueSectionNames() {
					variant := components.ButtonGhost
					if a.catalogue.section == section {
						variant = components.ButtonSecondary
					}
					components.Button(c.Key("section-"+section), section, variant).FillWidth().Justify(ui.Start).OnClick(func() { a.catalogue.section = section; a.catalogue.query = ""; a.catalogue.details = "" })
				}
				components.Text(c, "Edit tokens here. Create component artwork in Canvas.").Wrap().TextColor(p.muted).Margin(16, 0)
			})
		}
		a.projectFooter(c)
	})
	ui.Column(c.Key("catalogue-main")).Grow(1).MinWidth(0).FillHeight().Children(func() {
		ui.Column(c).FillWidth().Padding(24, 28, 16).Gap(12).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
			components.Text(c, a.cv.Doc.DesignSystem().Title).FontSize(24).Bold().Wrap()
			a.previewControls(c)
		})
		ui.Scroll(c.Key("catalogue-content-"+a.catalogue.section)).Grow(1).FillWidth().MinWidth(0).Padding(24, 28).Gap(24).Children(func() {
			if a.catalogue.query != "" {
				components.Text(c, "Search results for \u201c"+a.catalogue.query+"\u201d").FontSize(16).Bold().Wrap()
			}
			matches := 0
			for _, section := range a.catalogueSectionNames() {
				if a.catalogue.query == "" && a.catalogue.section != section {
					continue
				}
				if a.catalogue.query != "" && !a.catalogueSectionMatches(section) {
					continue
				}
				matches++
				ui.Column(c.Key("content-" + section)).FillWidth().MinWidth(0).Gap(14).Children(func() {
					switch section {
					case "Overview":
						a.catalogueOverview(c)
					case "Colors":
						a.catalogueTokens(c, true)
					case "Typography":
						a.catalogueTypography(c)
					case "Spacing and shape":
						a.catalogueTokens(c, false)
					case "Components":
						a.catalogueComponents(c)
					case "Contract":
						a.catalogueContract(c)
					}
				})
			}
			if matches == 0 {
				components.Text(c, "No matching names, groups or usage notes.").Wrap().TextColor(p.muted)
			}
		})
	})
}

func (a *editorApp) catalogueSectionMatches(section string) bool {
	system := a.cv.Doc.DesignSystem()
	switch section {
	case "Overview":
		return a.matches(system.Title, system.Overview, section)
	case "Colors":
		return len(a.tokenNames(true)) > 0
	case "Spacing and shape":
		return len(a.tokenNames(false)) > 0
	case "Typography":
		for name, style := range system.TextStyles {
			if a.matches(name, style.Group, style.Description) {
				return true
			}
		}
	case "Contract":
		for _, token := range a.cv.Doc.ComponentLibrary().Contract {
			if a.matches(token.Name, token.Type, token.Description) {
				return true
			}
		}
	case "Components":
		for _, node := range a.cv.Doc.Components() {
			notes := system.Components[node.ID]
			if a.matches(node.Label(), node.ID, notes.Group, notes.Description) {
				return true
			}
		}
	}
	return false
}

func (a *editorApp) previewControls(c *ui.Context) {
	theme := a.catalogueTheme()
	ui.Row(c.Key("preview-controls")).FillWidth().Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
		components.Text(c, "Preview").TextColor(appPalette(c).muted)
		if axes := slices.Sorted(maps.Keys(a.cv.Doc.Themes)); len(axes) > 1 {
			ui.Column(c.Key("matrix-axis")).Gap(3).Children(func() {
				components.Text(c, "Table columns").FontSize(10).TextColor(appPalette(c).muted)
				a.catalogueSelect(c, "Table axis", a.catalogueMatrixAxis(), axes, func(value string) { a.catalogue.matrixAxis = value })
			})
		}
		for _, axis := range slices.Sorted(maps.Keys(a.cv.Doc.Themes)) {
			ui.Column(c.Key("preview-" + axis)).Gap(3).Children(func() {
				components.Text(c, axis).FontSize(10).TextColor(appPalette(c).muted)
				a.catalogueSelect(c, "Preview "+axis, theme[axis], a.cv.Doc.Themes[axis], func(value string) { a.catalogue.preview[axis] = value })
			})
		}
		ui.Column(c.Key("preview-surface")).Gap(3).Children(func() {
			components.Text(c, "Surface").FontSize(10).TextColor(appPalette(c).muted)
			a.catalogueSelect(c, "Preview surface", a.catalogue.surface, []string{"Auto", "Light", "Dark"}, func(value string) { a.catalogue.surface = value })
		})
	})
}

func (a *editorApp) catalogueMatrixAxis() string {
	axes := slices.Sorted(maps.Keys(a.cv.Doc.Themes))
	if slices.Contains(axes, a.catalogue.matrixAxis) {
		return a.catalogue.matrixAxis
	}
	if slices.Contains(axes, "mode") {
		return "mode"
	}
	if len(axes) > 0 {
		return axes[0]
	}
	return ""
}

// catalogueSelect draws its popup in the window: a native menu opened from an
// editor window gets no trigger event on X11 and so no grab.
func (a *editorApp) catalogueSelect(c *ui.Context, label, value string, options []string, set func(string)) {
	sel := components.Select(c, &value)
	sel.Trigger.Label(label).MinWidth(110).Children(func() { components.Text(c, value).SingleLine() })
	sel.Popup(func(_ ui.Element) {
		for _, option := range options {
			sel.Item(option).Label(option).Children(func() { components.Text(c, option).SingleLine() })
		}
	})
	if sel.Trigger.Changed() {
		set(value)
	}
}

func (a *editorApp) matches(values ...string) bool {
	return strings.Contains(strings.ToLower(strings.Join(values, " ")), strings.ToLower(strings.TrimSpace(a.catalogue.query)))
}

func (a *editorApp) catalogueHeading(c *ui.Context, title, description string) {
	components.Text(c, title).FontSize(20).Bold()
	if description != "" {
		components.Text(c, description).Wrap().TextColor(appPalette(c).muted)
	}
}

func (a *editorApp) catalogueEdit(label, key string, mutate func(*ble.Document) error) error {
	defer a.cv.WS.Coalesce("")
	if key != "" {
		a.cv.WS.Coalesce("catalogue:" + key)
	} else {
		a.cv.WS.Coalesce("")
	}
	if err := a.cv.WS.Edit(label, mutate); err != nil {
		a.cv.Status = err.Error()
		return err
	}
	return nil
}

func (a *editorApp) editCatalogueField(c *ui.Context, key, label, source string, multiline, submit bool, set func(string) error) ui.Element {
	if a.catalogue.fields == nil {
		a.catalogue.fields = map[string]*catalogueDraft{}
	}
	draft := a.catalogue.fields[key]
	if draft == nil {
		draft = &catalogueDraft{value: source, source: source}
		a.catalogue.fields[key] = draft
	}
	if draft.source != source {
		draft.value, draft.source, draft.err = source, source, ""
	}
	var input ui.Element
	ui.Column(c.Key(key)).FillWidth().MinWidth(0).Gap(3).Children(func() {
		input = components.TextBox(c, &draft.value, components.TextBoxOptions{Multiline: multiline}).Label(label).FillWidth().MinWidth(0)
		commit := func() {
			if draft.value == draft.source {
				return
			}
			previous := draft.source
			draft.source = draft.value
			if err := set(draft.value); err != nil {
				draft.source = previous
				draft.err = err.Error()
			} else {
				draft.err = ""
			}
		}
		if submit {
			input.OnSubmit(commit)
		} else {
			input.OnChange(commit)
		}
		if draft.err != "" {
			components.Text(c, draft.err).Wrap().TextColor(c.Theme().Danger).FontSize(11)
		}
	})
	return input
}

func (a *editorApp) catalogueOverview(c *ui.Context) {
	system := a.cv.Doc.DesignSystem()
	if !a.matches(system.Title, system.Overview, "Overview") {
		return
	}
	a.catalogueHeading(c, "Overview", "Brand guidance for people and the Agent. Changes save with this library.")
	components.Text(c, "Title").Bold()
	a.editCatalogueField(c, "system-title", "System title", system.Title, false, false, func(value string) error {
		return a.catalogueEdit("Edit system title", "title", func(d *ble.Document) error { d.DesignSystem().Title = value; return nil })
	})
	if system.Overview != "" {
		components.Text(c, system.Overview).Wrap().FontSize(15)
	}
	components.Text(c, "Guidance").Bold()
	a.editCatalogueField(c, "system-overview", "Brand guidance", system.Overview, true, false, func(value string) error {
		return a.catalogueEdit("Edit brand guidance", "overview", func(d *ble.Document) error { d.DesignSystem().Overview = value; return nil })
	})
	a.catalogueHeading(c, "Modes", "Copy a mode to start with its values. The first mode on each axis is the saved default.")
	a.modeAuthoring(c)
}

func (a *editorApp) modeAuthoring(c *ui.Context) {
	d := a.cv.Doc
	theme := a.catalogueTheme()
	for _, axis := range slices.Sorted(maps.Keys(d.Themes)) {
		if len(d.Themes[axis]) == 0 {
			continue
		}
		ui.Row(c.Key("default-" + axis)).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			components.Text(c, axis+" · default: "+d.Themes[axis][0]).Grow(1).Wrap()
			components.Button(c, "Set preview as default", components.ButtonSecondary).Label("Set default " + axis).Disabled(theme[axis] == d.Themes[axis][0]).OnClick(func() {
				_ = a.catalogueEdit("Set default mode", "default-"+axis, func(d *ble.Document) error {
					values := d.Themes[axis]
					index := slices.Index(values, theme[axis])
					if index < 0 {
						return errors.New("mode is no longer available")
					}
					d.Themes[axis] = append([]string{values[index]}, append(slices.Clone(values[:index]), values[index+1:]...)...)
					return nil
				})
			})
		})
	}
	ui.Row(c.Key("new-mode-form")).FillWidth().Gap(10).Wrap().AlignItems(ui.End).Children(func() {
		ui.Column(c).Width(150).Gap(4).Children(func() {
			components.Text(c, "Axis")
			components.TextBox(c, &a.catalogue.newAxis, components.TextBoxOptions{}).Label("New mode axis").FillWidth()
		})
		ui.Column(c).Width(150).Gap(4).Children(func() {
			components.Text(c, "New mode")
			components.TextBox(c, &a.catalogue.newMode, components.TextBoxOptions{}).Label("New mode name").Placeholder("e.g. Console").FillWidth()
		})
		values := d.Themes[a.catalogue.newAxis]
		if len(values) > 0 {
			if !slices.Contains(values, a.catalogue.copyMode) {
				a.catalogue.copyMode = values[0]
			}
			ui.Column(c).Gap(4).Children(func() {
				components.Text(c, "Copy values from")
				a.catalogueSelect(c, "Copy mode", a.catalogue.copyMode, values, func(value string) { a.catalogue.copyMode = value })
			})
		}
		components.Button(c, "Add mode", components.ButtonSecondary).OnClick(func() {
			axis, target := strings.TrimSpace(a.catalogue.newAxis), strings.TrimSpace(a.catalogue.newMode)
			if err := a.catalogueEdit("Add mode", "", func(d *ble.Document) error { return d.CopyThemeMode(axis, a.catalogue.copyMode, target) }); err == nil {
				a.catalogue.preview[axis] = target
				a.catalogue.newMode = ""
			}
		})
	})
}

func (a *editorApp) tokenNames(colors bool) []string {
	d := a.cv.Doc
	system := d.DesignSystem()
	var names []string
	for name, variable := range d.Variables {
		if variable == nil || (variable.Type == "color") != colors {
			continue
		}
		metadata := system.Tokens[name]
		if metadata.RenamedTo == "" && a.matches(name, metadata.Group, metadata.Description) {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(x, y string) int {
		if order := strings.Compare(system.Tokens[x].Group, system.Tokens[y].Group); order != 0 {
			return order
		}
		return strings.Compare(x, y)
	})
	return names
}

func (a *editorApp) catalogueTokens(c *ui.Context, colors bool) {
	title, description := "Spacing and shape", "Numeric tokens and shared values. Bars show spacing; rounded tiles show radius tokens."
	if colors {
		title, description = "Colors", "Compare mode values. Aliases stay linked; resolved colors appear beside each value."
	}
	a.catalogueHeading(c, title, description)
	a.addTokenControls(c, colors)
	a.tokenPromptView(c)
	names := a.tokenNames(colors)
	if len(names) == 0 {
		components.Text(c, "No matching tokens. Add a token or change your search.").Wrap().TextColor(appPalette(c).muted)
		return
	}
	d := a.cv.Doc
	theme := a.catalogueTheme()
	if slices.Contains(names, a.catalogue.details) {
		a.tokenMetadataFields(c, a.catalogue.details)
	}
	axis := a.catalogueMatrixAxis()
	modes := []string{"Value"}
	if axis != "" {
		modes = d.Themes[axis]
	}
	groups := []string{}
	for _, name := range names {
		group := d.DesignSystem().Tokens[name].Group
		if !slices.Contains(groups, group) {
			groups = append(groups, group)
		}
	}
	for _, group := range groups {
		ui.Column(c.Key("token-group-" + group)).FillWidth().MinWidth(0).Gap(8).Children(func() {
			label := group
			if label == "" {
				label = "Ungrouped"
			}
			components.Text(c, label).Bold().FontSize(14)
			columns := make([]ui.TableColumn, 0, 1+len(modes)+1)
			columns = append(columns, ui.TableColumn{Title: "Token · Enter to rename", Width: 220, Fixed: true})
			for _, mode := range modes {
				columns = append(columns, ui.TableColumn{Title: mode, Width: 190, Fixed: true})
			}
			columns = append(columns, ui.TableColumn{Title: "Usage", Width: 120, Fixed: true})
			ui.ScrollHorizontal(c.Key("token-table-scroll")).FillWidth().Children(func() {
				components.Table(c.Key("token-table"), nil, columns, func() {
					for _, name := range names {
						if d.DesignSystem().Tokens[name].Group != group {
							continue
						}

						components.TableRow(c, name, "$"+name, false, func(col int) {
							ui.Column(c).FillWidth().MinWidth(0).Padding(8, 6).Gap(5).Children(func() {
								switch {
								case col == 0:
									a.tokenNameField(c, name)
								case col <= len(modes):
									selection := maps.Clone(theme)
									if axis != "" {
										selection[axis] = modes[col-1]
									}
									a.tokenValueField(c, name, selection, true)
								default:
									components.Button(c, "Notes", components.ButtonGhost).Padding(4, 8).Label("Notes " + name).OnClick(func() {
										if a.catalogue.details == name {
											a.catalogue.details = ""
										} else {
											a.catalogue.details = name
											a.catalogue.revealNotes = true
										}
									})
									components.Button(c, "Remove", components.ButtonGhost).Padding(4, 8).Label("Remove " + name).OnClick(func() { a.requestTokenRemoval(name) })
								}
							})
						})
					}
				})
			})
		})
	}
}

func (a *editorApp) addTokenControls(c *ui.Context, colors bool) {
	if a.catalogue.newType == "" {
		a.catalogue.newType = "number"
	}
	ui.Row(c.Key("add-token-controls")).Gap(8).AlignItems(ui.Center).Children(func() {
		if !colors {
			a.catalogueSelect(c, "Token type", a.catalogue.newType, ble.VariableTypes, func(value string) { a.catalogue.newType = value })
		}
		components.Button(c, "Add token", components.ButtonSecondary).OnClick(func() {
			kind := a.catalogue.newType
			if colors {
				kind = "color"
			}
			_ = a.catalogueEdit("Add token", "", func(d *ble.Document) error {
				d.AddVariable(kind, map[string]any{"color": "#5646E5", "number": 16., "string": "text", "boolean": true}[kind])
				return nil
			})
		})
	})
}

func (a *editorApp) tokenNameField(c *ui.Context, name string) {
	kind := a.cv.Doc.Variables[name].Type
	a.editCatalogueField(c, "token-name-"+name, "Rename token "+name, name, false, true, func(value string) error {
		value = strings.TrimSpace(value)
		if value == "" || strings.ContainsAny(value, "$:") {
			return errors.New("use a nonempty local token name without $ or : characters")
		}
		return a.requestTokenRename(name, value)
	})
	components.Text(c, kind).FontSize(10).TextColor(appPalette(c).muted)
}

func tokenString(value any) string {
	if value == nil {
		return ""
	}
	if number, ok := ble.Number(value); ok {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	return fmt.Sprint(value)
}

func parseCatalogueValue(d *ble.Document, kind, text string) (any, error) {
	if name, alias := ble.VarName(text); alias {
		_, target := d.VariableDefinition(name)
		if target == nil {
			return nil, fmt.Errorf("unknown token %s", text)
		}
		if target.Type != kind {
			return nil, fmt.Errorf("%s is %s; choose a %s token", text, target.Type, kind)
		}
		return text, nil
	}
	switch kind {
	case "number":
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, errors.New("enter a finite number or $token")
		}
		return value, nil
	case "boolean":
		value, err := strconv.ParseBool(text)
		if err != nil {
			return nil, errors.New("enter true, false or $token")
		}
		return value, nil
	case "color":
		if _, ok := render.ParseColor(text); !ok {
			return nil, errors.New("enter a hex color or $token")
		}
	}
	return text, nil
}

func (a *editorApp) tokenValueField(c *ui.Context, name string, theme ble.Theme, sample bool) {
	d := a.cv.Doc
	value, _ := d.VariableValue(name, theme)
	key := "token-value-" + name
	var suffix strings.Builder
	for _, axis := range slices.Sorted(maps.Keys(theme)) {
		suffix.WriteString("/" + axis + "=" + theme[axis])
	}
	key += suffix.String()
	label := "Value " + name + " " + themeLabel(theme)
	set := func(value any) error {
		return a.catalogueEdit("Set token value", key, func(d *ble.Document) error {
			if err := d.SetVariableThemeValue(name, theme, value); err != nil {
				return err
			}
			_, err := d.Eval("$"+name, theme)
			return err
		})
	}
	resolved, err := d.Eval("$"+name, theme)
	_, alias := ble.VarName(value)
	ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
		// A colour shows its swatch in the field; one of its own (not an
		// alias, which picking would unlink) opens the colour picker.
		if col, ok := render.ParseColor(tokenString(resolved)); ok && err == nil && d.Variables[name].Type == "color" {
			if alias {
				ui.Box(c).Size(18, 18).Radius(4).Border(1, appPalette(c).border).Background(col)
			} else {
				a.tokenColorPicker(c, key, label+" colour", col, func(picked ui.Color) {
					if set(colorHex(picked)) == nil {
						a.catalogue.fields[key].source = colorHex(picked)
					}
				})
			}
		}
		a.editCatalogueField(c, key, label, tokenString(value), false, false, func(text string) error {
			value, err := parseCatalogueValue(a.cv.Doc, a.cv.Doc.Variables[name].Type, text)
			if err != nil {
				return err
			}
			err = set(value)
			if err == nil {
				raw, _ := a.cv.Doc.VariableValue(name, theme)
				a.catalogue.fields[key].source = tokenString(raw)
			}
			return err
		})
	})
	if err != nil {
		components.Text(c, err.Error()).FontSize(10).Wrap().TextColor(c.Theme().Danger)
		return
	}
	if alias {
		components.Text(c, "→ "+tokenString(resolved)).FontSize(11).TextColor(appPalette(c).muted).Wrap()
	}
	if sample {
		a.tokenSample(c, name, resolved)
	}
}

// tokenColorPicker is a colour token value's swatch, which opens a colour
// picker below it; set receives each colour picked.
func (a *editorApp) tokenColorPicker(c *ui.Context, key, label string, col ui.Color, set func(ui.Color)) {
	open := a.catalogue.picking == key
	swatch := components.Button(c.Key("swatch-"+key), "", components.ButtonGhost).Label(label).Size(18, 18).Padding(0).Radius(4).
		Background(col).Border(1, appPalette(c).border).OnClick(func() {
		if open {
			a.catalogue.picking = ""
		} else {
			a.catalogue.picking = key
		}
	})
	ui.Popover(c, swatch, &open, func() {
		if ui.ColorPicker(c.Key("picker-"+key), &col).Changed() {
			set(col)
		}
	})
	if !open && a.catalogue.picking == key {
		a.catalogue.picking = ""
	}
}

func themeLabel(theme ble.Theme) string {
	parts := make([]string, 0, len(theme))
	for _, axis := range slices.Sorted(maps.Keys(theme)) {
		parts = append(parts, axis+"="+theme[axis])
	}
	if len(parts) == 0 {
		return "Value"
	}
	return strings.Join(parts, " · ")
}

// tokenSample shows a number token's size; a colour shows in its value field.
func (a *editorApp) tokenSample(c *ui.Context, name string, value any) {
	if variable := a.cv.Doc.Variables[name]; variable != nil && variable.Type == "color" {
		return
	}
	if number, ok := ble.Number(value); ok {
		if strings.Contains(strings.ToLower(name), "radius") || strings.Contains(strings.ToLower(name), "corner") {
			ui.Box(c).Size(44, 32).Radius(float32(max(0, min(number, 16)))).Border(2, appPalette(c).accent)
		} else {
			ui.Row(c).Height(12).FillWidth().Children(func() {
				ui.Box(c).Width(float32(max(1, min(number, 156)))).Height(8).Background(appPalette(c).accent).Radius(2)
			})
		}
	}
}

func (a *editorApp) tokenMetadataFields(c *ui.Context, name string) {
	metadata := a.cv.Doc.DesignSystem().Tokens[name]
	ui.Column(c.Key("token-notes-" + name)).FillWidth().Gap(6).Padding(12).Background(appPalette(c).panel).Radius(6).Children(func() {
		components.Text(c, "Group · "+name).Bold()
		group := a.editCatalogueField(c, "token-group-"+name, "Group "+name, metadata.Group, false, false, func(value string) error {
			return a.catalogueEdit("Edit token group", "group-"+name, func(d *ble.Document) error {
				if d.DesignSystem().Tokens == nil {
					d.DesignSystem().Tokens = map[string]ble.TokenMetadata{}
				}
				m := d.DesignSystem().Tokens[name]
				m.Group = value
				d.DesignSystem().Tokens[name] = m
				return nil
			})
		})
		if a.catalogue.revealNotes {
			group.Focus().ScrollIntoView()
			a.catalogue.revealNotes = false
		}
		components.Text(c, "Usage notes").Bold()
		a.editCatalogueField(c, "token-note-"+name, "Usage notes "+name, metadata.Description, true, false, func(value string) error {
			return a.catalogueEdit("Edit token notes", "notes-"+name, func(d *ble.Document) error {
				if d.DesignSystem().Tokens == nil {
					d.DesignSystem().Tokens = map[string]ble.TokenMetadata{}
				}
				m := d.DesignSystem().Tokens[name]
				m.Description = value
				d.DesignSystem().Tokens[name] = m
				return nil
			})
		})
	})
}

func (a *editorApp) catalogueTypography(c *ui.Context) {
	a.catalogueHeading(c, "Typography", "Native specimens use the same fonts and measurement as Canvas. Edit linked token values below each specimen.")
	ui.Row(c.Key("add-style")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.TextBox(c, &a.catalogue.newStyle, components.TextBoxOptions{}).Label("New text style name").Width(180)
		components.Button(c, "Add text style", components.ButtonSecondary).OnClick(func() {
			_ = a.catalogueEdit("Add text style", "", func(d *ble.Document) error { return d.AddCatalogueTextStyle(a.catalogue.newStyle) })
		})
	})
	d := a.cv.Doc
	theme := a.catalogueTheme()
	system := d.DesignSystem()
	count, group := 0, ""
	names := slices.Sorted(maps.Keys(system.TextStyles))
	slices.SortStableFunc(names, func(x, y string) int { return strings.Compare(system.TextStyles[x].Group, system.TextStyles[y].Group) })
	for _, name := range names {
		style := system.TextStyles[name]
		if !a.matches(name, style.Group, style.Description) {
			continue
		}
		count++
		if count == 1 || style.Group != group {
			group = style.Group
			label := group
			if label == "" {
				label = "Ungrouped"
			}
			components.Text(c, label).FontSize(14).Bold()
		}

		ui.Column(c.Key("style-"+name)).FillWidth().MinWidth(0).Gap(10).Padding(16).Background(appPalette(c).panel).Radius(8).Border(1, appPalette(c).border).Children(func() {
			components.Text(c, name).FontSize(16).Bold()
			node := ble.NewNode("", "text", map[string]any{"content": "The quick brown fox jumps over the lazy dog.", "width": "fit_content", "height": "fit_content"})
			for property, ref := range style.Properties {
				node.Set(property, ref)
			}
			a.nativeCataloguePreview(c, "Text specimen "+name, node, 120)
			var details []string
			for _, property := range []string{"fontFamily", "fontSize", "fontWeight"} {
				if value, err := d.Eval(style.Properties[property], theme); err == nil {
					details = append(details, tokenString(value))
				}
			}
			components.Text(c, strings.Join(details, " · ")).TextColor(appPalette(c).muted).Wrap()
			if style.Description != "" {
				components.Text(c, style.Description).Wrap()
			}
			ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
				for _, field := range ble.CatalogueTextFields {
					ui.Column(c.Key(field.Property)).Width(180).Gap(5).Children(func() {
						components.Text(c, field.Label).Bold().FontSize(11)
						ref := style.Properties[field.Property]
						token, alias := ble.VarName(ref)
						if alias && !strings.Contains(token, ":") && d.Variables[token] != nil {
							components.Text(c, ref).FontSize(10).TextColor(appPalette(c).muted).Wrap()
							a.tokenValueField(c, token, theme, field.Kind == "color")
						} else {
							components.Text(c, "No local token bound").FontSize(11).TextColor(appPalette(c).muted)
							components.Button(c, "Create style token", components.ButtonGhost).Label("Create " + field.Label + " token " + name).OnClick(func() { a.ensureStyleToken(name, field) })
						}
					})
				}
			})
			a.catalogueNotes(c, "style-"+name, style.Group, style.Description, func(d *ble.Document, group, note string) {
				m := d.DesignSystem().TextStyles[name]
				m.Group = group
				m.Description = note
				d.DesignSystem().TextStyles[name] = m
			})
		})
	}
	if count == 0 {
		components.Text(c, "No matching text styles. Add a style to create its linked tokens.").Wrap().TextColor(appPalette(c).muted)
	}
}

func (a *editorApp) ensureStyleToken(name string, field ble.CatalogueTextField) {
	_ = a.catalogueEdit("Create style token", "", func(d *ble.Document) error {
		style := d.DesignSystem().TextStyles[name]
		token := "type." + name + "." + field.Suffix
		if d.Variables[token] != nil {
			return fmt.Errorf("token %s already exists", token)
		}
		value := field.Value
		if ref := style.Properties[field.Property]; ref != "" {
			if resolved, err := d.Eval(ref, a.catalogueTheme()); err == nil {
				value = resolved
			}
		}
		if d.Variables == nil {
			d.Variables = map[string]*ble.Variable{}
		}
		d.Variables[token] = &ble.Variable{Type: field.Kind, Value: value}
		if d.DesignSystem().Tokens == nil {
			d.DesignSystem().Tokens = map[string]ble.TokenMetadata{}
		}
		d.DesignSystem().Tokens[token] = ble.CatalogueTextTokenMetadata(field.Property)
		if style.Properties == nil {
			style.Properties = map[string]string{}
		}
		style.Properties[field.Property] = "$" + token
		d.DesignSystem().TextStyles[name] = style
		return nil
	})
}

func (a *editorApp) catalogueNotes(c *ui.Context, key, group, note string, set func(*ble.Document, string, string)) {
	components.Text(c, "Group").FontSize(11).Bold()
	a.editCatalogueField(c, key+"-group", "Group "+key, group, false, false, func(value string) error {
		return a.catalogueEdit("Edit group", key+"-group", func(d *ble.Document) error { set(d, value, note); return nil })
	})
	components.Text(c, "Usage notes").FontSize(11).Bold()
	a.editCatalogueField(c, key+"-note", "Usage notes "+key, note, true, false, func(value string) error {
		return a.catalogueEdit("Edit usage notes", key+"-note", func(d *ble.Document) error { set(d, group, value); return nil })
	})
}

func (a *editorApp) catalogueComponents(c *ui.Context) {
	a.catalogueHeading(c, "Components", "Live native artwork. Group reusable variants together; Edit source opens the same definition in Canvas.")
	components.Button(c, "Create component in Canvas", components.ButtonSecondary).OnClick(func() { a.catalogue.view = 1; a.sidebarTab = "Layers"; a.cv.showInspector = true })
	d := a.cv.Doc
	system := d.DesignSystem()
	componentsList := d.Components()
	slices.SortStableFunc(componentsList, func(x, y *ble.Node) int {
		return strings.Compare(system.Components[x.ID].Group, system.Components[y.ID].Group)
	})
	count, group := 0, ""
	for _, component := range componentsList {
		metadata := system.Components[component.ID]
		if !a.matches(component.Label(), component.ID, metadata.Group, metadata.Description) {
			continue
		}
		count++
		if count == 1 || metadata.Group != group {
			group = metadata.Group
			label := group
			if label == "" {
				label = "Ungrouped"
			}
			components.Text(c, label).Bold().FontSize(14)
		}
		ui.Column(c.Key("component-"+component.ID)).FillWidth().MinWidth(0).Padding(16).Gap(12).Background(appPalette(c).panel).Border(1, appPalette(c).border).Radius(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				components.Text(c, component.Label()).FontSize(16).Bold().Grow(1).Wrap()
				components.Button(c, "Edit source", components.ButtonSecondary).Label("Edit source " + component.ID).OnClick(func() { a.editComponentSource(component.ID) })
			})
			a.nativeCataloguePreview(c, "Component preview "+component.ID, ble.NewNode("", "ref", map[string]any{"ref": component.ID, "x": 0., "y": 0.}), 160)
			if metadata.Description != "" {
				components.Text(c, metadata.Description).Wrap()
			}
			a.catalogueNotes(c, "component-"+component.ID, metadata.Group, metadata.Description, func(d *ble.Document, group, note string) {
				if d.DesignSystem().Components == nil {
					d.DesignSystem().Components = map[string]ble.ComponentMetadata{}
				}
				d.DesignSystem().Components[component.ID] = ble.ComponentMetadata{Group: group, Description: note}
			})
		})
	}
	if count == 0 {
		components.Text(c, "No matching components. Create artwork in Canvas, select it, then choose Create component.").Wrap().TextColor(appPalette(c).muted)
	}
}

func (a *editorApp) editComponentSource(id string) {
	a.catalogue.view = 1
	a.sidebarTab = "Layers"
	a.cv.showLayers = true
	a.cv.showInspector = true
	if origin := a.cv.Doc.FindLocal(id); origin != nil && a.cv.FindPath(origin.Path()) != nil {
		a.cv.Sel = []string{origin.Path()}
		a.cv.zoomFitSel()
	}
}

func (a *editorApp) nativeCataloguePreview(c *ui.Context, label string, node *ble.Node, height float32) {
	theme := a.catalogueTheme()
	ui.Box(c.Key(label)).FillWidth().Height(height).MinWidth(0).Label(label).Draw(func(p *ui.Painter, r ui.Rect) { a.drawCataloguePreview(p, r, node, theme) })
}

func (a *editorApp) drawCataloguePreview(p *ui.Painter, r ui.Rect, node *ble.Node, theme ble.Theme) {
	d := ble.PreviewDocument(a.cv.Doc, node, theme)
	measurer := render.Measurer{Painter: p}
	laid := d.Layout(measurer)
	if len(laid.Roots) == 0 {
		return
	}
	root := laid.Roots[len(laid.Roots)-1]
	bounds := laid.Boxes[root]
	p.Fill(r, a.previewSurface(d, node, theme), 6)
	if bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	scale := math.Min(1, math.Min(float64(r.W-32)/bounds.W, float64(r.H-32)/bounds.H))
	if scale <= 0 {
		return
	}
	x := float64(r.X) + (float64(r.W)-bounds.W*scale)/2 - bounds.X*scale
	y := float64(r.Y) + (float64(r.H)-bounds.H*scale)/2 - bounds.Y*scale
	p.Clip(r, 6, func() {
		p.Transform(ui.Scaling(float32(scale), float32(scale)).Then(ui.Translation(float32(x), float32(y))), 0, 0, func() { render.Draw(d, p, laid.Boxes, []*ble.Expanded{root}, measurer, a.cv.Images(), scale) })
	})
}

func (a *editorApp) previewSurface(d *ble.Document, node *ble.Node, theme ble.Theme) ui.Color {
	if a.catalogue.surface == "Dark" {
		return ui.Hex("#202124")
	}
	if a.catalogue.surface == "Light" {
		return ui.Hex("#F8F8FA")
	}
	for _, name := range []string{"color.surface.page", "color.background", "surface.page"} {
		if d.Variables[name] != nil {
			if color, ok := render.EvalColor(d, "$"+name, theme); ok {
				return color
			}
		}
	}
	origin := node
	if node.Type == "ref" {
		origin = d.Reusable(node.RefID())
	}
	ink := ui.Hex("#202430")
	found := false
	if origin != nil {
		origin.Each(func(n *ble.Node) bool {
			if n.Type == "text" && !found {
				if color, ok := render.EvalColor(d, n.Value("fill"), theme); ok {
					ink = color
					found = true
				}
			}
			return true
		})
	}
	if .2126*float64(ink.R)+.7152*float64(ink.G)+.0722*float64(ink.B) > 140 {
		return ui.Hex("#202124")
	}
	return ui.Hex("#F8F8FA")
}
