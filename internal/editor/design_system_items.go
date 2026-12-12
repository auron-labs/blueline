package editor

// design_system_items.go is the inspector of a token, a text style and a
// component.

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

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// valueField is a value of a token or text style: a literal to type, or the
// token it is linked to.
type valueField struct {
	key, label string
	kind, unit string
	value      func() any // the literal or "$token"; nil while unset
	resolve    func(value any) (any, error)
	set        func(value any) error
	links      func() []string // the tokens it may link to
	// quietLink shows the link button only while the field is hovered or has
	// the focus.
	quietLink bool
}

func (f valueField) linked() string {
	name, _ := ble.VarName(f.value())
	return name
}

func (f valueField) resolved() (any, error) {
	value := f.value()
	if value == nil {
		return "", nil
	}
	return f.resolve(value)
}

func (f valueField) color() (s.Color, bool) {
	resolved, err := f.resolved()
	if err != nil || f.kind != "color" {
		return s.Color{}, false
	}
	return render.ParseColor(tokenString(resolved))
}

// valueFieldView draws the field, with the error of a value that does not
// resolve below it.
func (a *editorApp) valueFieldView(f valueField) {
	ui.DynamicOn(live(f.linked), func(linked string) {
		inspectorCell(f.key+"-cell", 28).Group().Style(s.Width(s.Fill), s.Padding(0, 4, 0, 8), s.Gap(6)).Children(func() {
			if linked != "" {
				a.linkedValue(f, linked)
			} else {
				a.literalValue(f)
			}
		})
	})
	failed := func() bool { _, err := f.resolved(); return err != nil }
	ui.Show(live(failed), func() {
		ui.Text(live(func() string { _, err := f.resolved(); return fmt.Sprint(err) })).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
	})
}

func (a *editorApp) linkedValue(f valueField, name string) {
	p := appPalette()
	ui.Show(live(func() bool { _, ok := f.color(); return ok }), func() {
		ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true), s.Radius(3), s.BorderWidth(1), s.BorderColor(p.strong), s.Background(live(func() s.Color { col, _ := f.color(); return col })))
	})
	tokenIcon()
	components.Text(name).Style(s.Font(monoFont), s.FontSize(12), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
	ui.Text(live(func() string {
		resolved, err := f.resolved()
		if err != nil {
			return ""
		}
		return tokenString(resolved)
	})).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
	a.linkButton(f)
	components.IconButton(lucide.X(), "Unlink "+f.label, components.IconButtonCompact).OnClick(func() {
		if resolved, err := f.resolved(); err == nil {
			_ = f.set(resolved)
		}
	})
}

func (a *editorApp) literalValue(f valueField) {
	p := appPalette()
	ui.Show(live(func() bool { _, ok := f.color(); return ok }), func() {
		a.tokenColorPicker(f.key, f.label+" colour", func() s.Color { col, _ := f.color(); return col }, func(picked s.Color) {
			if f.set(colorHex(picked)) == nil {
				a.catalogue.fields[f.key].source = colorHex(picked)
			}
		})
	})
	ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
		a.catalogueField(f.key, f.label, func() string { return tokenString(f.value()) }, false, commitOnChange, func(text string) error {
			value, err := parseCatalogueValue(a.cv.Doc, f.kind, text)
			if err != nil {
				return err
			}
			err = f.set(value)
			if err == nil {
				a.catalogue.fields[f.key].source = tokenString(f.value())
			}
			return err
		}).Style(s.Background(p.raised), s.BorderColor(p.raised), s.Padding(0), s.FontSize(13))
	})
	if f.unit != "" {
		components.Text(f.unit).Style(s.FontSize(12), s.TextColor(p.tertiary))
	}
	ui.Show(live(func() bool { _, ok := f.color(); return ok }), func() {
		ui.Text(live(func() string {
			col, _ := f.color()
			return strconv.Itoa(int(math.Round(float64(col.A)/255*100))) + "%"
		})).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
	})
	a.linkButton(f)
}

func (a *editorApp) linkButton(f valueField) {
	button := components.IconButton(lucide.Link2(), "Link "+f.label, components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
		refs := f.links()
		if len(refs) == 0 {
			m.Item("No applicable tokens").Disabled(true)
		}
		for _, ref := range refs {
			m.Item(ref).OnClick(act(func() { _ = f.set(ref) }))
		}
	})
	if f.quietLink {
		button.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)))
	}
}

// linkable are the tokens of kind other than the one that would link to them.
func (a *editorApp) linkable(kind, self string) []string {
	return slices.DeleteFunc(tokenReferences(a.cv.Doc, kind), func(ref string) bool { return ref == "$"+self })
}

// themeSelections is every combination of one mode on each axis.
func themeSelections(themes map[string][]string) []ble.Theme {
	selections := []ble.Theme{{}}
	for _, axis := range slices.Sorted(maps.Keys(themes)) {
		if len(themes[axis]) == 0 {
			continue
		}
		var next []ble.Theme
		for _, selection := range selections {
			for _, mode := range themes[axis] {
				theme := maps.Clone(selection)
				theme[axis] = mode
				next = append(next, theme)
			}
		}
		selections = next
	}
	return selections
}

// tokenVaries is whether the token's value differs between modes.
func (a *editorApp) tokenVaries(name string) bool {
	d := a.cv.Doc
	selections := themeSelections(d.Themes)
	first, _ := d.VariableValue(name, selections[0])
	return slices.ContainsFunc(selections[1:], func(theme ble.Theme) bool {
		value, _ := d.VariableValue(name, theme)
		return tokenString(value) != tokenString(first)
	})
}

// tokenField is the token's value in theme's modes, or with an empty theme the
// one value every mode shares.
func (a *editorApp) tokenField(name string, theme ble.Theme) valueField {
	kind := a.cv.Doc.Variables[name].Type
	key, label := "token-value-"+name, "Value "+name
	shown := theme
	if len(theme) == 0 {
		shown = a.catalogueTheme()
	} else {
		var suffix strings.Builder
		for _, axis := range slices.Sorted(maps.Keys(theme)) {
			suffix.WriteString("/" + axis + "=" + theme[axis])
		}
		key, label = key+suffix.String(), label+" "+themeLabel(theme)
	}
	set := func(value any) error {
		if len(theme) > 0 {
			a.catalogue.inspector.byMode = true
		}
		return a.catalogueEdit("Set token value", key, func(d *ble.Document) error {
			if len(theme) == 0 {
				d.Variables[name].Value = value
			} else if err := d.SetVariableThemeValue(name, theme, value); err != nil {
				return err
			}
			_, err := d.Eval("$"+name, shown)
			return err
		})
	}
	return valueField{
		key: key, label: label, kind: kind, unit: a.cv.Doc.DesignSystem().Tokens[name].Unit,
		value:   func() any { value, _ := a.cv.Doc.VariableValue(name, shown); return value },
		resolve: func(value any) (any, error) { return a.cv.Doc.Eval(value, shown) },
		set:     set,
		links:   func() []string { return a.linkable(kind, name) },
	}
}

var tokenKindNames = map[string]string{"color": "Colour", "number": "Number", "string": "String", "boolean": "Boolean"}

var tokenKindIcons = map[string]func() *ui.SVG{"number": lucide.Ruler, "string": lucide.Type, "boolean": lucide.ToggleLeft}

// itemSubtitle is the kind of the selection with its group.
func (a *editorApp) itemSubtitle(kind string, sel catalogueSelection) func() string {
	return func() string {
		if group, _ := a.itemMetadata(sel); group != "" {
			return kind + " · " + group
		}
		return kind
	}
}

func (a *editorApp) tokenInspector(name string) {
	p := appPalette()
	sel := catalogueSelection{kindToken, name}
	kind := a.cv.Doc.Variables[name].Type
	modes := a.cv.Doc.Themes[a.catalogueMatrixAxis()]
	byMode := len(modes) > 0 && (kind == "color" || a.catalogue.inspector.byMode || a.tokenVaries(name))
	remove := func() { a.requestTokenRemoval(name) }
	icon := func() {
		if kind == "color" {
			col := func() s.Color {
				color, _ := render.EvalColor(a.cv.Doc, "$"+name, a.catalogueTheme())
				return color
			}
			ui.Box().Style(s.Width(32), s.Height(32), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.strong), s.Background(live(col)))
			return
		}
		navIcon(tokenKindIcons[kind](), 16)
	}
	a.inspectorFrame(icon, func() string { return name }, a.itemSubtitle(tokenKindNames[kind], sel), func(m *ui.Menu) {
		if len(modes) > 0 && !byMode {
			m.Item("Set a value per mode").OnClick(act(func() { a.catalogue.inspector.byMode = true }))
		}
		m.Item("Delete token").OnClick(act(remove))
	}, func() {
		inspectorBlock("Name", func() {
			a.filledField("token-name-"+name, "Rename token "+name, func() string { return name }, false, commitOnSubmit, func(value string) error {
				value = strings.TrimSpace(value)
				if value == "" || strings.ContainsAny(value, "$:") {
					return errors.New("use a nonempty local token name without $ or : characters")
				}
				return a.requestTokenRename(name, value)
			}).Style(s.Font(monoFont), s.FontSize(12))
			inspectorCaption("Press Enter to rename. Designs that use it follow.")
		})
		inspectorBlock("Value", func() {
			if !byMode {
				a.valueFieldView(a.tokenField(name, nil))
				if len(modes) > 0 {
					inspectorCaption("The same in every mode.")
				}
			} else {
				axis := a.catalogueMatrixAxis()
				for i, mode := range modes {
					theme := a.catalogueTheme()
					theme[axis] = mode
					caption := mode
					if i == 0 {
						caption += " (default)"
					}
					inspectorCaption(caption)
					a.valueFieldView(a.tokenField(name, theme))
				}
			}
			if kind == "color" {
				inspectorCaption("Link a value to another token to keep them in step.")
			}
		})
		a.groupAndNotes(sel)
	}, "Delete token", remove)
}

// styleField is one property of a text style. A value typed is stored in the
// style's own token, a token chosen as an alias there.
func (a *editorApp) styleField(name string, field ble.CatalogueTextField) valueField {
	own := "type." + name + "." + field.Suffix
	theme := a.catalogueTheme()
	ref := func() string { return a.cv.Doc.DesignSystem().TextStyles[name].Properties[field.Property] }
	ownBound := func() bool { token, alias := ble.VarName(ref()); return alias && token == own }
	label := field.Label + " " + name
	key := "style-value-" + name + "." + field.Suffix + "/" + themeLabel(theme)
	unit := ""
	if field.Property == "fontSize" || field.Property == "letterSpacing" {
		unit = "px"
	}
	return valueField{
		key: key, label: label, kind: field.Kind, unit: unit,
		value: func() any {
			if ownBound() {
				value, _ := a.cv.Doc.VariableValue(own, theme)
				return value
			}
			if ref() == "" {
				return nil
			}
			return ref()
		},
		resolve: func(value any) (any, error) { return a.cv.Doc.Eval(value, theme) },
		set: func(value any) error {
			// A value that differs between modes changes in the previewed one only.
			if ownBound() && a.tokenVaries(own) {
				return a.catalogueEdit("Set token value", key, func(d *ble.Document) error {
					if err := d.SetVariableThemeValue(own, theme, value); err != nil {
						return err
					}
					_, err := d.Eval("$"+own, theme)
					return err
				})
			}
			return a.editSystem("Edit text style", key, ble.SystemOp{Op: "setTextStyle", Name: name, Properties: map[string]any{field.Property: value}})
		},
		links: func() []string { return a.linkable(field.Kind, own) },
	}
}

func textField(property string) ble.CatalogueTextField {
	return ble.CatalogueTextFields[slices.IndexFunc(ble.CatalogueTextFields, func(f ble.CatalogueTextField) bool { return f.Property == property })]
}

// styleSelect is a property of a text style chosen from a list, or the token it
// is linked to.
func (a *editorApp) styleSelect(f valueField, values []any, names []string) {
	ui.DynamicOn(live(f.linked), func(linked string) {
		inspectorCell(f.key+"-cell", 28).Group().Style(s.Width(s.Fill), s.Padding(0, 4, 0, 0), s.Gap(2)).Children(func() {
			if linked != "" {
				ui.Box().Style(s.Width(4))
				a.linkedValue(f, linked)
				return
			}
			options := slices.Clone(names)
			current := func() string {
				value := f.value()
				if value == nil {
					return "Not set"
				}
				for i, option := range values {
					if tokenString(option) == tokenString(value) {
						return names[i]
					}
				}
				return tokenString(value)
			}
			if shown := current(); !slices.Contains(options, shown) {
				options = append(options, shown)
			}
			ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				inspectorSelect(f.label, current, options, func(choice string) {
					if i := slices.Index(names, choice); i >= 0 {
						_ = f.set(values[i])
					}
				})
			})
			a.linkButton(f)
		})
	})
}

// halfColumn is one of two fields side by side.
func halfColumn(caption string, body func()) {
	ui.Column().Key(caption).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
		inspectorCaption(caption)
		body()
	})
}

func (a *editorApp) textStyleInspector(name string) {
	p := appPalette()
	sel := catalogueSelection{kindTextStyle, name}
	remove := func() { _ = a.editSystem("Delete text style", "", ble.SystemOp{Op: "removeTextStyle", Name: name}) }
	a.inspectorFrame(func() { components.Text("Aa").Style(s.FontSize(13), s.FontWeight(500)) }, func() string { return name }, a.itemSubtitle("Text style", sel), func(m *ui.Menu) {
		m.Item("Delete text style").OnClick(act(remove))
	}, func() {
		// The specimen is made again when a property is bound to another token.
		ui.DynamicOn(live(func() string { return fmt.Sprint(a.cv.Doc.DesignSystem().TextStyles[name].Properties) }), func(string) {
			ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.border), s.Overflow(s.Clip)).Children(func() {
				a.nativeCataloguePreview("Selected text specimen", textSpecimen(a.cv.Doc.DesignSystem().TextStyles[name]), 72)
			})
		})
		inspectorBlock("Font", func() {
			linkedStyleField := func(property string) valueField {
				f := a.styleField(name, textField(property))
				f.quietLink = property == "fontSize" || property == "letterSpacing" || property == "fontWeight" || property == "fontStyle"
				return f
			}
			inspectorCaption("Family")
			a.valueFieldView(linkedStyleField("fontFamily"))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				halfColumn("Size", func() { a.valueFieldView(linkedStyleField("fontSize")) })
				halfColumn("Weight", func() {
					values := make([]any, 0, len(fontWeightNames))
					names := make([]string, 0, len(fontWeightNames))
					for _, weight := range slices.Sorted(maps.Keys(fontWeightNames)) {
						values = append(values, weight)
						names = append(names, tokenString(weight)+" "+fontWeightNames[weight])
					}
					a.styleSelect(linkedStyleField("fontWeight"), values, names)
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				halfColumn("Letter spacing", func() { a.valueFieldView(linkedStyleField("letterSpacing")) })
				halfColumn("Style", func() {
					a.styleSelect(linkedStyleField("fontStyle"), []any{"normal", "italic"}, []string{"Normal", "Italic"})
				})
			})
			inspectorCaption("Colour")
			a.valueFieldView(linkedStyleField("fill"))
			inspectorCaption("Saved as type." + name + ".* tokens, so other styles can link to them.")
		})
		a.groupAndNotes(sel)
	}, "Delete text style", remove)
}

// textSpecimen is a sample line set in the style.
func textSpecimen(style ble.TextStyleMetadata) *ble.Node {
	node := ble.NewNode("", "text", map[string]any{"content": "The quick brown fox jumps over the lazy dog.", "width": "fit_content", "height": "fit_content"})
	for property, ref := range style.Properties {
		node.Set(property, ref)
	}
	return node
}

// componentReference is the id designs place the component by.
func (a *editorApp) componentReference(id string) string {
	if path := a.systemPath(); path != "" {
		return ble.LibraryAlias(path) + ":" + id
	}
	return id
}

func (a *editorApp) componentInspector(id string) {
	p := appPalette()
	sel := catalogueSelection{kindComponent, id}
	label := func() string {
		if component := a.cv.Doc.Reusable(id); component != nil {
			return component.Label()
		}
		return ""
	}
	edit := func() { a.editComponentSource(id) }
	a.inspectorFrame(func() { navIcon(lucide.Component(), 16) }, label, a.itemSubtitle("Component", sel), func(m *ui.Menu) {
		m.Item("Edit in Canvas").OnClick(act(edit))
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.border), s.Overflow(s.Clip)).Children(func() {
			a.nativeCataloguePreview("Selected component preview", ble.NewNode("", "ref", map[string]any{"ref": id, "x": 0., "y": 0.}), 146)
		})
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
			components.Button("Edit in Canvas", components.ButtonPrimary).Style(s.Height(28)).OnClick(edit)
			inspectorCaption("Opens the definition in Canvas")
		})
		inspectorBlock("Name", func() {
			name := func() string {
				if component := a.cv.Doc.FindLocal(id); component != nil {
					return component.Name()
				}
				return ""
			}
			a.filledField("component-name-"+id, "Component name", name, false, commitOnChange, func(value string) error {
				return a.catalogueEdit("Rename component", "component-name-"+id, func(d *ble.Document) error {
					component := d.FindLocal(id)
					if component == nil {
						return errors.New("component is no longer available")
					}
					component.Set("name", value)
					return nil
				})
			})
		})
		inspectorBlock("Reference", func() {
			reference := a.componentReference(id)
			inspectorCell("component-reference", 28).Style(s.Width(s.Fill), s.Padding(0, 4, 0, 8)).Children(func() {
				components.Text(reference).Style(s.Font(monoFont), s.FontSize(12), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				components.IconButton(lucide.Copy(), "Copy reference", components.IconButtonCompact).OnClick(func() { mygo.Clipboard.WriteText(reference) })
			})
			inspectorCaption("Designs place it by this id. Their overrides target its layer ids.")
		})
		a.groupAndNotes(sel)
	}, "", nil)
}
