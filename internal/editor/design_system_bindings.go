package editor

import (
	"blueline/internal/ble"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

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
	return s.editProps("Bind "+property, e, func() { s.setBindingValue(e, property, reference) })
}

func (s *canvas) unlinkProperty(e *ble.Expanded, property string) error {
	value, err := s.Doc.Eval(bindingValue(e, property), s.Doc.ThemeAt(e))
	if err != nil {
		return err
	}
	return s.editProps("Unlink "+property, e, func() { s.setBindingValue(e, property, value) })
}

// inspectorField keeps bound values read-only until the user explicitly unlinks.
func (a *editorApp) inspectorField(c *ui.Context, e *ble.Expanded, property, label, kind string, lo, hi float64) {
	s := a.cv
	raw := bindingValue(e, property)
	name, bound := ble.VarName(raw)
	tokenKind := ble.PropertyTokenType(property)
	bound = bound && tokenKind != ""
	value, err := s.Doc.Eval(raw, s.Doc.ThemeAt(e))
	text := fmt.Sprint(value)
	if value == nil {
		text = ""
	}
	if err != nil {
		text = err.Error()
	}
	if kind == "number" || kind == "percent" {
		if v, ok := s.computedNumber(e, property, value); ok {
			value = v
		}
	}
	commit := func(v any) {
		s.WS.Coalesce("prop:" + property + ":" + e.Path())
		a.showError(s.editProps("Set "+label, e, func() { s.setBindingValue(e, property, v) }))
	}
	bind := func(ref string) { a.showError(s.bindProperty(e, property, ref)) }
	unlink := func() { a.showError(s.unlinkProperty(e, property)) }
	key := "field-" + e.Path() + "-" + property
	if kind == "color" {
		a.colorRow(c, e, key, label, raw, commit, bind, unlink)
		return
	}
	if bound {
		cell := a.tokenCell(c, key, label, name, tokenKind, text, cellHeight, func() { cellLabel(c, label) }, nil, bind, unlink)
		if kind == "number" || kind == "percent" {
			cell.Width(0).Grow(1)
		} else {
			cell.FillWidth()
		}
		return
	}
	var after func(cell ui.Element)
	if tokenKind != "" {
		after = func(cell ui.Element) {
			tokenControls(c, s.Doc, cell, label, tokenKind, false, false, bind, unlink)
		}
	}
	if kind == "number" || kind == "percent" {
		val, _ := ble.Number(value)
		if str, ok := value.(string); ok {
			val, _ = strconv.ParseFloat(str, 64)
		}
		suffix, scale := "", 1.0
		switch {
		case kind == "percent":
			suffix, scale = "%", 100
		case property == "rotation":
			suffix = "°"
		}
		val *= scale
		if numberCell(c, key, label, &val, numberOptions{Suffix: suffix, Lo: lo, Hi: hi, Step: 1}, after) {
			commit(val / scale)
		}
		return
	}
	cell := inspectorCell(c, key, cellHeight).FillWidth()
	focused := false
	cell.Children(func() {
		cellLabel(c, label)
		switch kind {
		case "font":
			a.fontPickerButton(c, e, text)
		default:
			input := ui.TextInputBase(c.Key("value"), &text).Grow(1).MinWidth(0).Label(label).OnChange(func() { commit(text) })
			focused = input.Focused()
		}
		if after != nil {
			after(cell)
		}
	})
	focusBorder(c, cell, focused)
}

func colorHex(c ui.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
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
		v, err := a.cv.Doc.Eval(strings.Replace(style.Properties[property], "$", "$"+alias+":", 1), a.cv.Doc.DefaultTheme())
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
