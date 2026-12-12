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
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// Catalogue drafts and preview choices belong to the view, never the saved library.
type catalogueState struct {
	view              int
	section, query    string
	preview           ble.Theme
	fields            map[string]*catalogueDraft
	newType, newStyle string
	contractName      string
	surface           string
	prompt            *consumerPrompt
	matrixAxis        string
	initialized       bool
	picking           string // key of the token value whose colour picker is open
	agentOpen         bool
	focusSearch       bool // the search field is to take the focus and select the query
	selected          catalogueSelection
	inspector         inspectorState
	editingGuidance   bool
	guidance          string // the guidance as typed, until it is saved
}

type catalogueDraft struct{ value, source, err string }

var catalogueSections = []string{"Overview", "Colours", "Typography", "Spacing and shape", "Components"}

// catalogueSectionNames adds the token contract for a component library.
func (a *editorApp) catalogueSectionNames() []string {
	if a.cv.Doc.ComponentLibrary() == nil {
		return catalogueSections
	}
	return append(slices.Clone(catalogueSections), "Contract")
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

func (a *editorApp) catalogueContent() {
	if a.searching() {
		a.catalogueResults()
		return
	}
	ui.Column().Key("content-"+a.catalogue.section).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(14)).Children(func() {
		switch a.catalogue.section {
		case "Overview":
			a.catalogueOverview()
		case "Colours":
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
	// The guidance editor shows nothing of the system, and made again it would
	// take the focus from whatever is being typed in beside it.
	if !a.searching() && cat.section == "Overview" && cat.editingGuidance {
		return "guidance"
	}
	if a.searching() {
		b.WriteString(cat.query)
		for _, section := range a.catalogueSectionNames() {
			fmt.Fprintf(&b, "|%s%q", section, a.catalogueMatches(section))
		}
		return b.String()
	}
	fmt.Fprintf(&b, "%s|%t|%s|%v|%v\n", cat.section, cat.editingGuidance, a.catalogueMatrixAxis(), a.catalogueTheme(), d.Themes)
	for _, name := range slices.Sorted(maps.Keys(d.Variables)) {
		if variable := d.Variables[name]; variable != nil {
			fmt.Fprintf(&b, "v:%s:%s:%s\n", name, variable.Type, system.Tokens[name].RenamedTo)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(system.TextStyles)) {
		fmt.Fprintf(&b, "t:%s:%v\n", name, system.TextStyles[name].Properties)
	}
	for _, node := range d.Components() {
		fmt.Fprintf(&b, "c:%s:%s\n", node.ID, node.Label())
	}
	if lib := d.ComponentLibrary(); lib != nil {
		for _, token := range lib.Contract {
			fmt.Fprintf(&b, "k:%s:%s\n", token.Name, token.Type)
		}
	}
	return b.String()
}

// previewControls choose how the catalogue previews the system: a mode on each
// of axes, and whatever more adds.
func (a *editorApp) previewControls(axes []string, more func()) {
	ui.Row().Key("preview-controls").Style(s.Gap(10), s.Align(s.End), s.Wrap(true)).Children(func() {
		components.Text("Preview").Style(s.TextColor(appPalette().muted))
		for _, axis := range axes {
			a.captionedSelect(axis, "Preview "+axis, func() string { return a.catalogueTheme()[axis] }, a.cv.Doc.Themes[axis], func(value string) { a.catalogue.preview[axis] = value })
		}
		if more != nil {
			more()
		}
	})
}

func (a *editorApp) captionedSelect(caption, label string, value func() string, options []string, set func(string)) {
	ui.Column().Key(label).Style(s.Gap(3)).Children(func() {
		components.Text(caption).Style(s.FontSize(10), s.TextColor(appPalette().muted))
		a.catalogueSelect(label, value, options, set)
	})
}

// modeControls choose the preview mode where the system has any.
func (a *editorApp) modeControls() {
	if len(a.cv.Doc.Themes) > 0 {
		a.previewControls(slices.Sorted(maps.Keys(a.cv.Doc.Themes)), nil)
	}
}

// artworkControls choose the modes and surface behind native previews.
func (a *editorApp) artworkControls() {
	a.previewControls(slices.Sorted(maps.Keys(a.cv.Doc.Themes)), func() {
		a.captionedSelect("Surface", "Preview surface", func() string { return a.catalogue.surface }, []string{"Auto", "Light", "Dark"}, func(value string) { a.catalogue.surface = value })
	})
}

// tableControls choose, for a system with several axes, the one the token
// tables give a column per mode, and the modes of the others.
func (a *editorApp) tableControls() {
	axes := slices.Sorted(maps.Keys(a.cv.Doc.Themes))
	if len(axes) < 2 {
		return
	}
	column := a.catalogueMatrixAxis()
	others := slices.DeleteFunc(slices.Clone(axes), func(axis string) bool { return axis == column })
	a.previewControls(others, func() {
		a.captionedSelect("Table columns", "Table axis", a.catalogueMatrixAxis, axes, func(value string) { a.catalogue.matrixAxis = value })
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

func (a *editorApp) catalogueHeading(title, description string, controls func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.End), s.Wrap(true)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(240), s.Gap(4)).Children(func() {
			components.Text(title).Style(s.FontSize(18), s.FontWeight(s.Bold))
			components.Text(description).Style(s.TextColor(appPalette().muted))
		})
		if controls != nil {
			controls()
		}
	})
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

func (a *editorApp) editCatalogueField(key, label, source string, multiline, submit bool, set func(string) error) {
	commit := commitOnChange
	if submit {
		commit = commitOnSubmit
	}
	a.catalogueField(key, label, func() string { return source }, multiline, commit, set)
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
		title, description = "Colours", "Each mode side by side. Linked values show the colour they resolve to."
	}
	a.catalogueHeading(title, description, a.tableControls)
	a.addTokenControls(colors)
	names := a.tokenNames(colors)
	if len(names) == 0 {
		components.Text("No tokens yet. Add a token.").Style(s.TextColor(appPalette().muted))
		return
	}
	d := a.cv.Doc
	theme := a.catalogueTheme()
	axis := a.catalogueMatrixAxis()
	modes := []string{"Value"}
	if axis != "" {
		modes = d.Themes[axis]
	}
	// The tables follow the groups the tokens are in, which change while the
	// content stays.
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
				columns = append(columns, ui.TableColumn{Title: "Token", Width: 220, Fixed: true})
				for _, mode := range modes {
					columns = append(columns, ui.TableColumn{Title: mode, Width: 240, Fixed: true})
				}
				columns = append(columns, ui.TableColumn{Title: "Usage notes", Width: 260, Fixed: true})
				ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Key("token-table-scroll").Children(func() {
					components.Table(nil, columns, func() {
						for _, name := range names {
							if d.DesignSystem().Tokens[name].Group != group {
								continue
							}

							components.TableRow(name, "$"+name, a.selected(kindToken, name), func(col int) {
								ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(8, 6), s.Gap(5)).Children(func() {
									switch {
									case col == 0:
										components.Text(name).Style(s.Font(monoFont), s.FontSize(12), s.SingleLine(true))
									case col <= len(modes):
										selection := maps.Clone(theme)
										if axis != "" {
											selection[axis] = modes[col-1]
										}
										a.tokenValueText(name, selection)
									default:
										ui.Text(live(func() string { return a.cv.Doc.DesignSystem().Tokens[name].Description })).Style(s.FontSize(12), s.TextColor(appPalette().muted))
									}
								})
							}).OnClick(func() { a.selectItem(kindToken, name) })
						}
					})
				})
			})
		}
	})
}

// tokenValueText shows a token's value in theme's modes: a colour's swatch, the
// token it is linked to and what that resolves to.
func (a *editorApp) tokenValueText(name string, theme ble.Theme) {
	p := appPalette()
	value := func() any { value, _ := a.cv.Doc.VariableValue(name, theme); return value }
	resolved := func() any { resolved, _ := a.cv.Doc.Eval("$"+name, theme); return resolved }
	linked := func() string { linked, _ := ble.VarName(value()); return linked }
	ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
		swatch := func() (col s.Color, ok bool) {
			variable := a.cv.Doc.Variables[name]
			if variable == nil || variable.Type != "color" {
				return col, false
			}
			return render.ParseColor(tokenString(resolved()))
		}
		ui.Show(live(func() bool { _, ok := swatch(); return ok }), func() {
			ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true), s.Radius(3), s.BorderWidth(1), s.BorderColor(p.strong), s.Background(live(func() s.Color { col, _ := swatch(); return col })))
		})
		ui.Show(live(func() bool { return linked() != "" }), func() {
			tokenIcon()
			ui.Text(live(linked)).Style(s.Font(monoFont), s.FontSize(12), s.MinWidth(0), s.SingleLine(true))
		})
		ui.Text(live(func() string { return tokenString(resolved()) })).Style(s.FontSize(12), s.MinWidth(0), s.SingleLine(true))
	})
	failed := func() error { _, err := a.cv.Doc.Eval("$"+name, theme); return err }
	ui.Show(live(func() bool { return failed() != nil }), func() {
		ui.Text(live(func() string { return fmt.Sprint(failed()) })).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
	})
	a.tokenSample(name, resolved)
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
			added := ""
			if a.catalogueEdit("Add token", "", func(d *ble.Document) error {
				variable := d.AddVariable(kind, map[string]any{"color": "#5646E5", "number": 16., "string": "text", "boolean": true}[kind])
				for name, v := range d.Variables {
					if v == variable {
						added = name
					}
				}
				return nil
			}) == nil {
				a.selectItem(kindToken, added)
			}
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

func (a *editorApp) catalogueTypography() {
	a.catalogueHeading("Typography", "Specimens use the same fonts and measurement as Canvas.", a.artworkControls)
	ui.Row().Key("add-style").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		components.TextBox(bound(func() string { return a.catalogue.newStyle }, func(v string) { a.catalogue.newStyle = v }), components.TextBoxOptions{}).Label("New text style name").Style(s.Width(180))
		components.Button("Add text style", components.ButtonSecondary).OnClick(func() {
			name := strings.TrimSpace(a.catalogue.newStyle)
			if a.catalogueEdit("Add text style", "", func(d *ble.Document) error { return d.AddCatalogueTextStyle(name) }) == nil {
				a.selectItem(kindTextStyle, name)
			}
		})
	})
	theme := a.catalogueTheme()
	system := a.cv.Doc.DesignSystem()
	if len(a.textStyleNames()) == 0 {
		components.Text("No text styles yet. Add a style to create its linked tokens.").Style(s.TextColor(appPalette().muted))
		return
	}
	groupedCards(a.textStyleNames, func(name string) string { return a.cv.Doc.DesignSystem().TextStyles[name].Group }, func(name string) {
		style := system.TextStyles[name]
		a.selectableCard(kindTextStyle, name, "Select text style "+name, func() {
			components.Text(name).Style(s.FontSize(16), s.FontWeight(s.Bold))
			a.nativeCataloguePreview("Text specimen "+name, textSpecimen(style), 120)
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
		})
	})
}

// textStyleNames are the text styles the search finds.
func (a *editorApp) textStyleNames() []string {
	styles := a.cv.Doc.DesignSystem().TextStyles
	return slices.DeleteFunc(slices.Sorted(maps.Keys(styles)), func(name string) bool {
		return !a.matches(name, styles[name].Group, styles[name].Description)
	})
}

// componentIDs are the components the search finds.
func (a *editorApp) componentIDs() []string {
	var ids []string
	for _, component := range a.cv.Doc.Components() {
		metadata := a.cv.Doc.DesignSystem().Components[component.ID]
		if a.matches(component.Label(), component.ID, metadata.Group, metadata.Description) {
			ids = append(ids, component.ID)
		}
	}
	return ids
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

// catalogueDescription shows a usage note while there is one.
func (a *editorApp) catalogueDescription(note func() string) {
	ui.Show(live(func() bool { return note() != "" }), func() { ui.Text(live(note)) })
}

func (a *editorApp) catalogueComponents() {
	a.catalogueHeading("Components", "Live artwork from Canvas. Select one to edit its notes, or open it in Canvas to change it.", a.artworkControls)
	components.Button("Create component in Canvas", components.ButtonSecondary).OnClick(func() { a.catalogue.view = 1; a.sidebarTab = "Layers"; a.cv.showInspector = true })
	d := a.cv.Doc
	if len(a.componentIDs()) == 0 {
		components.Text("No components yet. Create artwork in Canvas, select it, then choose Create component.").Style(s.TextColor(appPalette().muted))
		return
	}
	groupedCards(a.componentIDs, func(id string) string { return a.cv.Doc.DesignSystem().Components[id].Group }, func(id string) {
		component := d.Reusable(id)
		a.selectableCard(kindComponent, component.ID, "Select component "+component.ID, func() {
			components.Text(component.Label()).Style(s.FontSize(16), s.FontWeight(s.Bold))
			components.Text(component.ID).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(appPalette().tertiary))
			a.nativeCataloguePreview("Component preview "+component.ID, ble.NewNode("", "ref", map[string]any{"ref": component.ID, "x": 0., "y": 0.}), 160)
			a.catalogueDescription(func() string { return a.cv.Doc.DesignSystem().Components[component.ID].Description })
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
