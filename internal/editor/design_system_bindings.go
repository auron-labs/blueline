package editor

import (
	"errors"
	"fmt"
	"maps"
	"maquette/internal/mqt"
	"maquette/internal/render"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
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
	tokenKind := mqt.PropertyTokenType(property)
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
		a.showError(s.WS.EditSimple("Set "+label, func(d *mqt.Document) { s.setBindingValue(e, property, v) }))
	}
	bind := func(ref string) { a.showError(s.bindProperty(e, property, ref)) }
	unlink := func() { a.showError(s.unlinkProperty(e, property)) }
	key := "field-" + e.Path() + "-" + property
	if kind == "color" {
		a.colorRow(c, e, key, label, raw, commit, bind, unlink)
		return
	}
	var after func(cell ui.Element)
	if tokenKind != "" {
		after = func(cell ui.Element) {
			tokenControls(c, s.Doc, cell, label, tokenKind, bound, kind == "number" || kind == "percent", bind, unlink)
		}
	}
	if kind == "number" || kind == "percent" {
		val, _ := mqt.Number(value)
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
		if bound {
			boundCell(c, key, label, name, text, after)
		} else if numberCell(c, key, label, &val, numberOptions{Suffix: suffix, Lo: lo, Hi: hi, Step: 1}, after) {
			commit(val / scale)
		}
		return
	}
	cell := inspectorCell(c, key, cellHeight).FillWidth()
	focused := false
	cell.Children(func() {
		cellLabel(c, label)
		switch {
		case bound:
			boundToken(c, label, name, text)
		case kind == "font":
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

// boundCell is a numeric cell whose value comes from a token. It names the
// token rather than the field, to fit half the width of the panel.
func boundCell(c *ui.Context, key, label, name, resolved string, after func(cell ui.Element)) {
	cell := inspectorCell(c, key, cellHeight).Width(0).Grow(1)
	cell.Children(func() {
		boundToken(c, label, name, resolved)
		after(cell)
	})
}

func colorHex(c ui.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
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

var fontWeightNames = map[float64]string{100: "Thin", 200: "Extra light", 300: "Light", 400: "Regular", 500: "Medium", 600: "Semibold", 700: "Bold", 800: "Extra bold", 900: "Black"}

// assetCard is a foldable card of rows in the Assets panel.
func (a *editorApp) assetCard(c *ui.Context, title string, icon *ui.SVG, count int, rows func()) {
	p := appPalette(c)
	if a.assetCardsOpen == nil {
		a.assetCardsOpen = map[string]bool{"Colours": true}
	}
	open := a.assetCardsOpen[title]
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	ui.Column(c.Key("asset-card-"+title)).FillWidth().Radius(10).Border(1, p.border).Background(p.raised).Clip().Children(func() {
		head := components.Button(c, "", components.ButtonGhost).Label(title).FillWidth().Height(44).Padding(0, 16).Radius(0).Background(p.raised)
		head.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, icon).Size(16, 16).TextColor(p.muted)
				components.Text(c, title).FontSize(14).Bold().Grow(1).MinWidth(0).SingleLine()
				components.Text(c, strconv.Itoa(count)).FontSize(12).TextColor(p.muted)
				components.Icon(c, chevron).Size(16, 16).TextColor(p.muted)
			})
		})
		if head.Clicked() {
			a.assetCardsOpen[title] = !open
		}
		if open {
			ui.Column(c).FillWidth().Padding(4, 8, 8).Gap(8).Children(rows)
		}
	})
}

// assetRow is one token in an asset card. A click runs apply, when there is
// one, and menu adds further actions.
func assetRow(c *ui.Context, key, label string, apply func(), menu func(*ui.Menu), leading func(), name, value string) {
	p := appPalette(c)
	content := func() {
		leading()
		components.Text(c, name).Grow(1).MinWidth(0).SingleLine()
		components.Text(c, value).FontSize(12).TextColor(p.muted).SingleLine()
	}
	if apply == nil {
		ui.Row(c.Key(key)).FillWidth().Height(36).Padding(0, 8).Gap(8).AlignItems(ui.Center).Radius(6).Border(1, p.border).Background(p.bg).Children(content)
		return
	}
	row := components.Button(c.Key(key), "", components.ButtonGhost).Label(label).FillWidth().Height(36).Padding(0, 8).Radius(6).Border(1, p.border).Background(p.bg).OnClick(apply)
	row.Children(func() { ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(content) })
	if menu != nil {
		row.ContextMenu(menu)
	}
}

func (a *editorApp) systemApplyAssets(c *ui.Context, alias string, library *mqt.Document) {
	s := a.cv
	p := appPalette(c)
	paint, text := false, false
	for _, e := range s.SelectionNodes() {
		paint = paint || supportsPaint(e)
		text = text || e.Node.Type == "text"
	}
	system := library.DesignSystem()
	styled := map[string]bool{}
	for _, style := range system.TextStyles {
		for _, value := range style.Properties {
			if name, ok := mqt.VarName(value); ok {
				styled[name] = true
			}
		}
	}
	var colours, sizes, others []string
	for _, name := range slices.Sorted(maps.Keys(library.Variables)) {
		variable := library.Variables[name]
		if variable == nil || system.Tokens[name].RenamedTo != "" || styled[name] && variable.Type != "color" {
			continue
		}
		switch variable.Type {
		case "color":
			colours = append(colours, name)
		case "number":
			sizes = append(sizes, name)
		default:
			others = append(others, name)
		}
	}
	value := func(name string) (any, error) { return s.Doc.Eval("$"+alias+":"+name, s.Doc.DefaultTheme()) }
	rows := func(names []string, label string, leading func(name string, value any) func(), apply func(reference string) (func(), func(*ui.Menu))) func() {
		return func() {
			for _, name := range names {
				reference := "$" + alias + ":" + name
				v, err := value(name)
				shown := tokenString(v)
				if err != nil {
					shown = err.Error()
				}
				var onClick func()
				var menu func(*ui.Menu)
				if apply != nil {
					onClick, menu = apply(reference)
				}
				assetRow(c, "system-token-"+reference, label+name, onClick, menu, leading(name, v), name, shown)
			}
		}
	}
	if len(colours) > 0 {
		a.assetCard(c, "Colours", lucide.Palette(), len(colours), rows(colours, "Apply fill ", func(_ string, v any) func() {
			return func() {
				swatch := ui.Box(c).Size(18, 18).Radius(3).Border(1, p.border)
				if color, ok := render.ParseColor(tokenString(v)); ok {
					swatch.Background(color)
				}
			}
		}, func(reference string) (func(), func(*ui.Menu)) {
			applyPaint := func(property string) {
				if !paint {
					s.Status = "Select a layer to apply a colour."
					return
				}
				a.showError(s.applyToken(property, reference))
			}
			return func() { applyPaint("fill") }, func(m *ui.Menu) {
				if m.Item("Apply as fill").Chosen() {
					applyPaint("fill")
				}
				if m.Item("Apply as stroke").Chosen() {
					applyPaint("stroke")
				}
			}
		}))
	}
	if len(sizes) > 0 {
		a.assetCard(c, "Spacing and radius", lucide.Ruler(), len(sizes), rows(sizes, "", func(name string, _ any) func() {
			icon := lucide.MoveHorizontal
			if strings.Contains(strings.ToLower(name), "radius") {
				icon = lucide.SquareRoundCorner
			}
			return func() { components.Icon(c, icon()).Size(14, 14).TextColor(p.muted) }
		}, nil))
	}
	if len(system.TextStyles) > 0 {
		a.assetCard(c, "Text styles", lucide.Type(), len(system.TextStyles), func() {
			for _, name := range slices.Sorted(maps.Keys(system.TextStyles)) {
				summary := a.textStyleSummary(alias, system.TextStyles[name])
				apply := func() {
					if !text {
						s.Status = "Select a text layer to apply a text style."
						return
					}
					a.showError(s.applyTextStyle(alias, name))
				}
				assetRow(c, "apply-style-"+name, "Apply text style "+name, apply, nil, func() { components.Icon(c, lucide.Type()).Size(14, 14).TextColor(p.muted) }, name, summary)
			}
		})
	}
	if len(others) > 0 {
		a.assetCard(c, "Other tokens", lucide.Shapes(), len(others), rows(others, "", func(string, any) func() {
			return func() { components.Icon(c, lucide.Hash()).Size(14, 14).TextColor(p.muted) }
		}, nil))
	}
}

// textStyleSummary is a style's size and weight, such as "28 · Bold".
func (a *editorApp) textStyleSummary(alias string, style mqt.TextStyleMetadata) string {
	resolve := func(property string) string {
		v, err := a.cv.Doc.Eval(strings.Replace(style.Properties[property], "$", "$"+alias+":", 1), a.cv.Doc.DefaultTheme())
		if err != nil {
			return ""
		}
		if n, ok := mqt.Number(v); ok {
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
