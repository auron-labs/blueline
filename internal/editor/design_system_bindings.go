package editor

import (
	"errors"
	"fmt"
	"maps"
	"maquette/internal/mqt"
	"maquette/internal/render"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

func bindingValue(e *mqt.Expanded, property string) any {
	raw := e.Node.Props[property]
	if mqt.PropertyTokenType(property) == "color" {
		return mqt.PaintColor(raw)
	}
	return raw
}

func (s *canvas) setBindingValue(e *mqt.Expanded, property string, value any) {
	if mqt.PropertyTokenType(property) == "color" {
		value = mqt.WithPaintColor(e.Node.Props[property], value)
	}
	s.setProp(e, property, value)
}

func tokenReferences(d *mqt.Document, kind string) []string {
	var refs []string
	appendTokens := func(owner *mqt.Document, prefix string) {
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

func (s *canvas) bindProperty(e *mqt.Expanded, property, reference string) error {
	name, ok := mqt.VarName(reference)
	_, variable := s.Doc.VariableDefinition(name)
	if !ok || variable == nil || variable.Type != mqt.PropertyTokenType(property) {
		return fmt.Errorf("choose a %s token for %s", mqt.PropertyTokenType(property), property)
	}
	return s.WS.EditSimple("Bind "+property, func(d *mqt.Document) { s.setBindingValue(e, property, reference) })
}

func (s *canvas) unlinkProperty(e *mqt.Expanded, property string) error {
	value, err := s.Doc.Eval(bindingValue(e, property), s.Doc.ThemeAt(e))
	if err != nil {
		return err
	}
	return s.WS.EditSimple("Unlink "+property, func(d *mqt.Document) { s.setBindingValue(e, property, value) })
}

// inspectorField keeps bound values read-only until the user explicitly unlinks.
func (a *editorApp) inspectorField(c *ui.Context, e *mqt.Expanded, property, label, kind string, lo, hi float64) {
	s := a.cv
	raw := bindingValue(e, property)
	name, bound := mqt.VarName(raw)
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
	ui.Column(c.Key("field-" + e.Path() + "-" + property)).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
			components.Text(c, label)
			if bound && mqt.PropertyTokenType(property) != "" {
				components.Text(c, "$"+name).Label("Bound "+label+" to $"+name).Grow(1).MinWidth(0).SingleLine().Padding(3, 6).Background(appPalette(c).selected).Radius(4)
				components.Button(c, "×", components.ButtonGhost).Label("Unlink "+label).Padding(0, 5).OnClick(func() { a.bindingResult(s.unlinkProperty(e, property)) })
			} else {
				commit := func(v any) {
					s.WS.Coalesce("prop:" + property + ":" + e.Path())
					a.bindingResult(s.WS.EditSimple("Set "+label, func(d *mqt.Document) { s.setBindingValue(e, property, v) }))
				}
				if kind == "color" {
					col, _ := render.EvalColor(s.Doc, raw, s.Doc.ThemeAt(e))
					ui.ColorWell(c.Key("well"), &col).Label(label + " colour").OnChange(func() { commit(colorHex(col)) })
				}
				switch kind {
				case "percent":
					val, _ := mqt.Number(value)
					val *= 100
					components.NumberInput(c.Key("value"), &val, lo, hi, 1).Grow(1).MinWidth(0).Label(label).OnChange(func() { commit(val / 100) })
				case "number":
					val, _ := mqt.Number(value)
					if str, ok := value.(string); ok {
						val, _ = strconv.ParseFloat(str, 64)
					}
					components.NumberInput(c.Key("value"), &val, lo, hi, 1).Grow(1).MinWidth(0).Label(label).OnChange(func() { commit(val) })
				case "font":
					a.fontPickerButton(c, e, text)
				default:
					ui.TextInput(c.Key("value"), &text).Grow(1).MinWidth(0).Label(label).OnChange(func() { commit(text) })
				}
			}
			if mqt.PropertyTokenType(property) != "" {
				components.Button(c, "◇", components.ButtonGhost).Label("Bind "+label).Padding(0, 5).PopoverMenuButton(func(m *ui.Menu) {
					refs := tokenReferences(s.Doc, mqt.PropertyTokenType(property))
					if len(refs) == 0 {
						m.Item("No applicable tokens").Disabled(true)
					}
					for _, ref := range refs {
						if m.Item(ref).Chosen() {
							a.bindingResult(s.bindProperty(e, property, ref))
						}
					}
				})
			}
		})
		if bound && mqt.PropertyTokenType(property) != "" {
			components.Text(c, text).FontSize(11).TextColor(appPalette(c).muted).Wrap()
		}
	})
}

func colorHex(c ui.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
}

func (a *editorApp) bindingResult(err error) {
	if err != nil {
		a.cv.Status = err.Error()
		return
	}
}

func supportsPaint(e *mqt.Expanded) bool {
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
	name, ok := mqt.VarName(reference)
	_, variable := s.Doc.VariableDefinition(name)
	if !ok || variable == nil || variable.Type != "color" {
		return errors.New("choose a color token")
	}
	selected := s.SelectionNodes()
	return s.WS.EditSimple("Apply "+property, func(d *mqt.Document) {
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
		if !slices.ContainsFunc(mqt.CatalogueTextFields, func(f mqt.CatalogueTextField) bool { return f.Property == property }) {
			continue
		}
		token, bound := mqt.VarName(value)
		_, variable := owner.VariableDefinition(token)
		if !bound || variable == nil || variable.Type != mqt.PropertyTokenType(property) {
			return fmt.Errorf("text style %s: %s needs a %s token", name, property, mqt.PropertyTokenType(property))
		}
		properties[property] = "$" + prefix + token
	}
	selected := s.SelectionNodes()
	return s.WS.EditSimple("Apply text style "+name, func(d *mqt.Document) {
		for _, e := range selected {
			if e.Node.Type == "text" {
				for _, property := range slices.Sorted(maps.Keys(properties)) {
					s.setBindingValue(e, property, properties[property])
				}
			}
		}
	})
}

func (a *editorApp) systemApplyAssets(c *ui.Context, alias string, library *mqt.Document) {
	s := a.cv
	paint, text := false, false
	for _, e := range s.SelectionNodes() {
		paint = paint || supportsPaint(e)
		text = text || e.Node.Type == "text"
	}
	components.Text(c, "SYSTEM TOKENS").FontSize(11).TextColor(appPalette(c).muted)
	for _, name := range slices.Sorted(maps.Keys(library.Variables)) {
		variable := library.Variables[name]
		if variable == nil || library.DesignSystem().Tokens[name].RenamedTo != "" {
			continue
		}
		reference := "$" + alias + ":" + name
		value, err := s.Doc.Eval(reference, s.Doc.DefaultTheme())
		ui.Column(c.Key("system-token-" + reference)).FillWidth().Gap(3).Children(func() {
			components.Text(c, name).Wrap()
			if err != nil {
				components.Text(c, err.Error()).Wrap().TextColor(c.Theme().Danger)
			} else {
				components.Text(c, fmt.Sprint(value)).FontSize(11).TextColor(appPalette(c).muted).Wrap()
			}
			if variable.Type == "color" {
				ui.Row(c).Gap(5).Children(func() {
					components.Button(c, "Apply fill", components.ButtonSecondary).Label("Apply fill " + name).Disabled(!paint).OnClick(func() { a.bindingResult(s.applyToken("fill", reference)) })
					components.Button(c, "Apply stroke", components.ButtonSecondary).Label("Apply stroke " + name).Disabled(!paint).OnClick(func() { a.bindingResult(s.applyToken("stroke", reference)) })
				})
			}
		})
	}
	components.Text(c, "TEXT STYLES").FontSize(11).TextColor(appPalette(c).muted)
	for _, name := range slices.Sorted(maps.Keys(library.DesignSystem().TextStyles)) {
		components.Button(c.Key("apply-style-"+name), "Apply text style · "+name, components.ButtonSecondary).Label("Apply text style " + name).Disabled(!text).OnClick(func() { a.bindingResult(s.applyTextStyle(alias, name)) })
	}
}
