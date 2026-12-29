package editor

import (
	"blueline/internal/ble"
	"blueline/internal/rgba"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	mygostyle "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func bindingValue(e *ble.Expanded, property string) any {
	raw := e.Node.Value(property)
	if ble.PropertyTokenType(property) == "color" {
		return ble.PaintColor(raw)
	}
	return raw
}

func (s *canvas) setBindingValue(e *ble.Expanded, property string, value any) {
	if ble.PropertyTokenType(property) == "color" {
		value = ble.WithPaintColor(e.Node.Value(property), value)
	}
	s.setProp(e, property, value)
}

func tokenReferences(d *ble.Document, kind string) []string {
	var refs []string
	appendTokens := func(owner *ble.Document, prefix string) {
		for _, name := range slices.Sorted(maps.Keys(owner.Variables)) {
			v := owner.Variables[name]
			if v == nil || v.Type != kind {
				continue
			}
			if system := owner.DesignSystem(); system != nil && system.Tokens[name].RenamedTo != "" {
				continue
			}
			refs = append(refs, "$"+prefix+name)
		}
	}
	appendTokens(d, "")
	for _, alias := range slices.Sorted(maps.Keys(d.Imports)) {
		if lib := d.Library(alias); lib != nil {
			appendTokens(lib, alias+":")
		}
	}
	return refs
}

func (s *canvas) bindProperty(e *ble.Expanded, property, reference string) error {
	name, ok := ble.VarName(reference)
	_, variable := s.Doc.VariableDefinition(name)
	if !ok || variable == nil || variable.Type != ble.PropertyTokenType(property) {
		return fmt.Errorf("choose a %s token for %s", ble.PropertyTokenType(property), property)
	}
	return s.editProps("Bind "+property, func() { s.setBindingValue(e, property, reference) })
}

func (s *canvas) unlinkProperty(e *ble.Expanded, property string) error {
	value, err := s.Doc.Eval(bindingValue(e, property), s.Doc.ThemeAt(e))
	if err != nil {
		return err
	}
	return s.editProps("Unlink "+property, func() { s.setBindingValue(e, property, value) })
}

// fieldMode is what an inspector field shows: a token's name and value while
// the property is bound, nothing while it is a plain value that is edited.
type fieldMode struct {
	bound      bool
	name, text string
}

// propertyBinding reads and writes one property of a layer that a token can set.
type propertyBinding struct {
	raw    func() any
	set    func(value any)
	bind   func(ref string)
	unlink func()
}

func (a *editorApp) propertyBinding(e *ble.Expanded, property, label string) propertyBinding {
	s := a.cv
	layer := func() *ble.Expanded { return a.fresh(e) }
	return propertyBinding{
		raw: func() any { return bindingValue(layer(), property) },
		set: func(v any) {
			s.WS.Coalesce("prop:" + property + ":" + e.Path())
			a.cv.showError(s.editProps("Set "+label, func() { s.setBindingValue(layer(), property, v) }))
		},
		bind:   func(ref string) { a.cv.showError(s.bindProperty(layer(), property, ref)) },
		unlink: func() { a.cv.showError(s.unlinkProperty(layer(), property)) },
	}
}

// inspectorField keeps bound values read-only until the user explicitly unlinks.
func (a *editorApp) inspectorField(e *ble.Expanded, property, label, kind string, lo, hi float64) {
	a.fieldWith(e, property, label, kind, numberOptions{Lo: lo, Hi: hi}, nil)
}

// fieldWith is inspectorField with the numeric cell's options and trailing,
// a control of its own that ends the cell, if any.
func (a *editorApp) fieldWith(e *ble.Expanded, property, label, kind string, o numberOptions, trailing func()) {
	s := a.cv
	layer := func() *ble.Expanded { return a.fresh(e) }
	tokenKind := ble.PropertyTokenType(property)
	b := a.propertyBinding(e, property, label)
	raw, bind, unlink := b.raw, b.bind, b.unlink
	commit := b.set
	resolved := func() (any, error) { return s.Doc.Eval(raw(), s.Doc.ThemeAt(layer())) }
	text := func() string {
		value, err := resolved()
		switch {
		case err != nil:
			return err.Error()
		case value == nil:
			return ""
		}
		return fmt.Sprint(value)
	}
	key := "field-" + e.Path() + "-" + property
	if kind == "color" {
		a.colorRow(e, key, label, raw, commit, bind, unlink)
		return
	}
	numeric := kind == "number" || kind == "percent"
	mode := func() fieldMode {
		name, bound := ble.VarName(raw())
		if !bound || tokenKind == "" {
			return fieldMode{}
		}
		return fieldMode{bound: true, name: name, text: text()}
	}
	ui.DynamicOn(live(mode), func(m fieldMode) {
		if m.bound {
			cell := func() ui.Element {
				return a.tokenCell(key, label, m.name, tokenKind, m.text, cellHeight, func() {
					a.overrideMark(e, property)
					cellLabel(label)
				}, nil, bind, unlink)
			}
			width := mygostyle.Of(mygostyle.Width(mygostyle.Fill))
			if numeric {
				width = mygostyle.Of(mygostyle.Width(0), mygostyle.Grow(1))
			}
			if trailing == nil {
				cell().Style(width)
				return
			}
			inspectorCell(key+"-row", cellHeight).Style(width, mygostyle.Padding(0, 6, 0, 0), mygostyle.Gap(4)).Children(func() {
				cell().Style(mygostyle.Grow(1), mygostyle.Height(cellHeight-2), mygostyle.Padding(0, 0, 0, 7))
				trailing()
			})
			return
		}
		if numeric {
			scale := 1.0
			switch {
			case kind == "percent":
				o.Suffix, scale = "%", 100
			case property == "rotation":
				o.Suffix = "°"
			}
			o.Step, o.Bindable = 1, tokenKind != ""
			o.Mark = func() { a.overrideMark(e, property) }
			number := func() float64 {
				value, _ := resolved()
				if v, ok := s.computedNumber(layer(), property, value); ok {
					value = v
				}
				val, _ := ble.Number(value)
				if str, ok := value.(string); ok {
					val, _ = strconv.ParseFloat(str, 64)
				}
				return val * scale
			}
			numberCell(key, label, number, func(v float64) { commit(v / scale) }, o, func(cell ui.Element) {
				if tokenKind != "" {
					// Over the label, so that it takes no width from the value
					// and no press meant for it.
					ui.Row().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(5), mygostyle.Left(4), mygostyle.Radius(4), mygostyle.Background(palette.raised),
						mygostyle.Opacity(0), mygostyle.GroupHover(mygostyle.Opacity(1)), mygostyle.FocusWithin(mygostyle.Opacity(1))).Children(func() {
						tokenControls(s.Doc, cell, label, tokenKind, false, bind, unlink)
					})
				}
				if trailing != nil {
					trailing()
				}
			})
			return
		}
		cell := inspectorCell(key, cellHeight).Style(mygostyle.Width(mygostyle.Fill))
		cell.Children(func() {
			a.overrideMark(e, property)
			cellLabel(label)
			if kind == "font" {
				a.fontPickerButton(e, text)
			} else {
				value := ui.NewSignal(text())
				ui.Watch(live(text), func(v, _ string) {
					if value.Peek() != v {
						value.Set(v)
					}
				})
				ui.TextInputBase(value).Key("value").OnChange(func() { commit(value.Peek()) }).Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Label(label)
			}
			if tokenKind != "" {
				tokenControls(s.Doc, cell, label, tokenKind, false, bind, unlink)
			}
		})
	})
}

func colorHex(c mygostyle.Color) string {
	return rgba.Color{R: c.R, G: c.G, B: c.B, A: c.A}.Hex()
}

func supportsPaint(e *ble.Expanded) bool {
	switch e.Node.Type {
	case "frame", "rectangle", "ellipse", "polygon", "path", "text", "icon", "group":
		return true
	}
	return false
}

func (s *canvas) applyToken(property, reference string) error {
	if property != "fill" && property != "stroke" {
		return fmt.Errorf("unsupported paint property %s", property)
	}
	name, ok := ble.VarName(reference)
	_, variable := s.Doc.VariableDefinition(name)
	if !ok || variable == nil || variable.Type != "color" {
		return errors.New("choose a color token")
	}
	selected := s.SelectionNodes()
	return s.WS.EditSimple("Apply "+property, func(_ *ble.Document) {
		for _, e := range selected {
			if supportsPaint(e) {
				s.setBindingValue(e, property, reference)
			}
		}
	})
}

func (s *canvas) applyTextStyle(alias, name string) error {
	owner := s.Doc
	prefix := ""
	if alias != "" {
		owner = s.Doc.Library(alias)
		prefix = alias + ":"
	}
	if owner == nil || owner.DesignSystem() == nil {
		return errors.New("design system unavailable")
	}
	style, ok := owner.DesignSystem().TextStyles[name]
	if !ok {
		return fmt.Errorf("unknown text style %s", name)
	}
	properties := map[string]string{}
	for property, value := range style.Properties {
		if !slices.ContainsFunc(ble.CatalogueTextFields, func(f ble.CatalogueTextField) bool { return f.Property == property }) {
			continue
		}
		token, bound := ble.VarName(value)
		_, variable := owner.VariableDefinition(token)
		if !bound || variable == nil || variable.Type != ble.PropertyTokenType(property) {
			return fmt.Errorf("text style %s: %s needs a %s token", name, property, ble.PropertyTokenType(property))
		}
		properties[property] = "$" + prefix + token
	}
	selected := s.SelectionNodes()
	return s.WS.EditSimple("Apply text style "+name, func(_ *ble.Document) {
		for _, e := range selected {
			if e.Node.Type == "text" {
				for _, property := range slices.Sorted(maps.Keys(properties)) {
					s.setBindingValue(e, property, properties[property])
				}
			}
		}
	})
}

var fontWeightNames = map[float64]string{100: "Thin", 200: "Extra light", 300: "Light", 400: "Regular", 500: "Medium", 600: "Semibold", 700: "Bold", 800: "Extra bold", 900: "Black"}

// textStyleSummary is a style's size and weight, such as "28 · Bold".
func (a *editorApp) textStyleSummary(alias string, style ble.TextStyleMetadata) string {
	resolve := func(property string) string {
		value := style.Properties[property]
		if token, bound := ble.VarName(value); bound {
			value = "$" + alias + ":" + token
		}
		v, err := a.cv.Doc.Eval(value, a.cv.Doc.DefaultTheme())
		if err != nil {
			return ""
		}
		if n, ok := ble.Number(v); ok {
			if weight, named := fontWeightNames[n]; named && property == "fontWeight" {
				return weight
			}
		}
		return tokenString(v)
	}
	var parts []string
	for _, part := range []string{resolve("fontSize"), resolve("fontWeight")} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " · ")
}
