package editor

// inspector_fields.go: the bordered cells and rows the inspector's sections
// are built from: a numeric cell with its label inside, a colour row and the
// controls that bind a field to a token.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

const (
	cellHeight   = 32
	colorRowHigh = 36
)

// inspectorCell is the surface of a field: the page colour inside a border.
// Callers add what it holds with Children.
func inspectorCell(c *ui.Context, key string, height float32) ui.Element {
	p := appPalette(c)
	return ui.Row(c.Key(key)).MinWidth(0).Height(height).Padding(0, 8).Gap(8).AlignItems(ui.Center).Radius(6).Background(p.bg).Border(1, p.border)
}

// fieldRow lays cells out side by side, sharing the width.
func fieldRow(c *ui.Context, body func()) {
	ui.Row(c).FillWidth().Gap(8).Children(body)
}

// focusBorder marks the cell that holds the focus.
func focusBorder(c *ui.Context, cell ui.Element, focused bool) {
	if focused {
		cell.Border(1, appPalette(c).accent)
	}
}

// cellLabel is the muted name at the left of a cell.
func cellLabel(c *ui.Context, label string) {
	components.Text(c, label).FontSize(12).TextColor(appPalette(c).muted).SingleLine()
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
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

// numberDraft is the text being typed into a numeric cell and the value it
// last agreed with, so a change from elsewhere replaces it.
type numberDraft struct {
	text  string
	value float64
}

// numberOptions say what a numeric cell accepts and shows.
type numberOptions struct {
	Name         string // accessible name when it differs from the label
	Suffix       string // follows the value, such as "%"
	Lo, Hi, Step float64
}

// numberCell is a numeric field with its label inside at the left and its
// value right-aligned. Valid in-range text applies as it is typed, and Up and
// Down step the value. It reports a change to *value; after holds anything that
// ends the cell, such as the token controls.
func numberCell(c *ui.Context, key, label string, value *float64, o numberOptions, after func(cell ui.Element)) bool {
	changed := false
	if o.Name == "" {
		o.Name = label
	}
	cell := inspectorCell(c, key, cellHeight).Width(0).Grow(1)
	draft := ui.Local(cell, "draft", func() numberDraft { return numberDraft{text: formatNumber(*value), value: *value} })
	if draft.value != *value {
		*draft = numberDraft{text: formatNumber(*value), value: *value}
	}
	apply := func(v float64) {
		*value, draft.value = v, v
		changed = true
	}
	focused := false
	cell.Children(func() {
		cellLabel(c, label)
		ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Children(func() {
			input := ui.TextInputBase(c, &draft.text).Grow(1).MinWidth(0).TextAlign(ui.End).Label(o.Name)
			if input.Changed() {
				if v, err := strconv.ParseFloat(strings.TrimSpace(draft.text), 64); err == nil && !math.IsInf(v, 0) && v >= o.Lo && v <= o.Hi {
					apply(v)
				}
			}
			nudge := func(delta float64) {
				apply(max(o.Lo, min(o.Hi, math.Round((*value+delta)*100)/100)))
				draft.text = formatNumber(*value)
			}
			if input.Shortcut(0, ui.KeyUp) {
				nudge(o.Step)
			}
			if input.Shortcut(0, ui.KeyDown) {
				nudge(-o.Step)
			}
			focused = input.Focused()
			if !focused || input.Submitted() {
				draft.text = formatNumber(*value)
			}
			if o.Suffix != "" {
				components.Text(c, o.Suffix).FontSize(12).SingleLine()
			}
		})
		if after != nil {
			after(cell)
		}
	})
	focusBorder(c, cell, focused)
	return changed
}

// tokenControls ends a field that can hold a token: the button that unlinks a
// bound value and the one that binds it. The bind button shows while the cell
// is hovered or bound; a narrow cell leaves it out once bound, since the value
// is unlinked before it is bound again.
func tokenControls(c *ui.Context, doc *ble.Document, cell ui.Element, label, kind string, bound, narrow bool, bind func(ref string), unlink func()) {
	if bound {
		components.IconButton(c, lucide.X(), "Unlink "+label, components.IconButtonCompact).OnClick(unlink)
		if narrow {
			return
		}
	}
	button := components.IconButton(c, lucide.Diamond(), "Bind "+label, components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
		refs := tokenReferences(doc, kind)
		if len(refs) == 0 {
			m.Item("No applicable tokens").Disabled(true)
		}
		for _, ref := range refs {
			if m.Item(ref).Chosen() {
				bind(ref)
			}
		}
	})
	if !bound && !cell.Hovered() {
		button.Opacity(0)
	}
}

// boundToken shows the token a field is bound to, with the value it resolves to
// in a tooltip.
func boundToken(c *ui.Context, label, name, resolved string) {
	components.Text(c, tokenName(name)).Label("Bound " + label + " to $" + name).Tooltip("$" + name + " = " + resolved).
		Grow(1).MinWidth(0).SingleLine().TextAlign(ui.End).TextColor(appPalette(c).accent)
}

// colorRow is a colour field: a swatch that opens the picker, the token the
// colour is bound to or its hex value, and its opacity. bind and unlink default
// to writing the token reference or the resolved colour through set.
func (a *editorApp) colorRow(c *ui.Context, e *ble.Expanded, key, label string, raw any, set func(any), bind func(ref string), unlink func()) {
	doc := a.cv.Doc
	name, bound := ble.VarName(raw)
	col, resolved := render.EvalColor(doc, raw, doc.ThemeAt(e))
	if bind == nil {
		bind = func(ref string) { set(ref) }
	}
	if unlink == nil {
		unlink = func() { set(colorHex(col)) }
	}
	cell := inspectorCell(c, key, colorRowHigh).FillWidth()
	focused := false
	cell.Children(func() {
		switch {
		case bound:
			ui.Box(c).Width(18).Height(18).Radius(4).Border(1, appPalette(c).border).Background(col)
			components.Text(c, tokenName(name)).Label("Bound " + label + " to $" + name).Tooltip("$" + name).Grow(1).MinWidth(0).SingleLine()
		default:
			well := col
			ui.ColorWell(c.Key("well"), &well).Label(label + " colour").Width(18).Height(18).OnChange(func() {
				a.cv.WS.Coalesce("color:" + key)
				set(colorHex(well))
			})
			text, _ := raw.(string)
			if raw != nil && text == "" && resolved {
				text = colorHex(col)
			}
			input := ui.TextInputBase(c.Key("value-"+key), &text).Grow(1).MinWidth(0).Label(label).Placeholder("None")
			if input.Changed() {
				a.cv.WS.Coalesce("color:" + key)
				set(text)
			}
			focused = input.Focused()
		}
		if resolved {
			components.Text(c, strconv.Itoa(int(math.Round(float64(col.A)/255*100)))+"%").FontSize(12).TextColor(appPalette(c).muted).SingleLine()
		}
		tokenControls(c, doc, cell, label, "color", bound, false, bind, unlink)
	})
	focusBorder(c, cell, focused)
}

// rowActions overlays a list row's buttons, inset from its right edge, while the
// pointer is over the row, in place of what the row shows there.
func rowActions(c *ui.Context, row ui.Element, inset float32, buttons func()) {
	bar := ui.Row(c.Key("actions")).Absolute().Top(1).Bottom(1).Right(1+inset).Gap(0).AlignItems(ui.Center).Padding(0, 4).Radius(5).Background(appPalette(c).bg)
	bar.Children(buttons)
	if !row.Hovered() {
		bar.Opacity(0)
	}
}
