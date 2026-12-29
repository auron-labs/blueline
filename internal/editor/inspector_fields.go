package editor

// inspector_fields.go: the bordered cells and rows the inspector's sections
// are built from: a numeric cell with its label inside, a colour row and the
// controls that bind a field to a token.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"math"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const (
	cellHeight      = 32
	colorRowHigh    = 36
	cellChoiceWidth = 60
)

// inspectorCell is the surface of a field the person can edit: filled, with
// an accent border while it holds the focus. Callers add what it holds with
// Children. It is a group, so what it holds can show while it is hovered.
func inspectorCell(key string, height float32) ui.Element {
	p := palette
	return ui.Row().Key(key).Group().Style(s.MinWidth(0), s.Height(height), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.Radius(6), s.Background(p.raised), s.BorderWidth(1), s.BorderColor(p.raised),
		s.FocusWithin(s.BorderColor(p.accent)))
}

// fieldRow lays cells out side by side, sharing the width.
func fieldRow(body func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(body)
}

// cellChoice is a dropdown inside a cell, without a surface of its own.
func cellChoice(value *ui.Signal[string], options []string, label string) ui.Element {
	p := palette
	return ui.Select(value, options).Style(s.Width(cellChoiceWidth), s.MinWidth(0), s.NoShrink(true), s.Height(cellHeight-4), s.Padding(0, 2), s.Gap(4), s.Justify(s.End), s.FontSize(12), s.TextColor(p.muted), s.Background(s.RGBA(0, 0, 0, 0)), s.BorderWidth(0)).Label(label)
}

// cellLabel is the muted name at the left of a cell.
func cellLabel(label string) ui.Element {
	return components.Text(label).Style(s.FontSize(12), s.TextColor(palette.muted), s.SingleLine(true))
}

// tokenName is a token reference without its library alias, as the design
// system names it.
func tokenName(name string) string {
	_, short, found := strings.Cut(name, ":")
	if !found {
		return name
	}
	return short
}

func formatNumber(v float64) string {
	return strconv.FormatFloat(ble.RoundTo(v, 2), 'f', -1, 64)
}

// numberOptions say what a numeric cell accepts and shows.
type numberOptions struct {
	Name         string         // accessible name when it differs from the label
	Suffix       string         // follows the value, such as "%"
	Icon         func() *ui.SVG // shown in place of the label
	Bindable     bool           // the label gives way to a button while hovered
	Lo, Hi, Step float64
	Mark         func() // leads the cell, saying something of its value
}

// numberCell is a numeric field with its label inside, ahead of its value.
// Valid in-range text calls set as it is typed, and Up and Down step the value.
// value is read as the editor changes, so the field follows changes made
// elsewhere; after holds anything that ends the cell, such as the token
// controls.
func numberCell(key, label string, value func() float64, set func(float64), o numberOptions, after func(cell ui.Element)) {
	if o.Name == "" {
		o.Name = label
	}
	format := func(v float64) string { return formatNumber(v) + o.Suffix }
	parse := func(text string) (float64, error) {
		if o.Suffix != "" {
			text = strings.ReplaceAll(text, o.Suffix, "")
		}
		return strconv.ParseFloat(strings.TrimSpace(text), 64)
	}
	text := ui.NewSignal(format(value()))
	// A change from elsewhere replaces the text; what agrees with it, as "12."
	// does with 12, is left to be typed on.
	ui.Watch(live(value), func(v, _ float64) {
		if n, err := parse(text.Get()); err != nil || n != v {
			text.Set(format(v))
		}
	})
	showValue := func() { text.Set(format(value())) }
	nudge := func(delta float64) {
		v := max(o.Lo, min(o.Hi, ble.RoundTo(value()+delta, 2)))
		set(v)
		text.Set(format(v))
	}
	cell := inspectorCell(key, cellHeight).Style(s.Width(0), s.Grow(1))
	cell.Children(func() {
		if o.Mark != nil {
			o.Mark()
		}
		if o.Icon != nil {
			components.Icon(o.Icon()).Style(s.Width(14), s.Height(14), s.TextColor(palette.muted))
		} else if name := cellLabel(label); o.Bindable {
			name.Style(s.GroupHover(s.Opacity(0)))
		}
		input := ui.TextInputBase(text).OnChange(func() {
			if v, err := parse(text.Get()); err == nil && !math.IsInf(v, 0) && v >= o.Lo && v <= o.Hi {
				set(v)
			}
		}).OnSubmit(showValue).Style(s.Grow(1), s.MinWidth(0)).Label(o.Name)
		input.OnShortcut(0, ui.KeyUp, func() { nudge(o.Step) })
		input.OnShortcut(0, ui.KeyDown, func() { nudge(-o.Step) })
		input.OnFocus(func(in bool) {
			if !in {
				showValue()
			}
		})
		if after != nil {
			after(cell)
		}
	})
}

// tokenControls ends a field that can hold a token: the button that unlinks a
// bound value and the one that binds it. The bind button shows while the cell
// is hovered or bound.
func tokenControls(doc *ble.Document, cell ui.Element, label, kind string, bound bool, bind func(ref string), unlink func()) {
	if bound {
		components.IconButton(lucide.X(), "Unlink "+label, components.IconButtonCompact).OnClick(unlink)
	}
	button := components.IconButton(lucide.Diamond(), "Bind "+label, components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
		refs := tokenReferences(doc, kind)
		if len(refs) == 0 {
			m.Item("No applicable tokens").Disabled(true)
		}
		for _, ref := range refs {
			m.Item(ref).OnClick(act(func() { bind(ref) }))
		}
	})
	if !bound {
		cell.Group()
		button.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)))
	}
}

// colorMode is what a colour row shows: the token the colour is bound to and
// the colour it resolves to, or neither while it is a plain colour.
type colorMode struct {
	bound     bool
	name, hex string
}

// colorRow is a colour field: a swatch that opens the picker, the token the
// colour is bound to or its hex value, and its opacity. raw is read as the
// editor changes. bind and unlink default to writing the token reference or
// the resolved colour through set.
func (a *editorApp) colorRow(e *ble.Expanded, key, label string, raw func() any, set func(any), bind func(ref string), unlink func()) {
	doc := a.cv.Doc
	cur := a.current(e)
	resolve := func() (value any, col s.Color, ok bool) {
		value = raw()
		if ce := cur(); ce != nil {
			col, ok = render.EvalColor(doc, value, doc.ThemeAt(ce))
		}
		return value, col, ok
	}
	if bind == nil {
		bind = func(ref string) { set(ref) }
	}
	if unlink == nil {
		unlink = func() {
			if ce := cur(); ce != nil {
				set(a.cv.detachedColor(raw(), ce))
			}
		}
	}
	opacity := func() {
		resolved := func() bool { _, _, ok := resolve(); return ok }
		ui.Show(live(resolved), func() {
			ui.Text(live(func() string {
				_, col, _ := resolve()
				return textfmt.Percent(float64(col.A) / 255)
			})).Style(s.FontSize(12), s.TextColor(palette.muted), s.SingleLine(true))
		})
	}
	mode := func() colorMode {
		value, col, _ := resolve()
		name, bound := ble.VarName(value)
		if !bound {
			return colorMode{}
		}
		return colorMode{bound: true, name: name, hex: colorHex(col)}
	}
	ui.DynamicOn(live(mode), func(m colorMode) {
		if m.bound {
			_, col, _ := resolve()
			a.tokenCell(key, label, m.name, "color", m.hex, colorRowHigh, func() {
				ui.Box().Style(s.Width(18), s.Height(18), s.Radius(4), s.BorderWidth(1), s.BorderColor(palette.border), s.Background(col))
			}, opacity, bind, unlink).Style(s.Width(s.Fill))
			return
		}
		cell := inspectorCell(key, colorRowHigh).Style(s.Width(s.Fill))
		cell.Children(func() {
			well := bound(func() s.Color { _, col, _ := resolve(); return col }, func(c s.Color) {
				a.cv.WS.Coalesce("color:" + key)
				set(colorHex(c))
			})
			ui.ColorWell(well).Key("well").Label(label+" colour").Style(s.Width(18), s.Height(18), s.Padding(0), s.Overflow(s.Clip), s.AlignSelf(s.Center))
			text := bound(func() string {
				value, col, ok := resolve()
				text, _ := value.(string)
				if value != nil && text == "" && ok {
					text = colorHex(col)
				}
				return text
			}, func(v string) {
				a.cv.WS.Coalesce("color:" + key)
				set(v)
			})
			ui.TextInputBase(text).Placeholder("None").Key("value-"+key).Style(s.Grow(1), s.MinWidth(0)).Label(label)
			opacity()
			tokenControls(doc, cell, label, "color", false, bind, unlink)
		})
	})
}

// rowActions overlays a list row's buttons, inset from its right edge, while the
// pointer is over the row, in place of what the row shows there.
func rowActions(row ui.Element, inset float32, buttons func()) {
	row.Group()
	ui.Row().Key("actions").Style(s.Position(s.Absolute), s.Top(1), s.Bottom(1), s.Right(1+inset), s.Gap(0), s.Align(s.Center), s.Padding(0, 4), s.Radius(5), s.Background(palette.bg),
		s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusWithin(s.Opacity(1))).Children(buttons)
}

func propStr(s *session.Session, e *ble.Expanded, key string) string {
	v, ok := s.Doc.EvalStr(e.Node, key, s.Doc.ThemeAt(e))
	if !ok {
		if raw, ok2 := e.Node.Get(key); ok2 {
			if ss, ok3 := raw.(string); ok3 {
				return ss
			}
		}
		return ""
	}
	return v
}

func propNum(s *session.Session, e *ble.Expanded, key string) float64 {
	v, _ := s.Doc.EvalNum(e.Node, key, s.Doc.ThemeAt(e))
	return v
}

func (a *editorApp) numField(e *ble.Expanded, key, label string, lo, hi float64) {
	a.inspectorField(e, key, label, "number", lo, hi)
}

func (a *editorApp) strField(e *ble.Expanded, key, label string) {
	a.inspectorField(e, key, label, "string", 0, 0)
}

func (a *editorApp) colorField(e *ble.Expanded, key, label string) {
	a.inspectorField(e, key, label, "color", 0, 0)
}
