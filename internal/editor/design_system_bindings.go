package editor

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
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
		switch {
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
	return s.WS.EditSimple("Apply "+property, func(d *ble.Document) {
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
	return s.WS.EditSimple("Apply text style "+name, func(d *ble.Document) {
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

// assetCard is a foldable list of rows in the Assets panel, set off by a
// hairline.
func (a *editorApp) assetCard(c *ui.Context, title string, count int, rows func()) {
	p := appPalette(c)
	if a.assetCardsOpen == nil {
		a.assetCardsOpen = map[string]bool{"Colours": true}
	}
	open := a.assetCardsOpen[title]
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	ui.Column(c.Key("asset-card-"+title)).FillWidth().Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		head := components.Button(c, "", components.ButtonGhost).Label(title).FillWidth().Height(44).Padding(0).Radius(6)
		head.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Text(c, title).FontSize(13).FontWeight(500).MinWidth(0).SingleLine()
				components.Text(c, strconv.Itoa(count)).FontSize(12).TextColor(p.tertiary)
				ui.Spacer(c).Grow(1)
				components.Icon(c, chevron).Size(14, 14).TextColor(p.tertiary)
			})
		})
		if head.Clicked() {
			a.assetCardsOpen[title] = !open
		}
		if open {
			ui.Column(c).FillWidth().Padding(0, 0, 12).Gap(2).Children(rows)
		}
	})
}

// assetRow is one token in an asset card. A click runs apply, when there is
// one, and menu adds further actions.
func assetRow(c *ui.Context, key, label string, apply func(), menu func(*ui.Menu), leading func(), name, value string) {
	p := appPalette(c)
	content := func() {
		leading()
		components.Text(c, name).FontSize(13).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine()
		components.Text(c, value).Font(monoFont).FontSize(12).TextColor(p.muted).SingleLine()
	}
	if apply == nil {
		ui.Row(c.Key(key)).FillWidth().Height(32).Padding(0, 8, 0, 0).Gap(8).AlignItems(ui.Center).Children(content)
		return
	}
	row := components.Button(c.Key(key), "", components.ButtonGhost).Label(label).FillWidth().Height(32).Padding(0, 8, 0, 0).Radius(6).OnClick(apply)
	row.Children(func() { ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(content) })
	if menu != nil {
		row.ContextMenu(menu)
	}
}

func (a *editorApp) systemApplyAssets(c *ui.Context, alias string, library *ble.Document) {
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
			if name, ok := ble.VarName(value); ok {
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
		a.assetCard(c, "Colours", len(colours), rows(colours, "Apply fill ", func(_ string, v any) func() {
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
		a.assetCard(c, "Spacing and radius", len(sizes), rows(sizes, "", func(name string, _ any) func() {
			icon := lucide.MoveHorizontal
			if strings.Contains(strings.ToLower(name), "radius") {
				icon = lucide.SquareRoundCorner
			}
			return func() { components.Icon(c, icon()).Size(14, 14).TextColor(p.muted) }
		}, nil))
	}
	if len(system.TextStyles) > 0 {
		a.assetCard(c, "Text styles", len(system.TextStyles), func() {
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
		a.assetCard(c, "Other tokens", len(others), rows(others, "", func(string, any) func() {
			return func() { components.Icon(c, lucide.Hash()).Size(14, 14).TextColor(p.muted) }
		}, nil))
	}
}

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
