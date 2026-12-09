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

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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

func (a *editorApp) systemViewSwitch() {
	p := appPalette()
	ui.Row().Key("system-switch").Style(s.Width(s.Fill), s.Height(48), s.Padding(0, 16), s.Gap(12), s.Align(s.Center), s.Background(p.panel), s.BorderWidth(1), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.border)).Children(func() {
		components.Tabs(bound(func() int { return a.catalogue.view }, func(v int) { a.catalogue.view = v }), components.TabsSegmented, "Design system", "Canvas")
		ui.Spacer().Style(s.Grow(1))
		components.Button("Import tokens", components.ButtonGhost).OnClick(a.chooseTokenImport)
		components.Button("Export tokens", components.ButtonGhost).OnClick(a.beginTokenExport)
		ui.Show(live(func() bool { return a.catalogue.view == 0 }), func() {
			components.IconButton(lucide.Undo2(), "Undo", components.IconButtonPlain).Disabled(live(func() bool { return a.cv.WS.UndoLabel() == "" })).OnClick(func() { a.cv.WS.Undo() })
			components.IconButton(lucide.Redo2(), "Redo", components.IconButtonPlain).Disabled(live(func() bool { return a.cv.WS.RedoLabel() == "" })).OnClick(func() { a.cv.WS.Redo() })
		})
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

// choiceButton is a button that looks chosen while selected holds.
func choiceButton(selected func() bool, button func(variant components.ButtonVariant) ui.Element) {
	ui.Show(live(selected), func() { button(components.ButtonSecondary) }, func() { button(components.ButtonGhost) })
}

func (a *editorApp) designSystemView() {
	p := appPalette()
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
	ui.Column().Key("catalogue-sidebar").Style(s.Width(240), s.Height(s.Fill), s.Background(p.panel), s.BorderWidth(1), s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.border)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16)).Children(func() { a.projectNavigation() })
		ui.Row().Style(s.Padding(8, 12), s.Gap(4)).Children(func() {
			for _, tab := range []string{"Catalogue", "Agent"} {
				choiceButton(func() bool { return a.sidebarTab == tab || tab == "Catalogue" && a.sidebarTab != "Agent" }, func(variant components.ButtonVariant) ui.Element {
					return components.Button(tab, variant).OnClick(func() { a.sidebarTab = tab })
				})
			}
		})
		ui.Show(live(func() bool { return a.sidebarTab == "Agent" }), a.agentView, func() {
			ui.ScrollView().Key("catalogue-navigation").Style(s.Grow(1), s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
				components.TextBox(bound(func() string { return a.catalogue.query }, func(v string) { a.catalogue.query = v }), components.TextBoxOptions{LeadingIcon: lucide.Search()}).Label("Search design system").Placeholder("Search names, groups, notes").Style(s.Width(s.Fill), s.MinWidth(0))
				components.Text("Design system").Style(s.FontSize(10), s.TextColor(p.muted), s.Margin(12, 0, 4))
				ui.DynamicOn(live(func() string { return strings.Join(a.catalogueSectionNames(), ",") }), func(string) {
					for _, section := range a.catalogueSectionNames() {
						choiceButton(func() bool { return a.catalogue.section == section }, func(variant components.ButtonVariant) ui.Element {
							return components.Button(section, variant).Style(s.Width(s.Fill), s.Justify(s.Start)).OnClick(func() { a.catalogue.section = section; a.catalogue.query = ""; a.catalogue.details = "" })
						})
					}
				})
				components.Text("Edit tokens here. Create component artwork in Canvas.").Style(s.TextColor(p.muted), s.Margin(16, 0))
			})
		})
		a.projectFooter()
	})
	ui.Column().Key("catalogue-main").Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.BorderWidth(1), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.border), s.Padding(24, 28, 16)).Children(func() {
			ui.Text(live(func() string { return a.cv.Doc.DesignSystem().Title })).Style(s.FontSize(24), s.FontWeight(s.Bold))
			a.previewControls()
		})
		ui.DynamicOn(live(func() string { return a.catalogue.section }), func(string) {
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.Padding(24, 28), s.Gap(24)).Children(func() {
				ui.DynamicOn(live(a.catalogueLayout), func(string) { a.catalogueContent() })
			})
		})
	})
}

func (a *editorApp) catalogueContent() {
	p := appPalette()
	if a.catalogue.query != "" {
		components.Text("Search results for “"+a.catalogue.query+"”").Style(s.FontSize(16), s.FontWeight(s.Bold))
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
		ui.Column().Key("content-"+section).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(14)).Children(func() {
			switch section {
			case "Overview":
				a.catalogueOverview()
			case "Colors":
				a.catalogueTokens(true)
			case "Typography":
				a.catalogueTypography()
			case "Spacing and shape":
				a.catalogueTokens(false)
			case "Components":
				a.catalogueComponents()
			case "Contract":
				a.catalogueContract()
			}
		})
	}
	if matches == 0 {
		components.Text("No matching names, groups or usage notes.").Style(s.TextColor(p.muted))
	}
}

// catalogueLayout identifies what the catalogue's content shows, apart from the
// values in its fields and the groups its items are in, which the content
// follows without being made again: a field keeps the focus while its value is
// edited.
func (a *editorApp) catalogueLayout() string {
	d := a.cv.Doc
	system := d.DesignSystem()
	if system == nil {
		return ""
	}
	cat := &a.catalogue
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%s|%s|%v|%v|%+v\n", cat.section, cat.query, cat.details, a.catalogueMatrixAxis(), a.catalogueTheme(), d.Themes, cat.prompt)
	for _, section := range a.catalogueSectionNames() {
		fmt.Fprintf(&b, "s:%s:%t\n", section, a.catalogueSectionMatches(section))
	}
	for _, name := range slices.Sorted(maps.Keys(d.Variables)) {
		if variable := d.Variables[name]; variable != nil {
			meta := system.Tokens[name]
			fmt.Fprintf(&b, "v:%s:%s:%s:%t\n", name, variable.Type, meta.RenamedTo, a.matches(name, meta.Group, meta.Description))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(system.TextStyles)) {
		style := system.TextStyles[name]
		fmt.Fprintf(&b, "t:%s:%v:%t\n", name, style.Properties, a.matches(name, style.Group, style.Description))
	}
	for _, node := range d.Components() {
		meta := system.Components[node.ID]
		fmt.Fprintf(&b, "c:%s:%s:%t\n", node.ID, node.Label(), a.matches(node.Label(), node.ID, meta.Group, meta.Description))
	}
	if lib := d.ComponentLibrary(); lib != nil {
		for _, token := range lib.Contract {
			fmt.Fprintf(&b, "k:%s:%s:%t\n", token.Name, token.Type, a.matches(token.Name, token.Type, token.Description))
		}
	}
	return b.String()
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

func (a *editorApp) previewControls() {
	muted := appPalette().muted
	ui.DynamicOn(live(func() string { return fmt.Sprint(a.cv.Doc.Themes) }), func(string) {
		ui.Row().Key("preview-controls").Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			components.Text("Preview").Style(s.TextColor(muted))
			axes := slices.Sorted(maps.Keys(a.cv.Doc.Themes))
			if len(axes) > 1 {
				ui.Column().Key("matrix-axis").Style(s.Gap(3)).Children(func() {
					components.Text("Table columns").Style(s.FontSize(10), s.TextColor(muted))
					a.catalogueSelect("Table axis", a.catalogueMatrixAxis, axes, func(value string) { a.catalogue.matrixAxis = value })
				})
			}
			for _, axis := range axes {
				ui.Column().Key("preview-" + axis).Style(s.Gap(3)).Children(func() {
					components.Text(axis).Style(s.FontSize(10), s.TextColor(muted))
					a.catalogueSelect("Preview "+axis, func() string { return a.catalogueTheme()[axis] }, a.cv.Doc.Themes[axis], func(value string) { a.catalogue.preview[axis] = value })
				})
			}
			ui.Column().Key("preview-surface").Style(s.Gap(3)).Children(func() {
				components.Text("Surface").Style(s.FontSize(10), s.TextColor(muted))
				a.catalogueSelect("Preview surface", func() string { return a.catalogue.surface }, []string{"Auto", "Light", "Dark"}, func(value string) { a.catalogue.surface = value })
			})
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
func (a *editorApp) catalogueSelect(label string, value func() string, options []string, set func(string)) {
	choiceSelect(label, value, options, set, 110)
}

func (a *editorApp) matches(values ...string) bool {
	return strings.Contains(strings.ToLower(strings.Join(values, " ")), strings.ToLower(strings.TrimSpace(a.catalogue.query)))
}

func (a *editorApp) catalogueHeading(title, description string) {
	components.Text(title).Style(s.FontSize(20), s.FontWeight(s.Bold))
	if description != "" {
		components.Text(description).Style(s.TextColor(appPalette().muted))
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

func (a *editorApp) editCatalogueField(key, label, source string, multiline, submit bool, set func(string) error) ui.Element {
	commit := commitOnChange
	if submit {
		commit = commitOnSubmit
	}
	return a.catalogueField(key, label, func() string { return source }, multiline, commit, set)
}

// fieldCommit is when a catalogue field applies what was typed.
type fieldCommit int

const (
	commitOnChange fieldCommit = iota
	commitOnSubmit
)

// catalogueField is a text field for a value of the design system. Its draft
// outlives the view, and follows source when that changes elsewhere, as by undo.
func (a *editorApp) catalogueField(key, label string, source func() string, multiline bool, when fieldCommit, set func(string) error) ui.Element {
	if a.catalogue.fields == nil {
		a.catalogue.fields = map[string]*catalogueDraft{}
	}
	draft := a.catalogue.fields[key]
	current := source()
	if draft == nil {
		draft = &catalogueDraft{value: current, source: current}
		a.catalogue.fields[key] = draft
	}
	if draft.source != current {
		draft.value, draft.source, draft.err = current, current, ""
	}
	text := ui.NewSignal(draft.value)
	ui.Watch(text.Get, func(v, _ string) { draft.value = v })
	ui.Watch(live(source), func(v, _ string) {
		if draft.source != v {
			draft.value, draft.source, draft.err = v, v, ""
			text.Set(v)
		}
	})
	var input ui.Element
	ui.Column().Key(key).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(3)).Children(func() {
		box := components.TextBox(text, components.TextBoxOptions{Multiline: multiline}).Label(label)
		commit := func() {
			draft.value = text.Peek()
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
		switch when {
		case commitOnChange:
			box.OnChange(commit)
			input = box.Element
		case commitOnSubmit:
			input = box.OnSubmit(commit).Element
		}
		input.Style(s.Width(s.Fill), s.MinWidth(0))
		ui.Show(live(func() bool { return draft.err != "" }), func() {
			ui.Text(live(func() string { return draft.err })).Style(s.TextColor(s.Palette.Danger), s.FontSize(11))
		})
	})
	return input
}

func (a *editorApp) catalogueOverview() {
	system := a.cv.Doc.DesignSystem()
	if !a.matches(system.Title, system.Overview, "Overview") {
		return
	}
	title := func() string { return a.cv.Doc.DesignSystem().Title }
	overview := func() string { return a.cv.Doc.DesignSystem().Overview }
	a.catalogueHeading("Overview", "Brand guidance for people and the Agent. Changes save with this library.")
	components.Text("Title").Style(s.FontWeight(s.Bold))
	a.catalogueField("system-title", "System title", title, false, commitOnChange, func(value string) error {
		return a.catalogueEdit("Edit system title", "title", func(d *ble.Document) error { d.DesignSystem().Title = value; return nil })
	})
	ui.Show(live(func() bool { return overview() != "" }), func() { ui.Text(live(overview)).Style(s.FontSize(15)) })
	components.Text("Guidance").Style(s.FontWeight(s.Bold))
	a.catalogueField("system-overview", "Brand guidance", overview, true, commitOnChange, func(value string) error {
		return a.catalogueEdit("Edit brand guidance", "overview", func(d *ble.Document) error { d.DesignSystem().Overview = value; return nil })
	})
	a.catalogueHeading("Modes", "Copy a mode to start with its values. The first mode on each axis is the saved default.")
	a.modeAuthoring()
}

func (a *editorApp) modeAuthoring() {
	d := a.cv.Doc
	for _, axis := range slices.Sorted(maps.Keys(d.Themes)) {
		if len(d.Themes[axis]) == 0 {
			continue
		}
		ui.Row().Key("default-"+axis).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			components.Text(axis + " · default: " + d.Themes[axis][0]).Style(s.Grow(1))
			components.Button("Set preview as default", components.ButtonSecondary).Label("Set default " + axis).Disabled(live(func() bool { return a.catalogueTheme()[axis] == a.cv.Doc.Themes[axis][0] })).OnClick(func() {
				_ = a.catalogueEdit("Set default mode", "default-"+axis, func(d *ble.Document) error {
					values := d.Themes[axis]
					index := slices.Index(values, a.catalogueTheme()[axis])
					if index < 0 {
						return errors.New("mode is no longer available")
					}
					d.Themes[axis] = append([]string{values[index]}, append(slices.Clone(values[:index]), values[index+1:]...)...)
					return nil
				})
			})
		})
	}
	ui.Row().Key("new-mode-form").Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true), s.Align(s.End)).Children(func() {
		ui.Column().Style(s.Width(150), s.Gap(4)).Children(func() {
			components.Text("Axis")
			components.TextBox(bound(func() string { return a.catalogue.newAxis }, func(v string) { a.catalogue.newAxis = v }), components.TextBoxOptions{}).Label("New mode axis").Style(s.Width(s.Fill))
		})
		ui.Column().Style(s.Width(150), s.Gap(4)).Children(func() {
			components.Text("New mode")
			components.TextBox(bound(func() string { return a.catalogue.newMode }, func(v string) { a.catalogue.newMode = v }), components.TextBoxOptions{}).Label("New mode name").Placeholder("e.g. Console").Style(s.Width(s.Fill))
		})
		// The axis being typed decides which modes can be copied.
		ui.DynamicOn(live(func() string { return strings.Join(a.cv.Doc.Themes[a.catalogue.newAxis], "\x00") }), func(string) {
			values := a.cv.Doc.Themes[a.catalogue.newAxis]
			if len(values) == 0 {
				return
			}
			if !slices.Contains(values, a.catalogue.copyMode) {
				a.catalogue.copyMode = values[0]
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				components.Text("Copy values from")
				a.catalogueSelect("Copy mode", func() string { return a.catalogue.copyMode }, values, func(value string) { a.catalogue.copyMode = value })
			})
		})
		components.Button("Add mode", components.ButtonSecondary).OnClick(func() {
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

func (a *editorApp) catalogueTokens(colors bool) {
	title, description := "Spacing and shape", "Numeric tokens and shared values. Bars show spacing; rounded tiles show radius tokens."
	if colors {
		title, description = "Colors", "Compare mode values. Aliases stay linked; resolved colors appear beside each value."
	}
	a.catalogueHeading(title, description)
	a.addTokenControls(colors)
	a.tokenPromptView()
	names := a.tokenNames(colors)
	if len(names) == 0 {
		components.Text("No matching tokens. Add a token or change your search.").Style(s.TextColor(appPalette().muted))
		return
	}
	d := a.cv.Doc
	theme := a.catalogueTheme()
	if slices.Contains(names, a.catalogue.details) {
		a.tokenMetadataFields(a.catalogue.details)
	}
	axis := a.catalogueMatrixAxis()
	modes := []string{"Value"}
	if axis != "" {
		modes = d.Themes[axis]
	}
	// The tables follow the groups the tokens are in: a group edited in the
	// notes above is not made again with them.
	groupsKey := live(func() string {
		var b strings.Builder
		for _, name := range a.tokenNames(colors) {
			fmt.Fprintf(&b, "%s=%s\n", name, d.DesignSystem().Tokens[name].Group)
		}
		return b.String()
	})
	ui.DynamicOn(groupsKey, func(string) {
		names := a.tokenNames(colors)
		groups := []string{}
		for _, name := range names {
			group := d.DesignSystem().Tokens[name].Group
			if !slices.Contains(groups, group) {
				groups = append(groups, group)
			}
		}
		for _, group := range groups {
			ui.Column().Key("token-group-"+group).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
				label := group
				if label == "" {
					label = "Ungrouped"
				}
				components.Text(label).Style(s.FontWeight(s.Bold), s.FontSize(14))
				columns := make([]ui.TableColumn, 0, 1+len(modes)+1)
				columns = append(columns, ui.TableColumn{Title: "Token · Enter to rename", Width: 220, Fixed: true})
				for _, mode := range modes {
					columns = append(columns, ui.TableColumn{Title: mode, Width: 190, Fixed: true})
				}
				columns = append(columns, ui.TableColumn{Title: "Usage", Width: 120, Fixed: true})
				ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Key("token-table-scroll").Children(func() {
					components.Table(nil, columns, func() {
						for _, name := range names {
							if d.DesignSystem().Tokens[name].Group != group {
								continue
							}

							components.TableRow(name, "$"+name, false, func(col int) {
								ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(8, 6), s.Gap(5)).Children(func() {
									switch {
									case col == 0:
										a.tokenNameField(name)
									case col <= len(modes):
										selection := maps.Clone(theme)
										if axis != "" {
											selection[axis] = modes[col-1]
										}
										a.tokenValueField(name, selection, true)
									default:
										components.Button("Notes", components.ButtonGhost).Style(s.Padding(4, 8)).Label("Notes " + name).OnClick(func() {
											if a.catalogue.details == name {
												a.catalogue.details = ""
											} else {
												a.catalogue.details = name
												a.catalogue.revealNotes = true
											}
										})
										components.Button("Remove", components.ButtonGhost).Style(s.Padding(4, 8)).Label("Remove " + name).OnClick(func() { a.requestTokenRemoval(name) })
									}
								})
							})
						}
					})
				})
			})
		}
	})
}

func (a *editorApp) addTokenControls(colors bool) {
	if a.catalogue.newType == "" {
		a.catalogue.newType = "number"
	}
	ui.Row().Key("add-token-controls").Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		if !colors {
			a.catalogueSelect("Token type", func() string { return a.catalogue.newType }, ble.VariableTypes, func(value string) { a.catalogue.newType = value })
		}
		components.Button("Add token", components.ButtonSecondary).OnClick(func() {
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

func (a *editorApp) tokenNameField(name string) {
	kind := a.cv.Doc.Variables[name].Type
	a.editCatalogueField("token-name-"+name, "Rename token "+name, name, false, true, func(value string) error {
		value = strings.TrimSpace(value)
		if value == "" || strings.ContainsAny(value, "$:") {
			return errors.New("use a nonempty local token name without $ or : characters")
		}
		return a.requestTokenRename(name, value)
	})
	components.Text(kind).Style(s.FontSize(10), s.TextColor(appPalette().muted))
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

func (a *editorApp) tokenValueField(name string, theme ble.Theme, sample bool) {
	var suffix strings.Builder
	for _, axis := range slices.Sorted(maps.Keys(theme)) {
		suffix.WriteString("/" + axis + "=" + theme[axis])
	}
	key := "token-value-" + name + suffix.String()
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
	// token is what the field shows now; the token may be gone while the view
	// is yet to be made again.
	token := func() (value, resolved any, err error, alias bool) {
		d := a.cv.Doc
		value, _ = d.VariableValue(name, theme)
		resolved, err = d.Eval("$"+name, theme)
		_, alias = ble.VarName(value)
		return value, resolved, err, alias
	}
	swatch := func() (col s.Color, ok bool) {
		_, resolved, err, _ := token()
		variable := a.cv.Doc.Variables[name]
		if err != nil || variable == nil || variable.Type != "color" {
			return col, false
		}
		return render.ParseColor(tokenString(resolved))
	}
	ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
		// A colour shows its swatch in the field; one of its own (not an
		// alias, which picking would unlink) opens the colour picker.
		ui.Show(live(func() bool { _, ok := swatch(); return ok }), func() {
			ui.Show(live(func() bool { _, _, _, alias := token(); return alias }), func() {
				ui.Box().Style(s.Width(18), s.Height(18), s.Radius(4), s.BorderWidth(1), s.BorderColor(appPalette().border), s.Background(live(func() s.Color { col, _ := swatch(); return col })))
			}, func() {
				a.tokenColorPicker(key, label+" colour", func() s.Color { col, _ := swatch(); return col }, func(picked s.Color) {
					if set(colorHex(picked)) == nil {
						a.catalogue.fields[key].source = colorHex(picked)
					}
				})
			})
		})
		a.catalogueField(key, label, func() string { value, _, _, _ := token(); return tokenString(value) }, false, commitOnChange, func(text string) error {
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
	failed := func() bool { _, _, err, _ := token(); return err != nil }
	ui.Show(live(failed), func() {
		ui.Text(live(func() string { _, _, err, _ := token(); return err.Error() })).Style(s.FontSize(10), s.TextColor(s.Palette.Danger))
	}, func() {
		ui.Show(live(func() bool { _, _, _, alias := token(); return alias }), func() {
			ui.Text(live(func() string { _, resolved, _, _ := token(); return "→ " + tokenString(resolved) })).Style(s.FontSize(11), s.TextColor(appPalette().muted))
		})
		if sample {
			a.tokenSample(name, func() any { _, resolved, _, _ := token(); return resolved })
		}
	})
}

// tokenColorPicker is a colour token value's swatch, which opens a colour
// picker below it; set receives each colour picked.
func (a *editorApp) tokenColorPicker(key, label string, col func() s.Color, set func(s.Color)) {
	open := bound(func() bool { return a.catalogue.picking == key }, func(v bool) {
		if v {
			a.catalogue.picking = key
		} else if a.catalogue.picking == key {
			a.catalogue.picking = ""
		}
	})
	swatch := components.Button("", components.ButtonGhost).Label(label).Style(s.Width(18), s.Height(18), s.Padding(0), s.Radius(4), s.Background(live(col)), s.BorderWidth(1), s.BorderColor(appPalette().border)).OnClick(func() { open.Set(!open.Peek()) })
	popover(swatch, open, func(ui.Element) {
		picked := ui.NewSignal(col())
		ui.ColorPicker(picked).Key("picker-" + key).OnChange(func() { set(picked.Peek()) })
	})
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
func (a *editorApp) tokenSample(name string, value func() any) {
	if variable := a.cv.Doc.Variables[name]; variable != nil && variable.Type == "color" {
		return
	}
	number := func() float64 { n, _ := ble.Number(value()); return n }
	isNumber := func() bool { _, ok := ble.Number(value()); return ok }
	ui.Show(live(isNumber), func() {
		if strings.Contains(strings.ToLower(name), "radius") || strings.Contains(strings.ToLower(name), "corner") {
			ui.Box().Style(s.Width(44), s.Height(32), s.BorderWidth(2), s.BorderColor(appPalette().accent), s.Radius(live(func() float32 { return float32(max(0, min(number(), 16))) })))
		} else {
			ui.Row().Style(s.Height(12), s.Width(s.Fill)).Children(func() {
				ui.Box().Style(s.Width(live(func() float32 { return float32(max(1, min(number(), 156))) })), s.Height(8), s.Background(appPalette().accent), s.Radius(2))
			})
		}
	})
}

func (a *editorApp) tokenMetadataFields(name string) {
	metadata := func() ble.TokenMetadata { return a.cv.Doc.DesignSystem().Tokens[name] }
	ui.Column().Key("token-notes-"+name).Style(s.Width(s.Fill), s.Gap(6), s.Padding(12), s.Background(appPalette().panel), s.Radius(6)).Children(func() {
		components.Text("Group · " + name).Style(s.FontWeight(s.Bold))
		group := a.catalogueField("token-group-"+name, "Group "+name, func() string { return metadata().Group }, false, commitOnChange, func(value string) error {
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
			a.catalogue.revealNotes = false
			ui.Current().After(0, func() {
				group.Focus()
				group.ScrollIntoView(ui.ScrollIntoViewOptions{})
			})
		}
		components.Text("Usage notes").Style(s.FontWeight(s.Bold))
		a.catalogueField("token-note-"+name, "Usage notes "+name, func() string { return metadata().Description }, true, commitOnChange, func(value string) error {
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

func (a *editorApp) catalogueTypography() {
	a.catalogueHeading("Typography", "Native specimens use the same fonts and measurement as Canvas. Edit linked token values below each specimen.")
	ui.Row().Key("add-style").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		components.TextBox(bound(func() string { return a.catalogue.newStyle }, func(v string) { a.catalogue.newStyle = v }), components.TextBoxOptions{}).Label("New text style name").Style(s.Width(180))
		components.Button("Add text style", components.ButtonSecondary).OnClick(func() {
			_ = a.catalogueEdit("Add text style", "", func(d *ble.Document) error { return d.AddCatalogueTextStyle(a.catalogue.newStyle) })
		})
	})
	d := a.cv.Doc
	theme := a.catalogueTheme()
	system := d.DesignSystem()
	styles := func() []string {
		names := slices.DeleteFunc(slices.Sorted(maps.Keys(a.cv.Doc.DesignSystem().TextStyles)), func(name string) bool {
			style := a.cv.Doc.DesignSystem().TextStyles[name]
			return !a.matches(name, style.Group, style.Description)
		})
		return names
	}
	if len(styles()) == 0 {
		components.Text("No matching text styles. Add a style to create its linked tokens.").Style(s.TextColor(appPalette().muted))
		return
	}
	groupedCards(styles, func(name string) string { return a.cv.Doc.DesignSystem().TextStyles[name].Group }, func(name string) {
		style := system.TextStyles[name]
		ui.Column().Key("style-"+name).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(10), s.Padding(16), s.Background(appPalette().panel), s.Radius(8), s.BorderWidth(1), s.BorderColor(appPalette().border)).Children(func() {
			components.Text(name).Style(s.FontSize(16), s.FontWeight(s.Bold))
			node := ble.NewNode("", "text", map[string]any{"content": "The quick brown fox jumps over the lazy dog.", "width": "fit_content", "height": "fit_content"})
			for property, ref := range style.Properties {
				node.Set(property, ref)
			}
			a.nativeCataloguePreview("Text specimen "+name, node, 120)
			ui.Text(live(func() string {
				var details []string
				for _, property := range []string{"fontFamily", "fontSize", "fontWeight"} {
					if value, err := a.cv.Doc.Eval(style.Properties[property], theme); err == nil {
						details = append(details, tokenString(value))
					}
				}
				return strings.Join(details, " · ")
			})).Style(s.TextColor(appPalette().muted))
			a.catalogueDescription(func() string { return a.cv.Doc.DesignSystem().TextStyles[name].Description })
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
				for _, field := range ble.CatalogueTextFields {
					ui.Column().Key(field.Property).Style(s.Width(180), s.Gap(5)).Children(func() {
						components.Text(field.Label).Style(s.FontWeight(s.Bold), s.FontSize(11))
						ref := style.Properties[field.Property]
						token, alias := ble.VarName(ref)
						if alias && !strings.Contains(token, ":") && d.Variables[token] != nil {
							components.Text(ref).Style(s.FontSize(10), s.TextColor(appPalette().muted))
							a.tokenValueField(token, theme, field.Kind == "color")
						} else {
							components.Text("No local token bound").Style(s.FontSize(11), s.TextColor(appPalette().muted))
							components.Button("Create style token", components.ButtonGhost).Label("Create " + field.Label + " token " + name).OnClick(func() { a.ensureStyleToken(name, field) })
						}
					})
				}
			})
			a.catalogueNotes("style-"+name, func(d *ble.Document) (string, string) {
				m := d.DesignSystem().TextStyles[name]
				return m.Group, m.Description
			}, func(d *ble.Document, group, note string) {
				m := d.DesignSystem().TextStyles[name]
				m.Group = group
				m.Description = note
				d.DesignSystem().TextStyles[name] = m
			})
		})
	})
}

// groupedCards lists the cards of names, in order of their group, each group's
// first under its heading. The cards are kept by name, so a card whose group is
// edited moves to its new place without being made again, and its field keeps
// the focus.
func groupedCards(names func() []string, group func(name string) string, card func(name string)) {
	ordered := func() []string {
		list := names()
		slices.SortStableFunc(list, func(x, y string) int { return strings.Compare(group(x), group(y)) })
		return list
	}
	ui.For(live(ordered), func(name string) string { return name }, func(name string) {
		first := live(func() bool {
			list := ordered()
			i := slices.Index(list, name)
			return i == 0 || group(list[i-1]) != group(name)
		})
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(14)).Children(func() {
			ui.Show(first, func() {
				ui.Text(live(func() string {
					if label := group(name); label != "" {
						return label
					}
					return "Ungrouped"
				})).Style(s.FontWeight(s.Bold), s.FontSize(14))
			})
			card(name)
		})
	})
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

// catalogueDescription shows a usage note above its editor while there is one.
func (a *editorApp) catalogueDescription(note func() string) {
	ui.Show(live(func() bool { return note() != "" }), func() { ui.Text(live(note)) })
}

// catalogueNotes edits the group and usage notes that get reads from a document;
// set writes both back, so an edit of one keeps the other as the document has it.
func (a *editorApp) catalogueNotes(key string, get func(*ble.Document) (group, note string), set func(d *ble.Document, group, note string)) {
	components.Text("Group").Style(s.FontSize(11), s.FontWeight(s.Bold))
	a.catalogueField(key+"-group", "Group "+key, func() string { group, _ := get(a.cv.Doc); return group }, false, commitOnChange, func(value string) error {
		return a.catalogueEdit("Edit group", key+"-group", func(d *ble.Document) error { _, note := get(d); set(d, value, note); return nil })
	})
	components.Text("Usage notes").Style(s.FontSize(11), s.FontWeight(s.Bold))
	a.catalogueField(key+"-note", "Usage notes "+key, func() string { _, note := get(a.cv.Doc); return note }, true, commitOnChange, func(value string) error {
		return a.catalogueEdit("Edit usage notes", key+"-note", func(d *ble.Document) error { group, _ := get(d); set(d, group, value); return nil })
	})
}

func (a *editorApp) catalogueComponents() {
	a.catalogueHeading("Components", "Live native artwork. Group reusable variants together; Edit source opens the same definition in Canvas.")
	components.Button("Create component in Canvas", components.ButtonSecondary).OnClick(func() { a.catalogue.view = 1; a.sidebarTab = "Layers"; a.cv.showInspector = true })
	d := a.cv.Doc
	matching := func() []string {
		var ids []string
		for _, component := range a.cv.Doc.Components() {
			metadata := a.cv.Doc.DesignSystem().Components[component.ID]
			if a.matches(component.Label(), component.ID, metadata.Group, metadata.Description) {
				ids = append(ids, component.ID)
			}
		}
		return ids
	}
	if len(matching()) == 0 {
		components.Text("No matching components. Create artwork in Canvas, select it, then choose Create component.").Style(s.TextColor(appPalette().muted))
		return
	}
	groupedCards(matching, func(id string) string { return a.cv.Doc.DesignSystem().Components[id].Group }, func(id string) {
		component := d.Reusable(id)
		ui.Column().Key("component-"+component.ID).Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(16), s.Gap(12), s.Background(appPalette().panel), s.BorderWidth(1), s.BorderColor(appPalette().border), s.Radius(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				components.Text(component.Label()).Style(s.FontSize(16), s.FontWeight(s.Bold), s.Grow(1))
				components.Button("Edit source", components.ButtonSecondary).Label("Edit source " + component.ID).OnClick(func() { a.editComponentSource(component.ID) })
			})
			a.nativeCataloguePreview("Component preview "+component.ID, ble.NewNode("", "ref", map[string]any{"ref": component.ID, "x": 0., "y": 0.}), 160)
			a.catalogueDescription(func() string { return a.cv.Doc.DesignSystem().Components[component.ID].Description })
			a.catalogueNotes("component-"+component.ID, func(d *ble.Document) (string, string) {
				m := d.DesignSystem().Components[component.ID]
				return m.Group, m.Description
			}, func(d *ble.Document, group, note string) {
				if d.DesignSystem().Components == nil {
					d.DesignSystem().Components = map[string]ble.ComponentMetadata{}
				}
				d.DesignSystem().Components[component.ID] = ble.ComponentMetadata{Group: group, Description: note}
			})
		})
	})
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

func (a *editorApp) nativeCataloguePreview(label string, node *ble.Node, height float32) {
	theme := a.catalogueTheme()
	box := ui.Box().Key(label).Style(s.Width(s.Fill), s.Height(height), s.MinWidth(0)).Label(label).Draw(func(p *ui.Painter, r ui.Rect) { a.drawCataloguePreview(p, r, node, theme) })
	ui.Effect(func() {
		revision.Get()
		box.Repaint()
	})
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
		p.Transform(ui.Scaling(float32(scale), float32(scale)).Then(ui.Translation(float32(x), float32(y))).Around(0, 0), func() { render.Draw(d, p, laid.Boxes, []*ble.Expanded{root}, measurer, a.cv.Images(), scale) })
	})
}

func (a *editorApp) previewSurface(d *ble.Document, node *ble.Node, theme ble.Theme) s.Color {
	if a.catalogue.surface == "Dark" {
		return s.Hex("#202124")
	}
	if a.catalogue.surface == "Light" {
		return s.Hex("#F8F8FA")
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
	ink := s.Hex("#202430")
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
		return s.Hex("#202124")
	}
	return s.Hex("#F8F8FA")
}
