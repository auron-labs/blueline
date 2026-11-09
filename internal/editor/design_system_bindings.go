package editor

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/pen"
)

func tokenType(property string) string {
	switch property {
	case "fill", "stroke", "color":
		return "color"
	case "width", "height", "gap", "padding", "cornerRadius", "fontSize", "fontWeight", "letterSpacing":
		return "number"
	case "fontFamily", "fontStyle":
		return "string"
	}
	return ""
}

func bindingValue(e *pen.Expanded, property string) any {
	raw := e.Node.Props[property]
	if tokenType(property) == "color" {
		return pen.PaintColor(raw)
	}
	return raw
}

func (s *session) setBindingValue(e *pen.Expanded, property string, value any) {
	if tokenType(property) == "color" {
		value = pen.WithPaintColor(e.Node.Props[property], value)
	}
	s.setProp(e, property, value)
}

func tokenReferences(d *pen.Document, kind string) []string {
	var refs []string
	appendTokens := func(owner *pen.Document, prefix string) {
		for _, name := range sortedKeys(owner.Variables) {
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
	for _, alias := range sortedKeys(d.Imports) {
		if lib := d.Library(alias); lib != nil {
			appendTokens(lib, alias+":")
		}
	}
	return refs
}

func (s *session) bindProperty(e *pen.Expanded, property, reference string) error {
	name, ok := pen.VarName(reference)
	_, variable := s.doc.VariableDefinition(name)
	if !ok || variable == nil || variable.Type != tokenType(property) {
		return fmt.Errorf("choose a %s token for %s", tokenType(property), property)
	}
	return s.ws.EditSimple("Bind "+property, func(d *pen.Document) { s.setBindingValue(e, property, reference) })
}

func (s *session) unlinkProperty(e *pen.Expanded, property string) error {
	value, err := s.doc.Eval(bindingValue(e, property), s.themeOf(e))
	if err != nil {
		return err
	}
	return s.ws.EditSimple("Unlink "+property, func(d *pen.Document) { s.setBindingValue(e, property, value) })
}

// inspectorField keeps bound values read-only until the user explicitly unlinks.
func (a *editorApp) inspectorField(c *ui.Context, e *pen.Expanded, property, label, kind string, lo, hi float64) {
	s := a.sess
	raw := bindingValue(e, property)
	name, bound := pen.VarName(raw)
	value, err := s.doc.Eval(raw, s.themeOf(e))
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
	ui.Column(c.Key("field-" + s.pathOf(e) + "-" + property)).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
			components.Text(c, label)
			if bound && tokenType(property) != "" {
				components.Text(c, "$"+name).Label("Bound "+label+" to $"+name).Grow(1).MinWidth(0).SingleLine().Padding(3, 6).Background(appPalette(c).selected).Radius(4)
				components.Button(c, "×", components.ButtonGhost).Label("Unlink "+label).Padding(0, 5).OnClick(func() { a.bindingResult(s.unlinkProperty(e, property)) })
			} else {
				commit := func(v any) {
					s.ws.Coalesce("prop:" + property + ":" + s.pathOf(e))
					a.bindingResult(s.ws.EditSimple("Set "+label, func(d *pen.Document) { s.setBindingValue(e, property, v) }))
				}
				if kind == "color" {
					col, _ := evalColor(s.doc, raw, s.themeOf(e))
					ui.ColorWell(c.Key("well"), &col).Label(label + " colour").OnChange(func() { commit(colorHex(col)) })
				}
				if kind == "percent" {
					val, _ := pen.Number(value)
					val *= 100
					components.NumberInput(c.Key("value"), &val, lo, hi, 1).Grow(1).MinWidth(0).Label(label).OnChange(func() { commit(val / 100) })
				} else if kind == "number" {
					val, _ := pen.Number(value)
					if str, ok := value.(string); ok {
						val, _ = strconv.ParseFloat(str, 64)
					}
					components.NumberInput(c.Key("value"), &val, lo, hi, 1).Grow(1).MinWidth(0).Label(label).OnChange(func() { commit(val) })
				} else if kind == "font" {
					a.fontPickerButton(c, e, text)
				} else {
					ui.TextInput(c.Key("value"), &text).Grow(1).MinWidth(0).Label(label).OnChange(func() { commit(text) })
				}
			}
			if tokenType(property) != "" {
				components.Button(c, "◇", components.ButtonGhost).Label("Bind "+label).Padding(0, 5).PopoverMenuButton(func(m *ui.Menu) {
					refs := tokenReferences(s.doc, tokenType(property))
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
		if bound && tokenType(property) != "" {
			components.Text(c, text).FontSize(11).TextColor(appPalette(c).muted).Wrap()
		}
	})
}

// colorHex formats c as the format's "#RRGGBB", with alpha when not opaque.
func colorHex(c ui.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
}

func (a *editorApp) bindingResult(err error) {
	if err != nil {
		a.sess.status = err.Error()
		return
	}
	a.sess.refresh()
}

func supportsPaint(e *pen.Expanded) bool {
	switch e.Node.Type {
	case "frame", "rectangle", "ellipse", "polygon", "path", "text", "icon", "group":
		return true
	}
	return false
}

func (s *session) applyToken(property, reference string) error {
	if property != "fill" && property != "stroke" {
		return fmt.Errorf("unsupported paint property %s", property)
	}
	name, ok := pen.VarName(reference)
	_, variable := s.doc.VariableDefinition(name)
	if !ok || variable == nil || variable.Type != "color" {
		return fmt.Errorf("choose a color token")
	}
	selected := s.selectionNodes()
	return s.ws.EditSimple("Apply "+property, func(d *pen.Document) {
		for _, e := range selected {
			if supportsPaint(e) {
				s.setBindingValue(e, property, reference)
			}
		}
	})
}

func (s *session) applyTextStyle(alias, name string) error {
	owner := s.doc
	prefix := ""
	if alias != "" {
		owner = s.doc.Library(alias)
		prefix = alias + ":"
	}
	if owner == nil || owner.DesignSystem() == nil {
		return fmt.Errorf("design system unavailable")
	}
	style, ok := owner.DesignSystem().TextStyles[name]
	if !ok {
		return fmt.Errorf("unknown text style %s", name)
	}
	properties := map[string]string{}
	for property, value := range style.Properties {
		if property != "fontFamily" && property != "fontSize" && property != "fontWeight" && property != "letterSpacing" && property != "fill" && property != "fontStyle" {
			continue
		}
		token, bound := pen.VarName(value)
		_, variable := owner.VariableDefinition(token)
		if !bound || variable == nil || variable.Type != tokenType(property) {
			return fmt.Errorf("text style %s: %s needs a %s token", name, property, tokenType(property))
		}
		properties[property] = "$" + prefix + token
	}
	selected := s.selectionNodes()
	return s.ws.EditSimple("Apply text style "+name, func(d *pen.Document) {
		for _, e := range selected {
			if e.Node.Type == "text" {
				for _, property := range sortedKeys(properties) {
					s.setBindingValue(e, property, properties[property])
				}
			}
		}
	})
}

func (a *editorApp) systemApplyAssets(c *ui.Context, alias string, library *pen.Document) {
	s := a.sess
	paint, text := false, false
	for _, e := range s.selectionNodes() {
		paint = paint || supportsPaint(e)
		text = text || e.Node.Type == "text"
	}
	components.Text(c, "SYSTEM TOKENS").FontSize(11).TextColor(appPalette(c).muted)
	for _, name := range sortedKeys(library.Variables) {
		variable := library.Variables[name]
		if variable == nil || library.DesignSystem().Tokens[name].RenamedTo != "" {
			continue
		}
		reference := "$" + alias + ":" + name
		value, err := s.doc.Eval(reference, s.doc.DefaultTheme())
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
	for _, name := range sortedKeys(library.DesignSystem().TextStyles) {
		components.Button(c.Key("apply-style-"+name), "Apply text style · "+name, components.ButtonSecondary).Label("Apply text style " + name).Disabled(!text).OnClick(func() { a.bindingResult(s.applyTextStyle(alias, name)) })
	}
}
