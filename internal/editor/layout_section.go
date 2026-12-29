package editor

// layout_section.go: the Properties panel's Layout section: where a layer sits,
// how big it is and how a frame or group lays out its children.

import (
	"blueline/internal/ble"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// layoutSection is the layer's place and size, then its children's layout.
func (a *editorApp) layoutSection(e *ble.Expanded) {
	a.propertySection("Layout", func() {
		a.positionFields(e)
		if e.Node.Type == "frame" || e.Node.Type == "group" {
			a.autoLayoutFields(e)
		}
	})
}

// sizeCellMinWidth is the narrowest a width or height cell with a sizing
// choice shares a row.
const sizeCellMinWidth = 150

// positionStructure is what decides which fields place and size a layer.
type positionStructure struct {
	flow, inLayout, widthFill, heightFill bool
	parent                                string
}

// positionFields are where the layer sits and how big it is.
func (a *editorApp) positionFields(e *ble.Expanded) {
	s := a.cv
	structure := func() positionStructure {
		e := a.fresh(e)
		st := positionStructure{
			flow:       s.inFlow(e),
			widthFill:  s.sizingMode(e, "width") == sizeFill,
			heightFill: s.sizingMode(e, "height") == sizeFill,
		}
		st.inLayout = e.Parent != nil && e.Parent.Node.Type == "frame" && (st.flow || e.Node.Str("layoutPosition") == "absolute")
		if st.flow {
			st.parent = e.Parent.Node.Name()
		}
		return st
	}
	ui.DynamicOn(live(structure), func(st positionStructure) {
		e := a.fresh(e)
		a.alignmentSection()
		fieldRow(func() {
			if st.flow {
				layoutCell("x", "X", func() string { return formatNumber(s.layoutNumber(a.fresh(e), "x")) })
				layoutCell("y", "Y", func() string { return formatNumber(s.layoutNumber(a.fresh(e), "y")) })
			} else {
				a.numField(e, "x", "X", -1e6, 1e6)
				a.numField(e, "y", "Y", -1e6, 1e6)
			}
			a.fieldWith(e, "rotation", "Rotation", "number", numberOptions{Icon: lucide.RotateCw, Lo: -360, Hi: 360}, nil)
		})
		if st.flow {
			components.Text("Placed by the "+st.parent+" frame's auto layout.").Style(style.FontSize(12), style.TextColor(palette.muted), style.Width(style.Fill))
		}
		// A cell with a sizing choice takes its own row in a narrow panel,
		// where half a row leaves no room for the value.
		var minWidth float32
		if len(s.sizingOptions(e, "width", st.flow)) > 1 {
			minWidth = sizeCellMinWidth
		}
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true)).Children(func() {
			for _, size := range [][2]string{{"width", "W"}, {"height", "H"}} {
				ui.Row().Style(style.Width(0), style.Grow(1), style.MinWidth(minWidth)).Children(func() {
					a.sizeField(e, size[0], size[1], st.flow)
				})
			}
		})
		if st.inLayout {
			absolute := bound(func() bool { return !s.inFlow(a.fresh(e)) }, func(on bool) {
				e := a.fresh(e)
				box := s.layout().Boxes.At(e)
				a.cv.showError(s.WS.EditSimple("Set absolute position", func(_ *ble.Document) {
					if on {
						s.setProp(e, "layoutPosition", "absolute")
						s.setPosition(e, box.X, box.Y)
					} else {
						s.setProp(e, "layoutPosition", nil)
					}
				}))
			})
			components.Checkbox(absolute, "Ignore auto layout")
		}
	})
}

// layoutNumber is a position or size as layout placed it.
func (s *canvas) layoutNumber(e *ble.Expanded, property string) float64 {
	v, _ := s.computedNumber(e, property, nil)
	return v
}

// layoutCell shows a position layout sets, so it cannot be typed.
func layoutCell(key, label string, value func() string) {
	ui.Row().Key(key).Style(style.Width(0), style.Grow(1), style.MinWidth(0), style.Height(cellHeight), style.Padding(0, 8), style.Gap(8), style.Align(style.Center)).Children(func() {
		cellLabel(label)
		ui.Text(live(value)).Style(style.FontSize(13), style.TextColor(palette.muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Label(label + " set by layout")
	})
}

// sizeField edits a width or height with its sizing inside the cell. One that
// fills the space layout gives it shows that size, which cannot be typed.
func (a *editorApp) sizeField(e *ble.Expanded, property, label string, flow bool) {
	s := a.cv
	var mode func()
	// A previewed screen's width is the width it is previewed at.
	previewWidth := property == "width" && e.Parent == nil && s.previewed(e)
	if options := s.sizingOptions(e, property, flow); len(options) > 1 && !previewWidth {
		mode = func() { a.sizingSelect(e, property, label, options) }
	}
	if s.sizingMode(e, property) != sizeFill {
		a.fieldWith(e, property, label, "number", numberOptions{Hi: 1e6}, mode)
		return
	}
	cell := inspectorCell("fill-"+property, cellHeight).Style(style.Width(0), style.Grow(1), style.Padding(0, 6, 0, 8))
	cell.Children(func() {
		a.overrideMark(e, property)
		cellLabel(label)
		ui.Text(live(func() string { return formatNumber(s.layoutNumber(a.fresh(e), property)) })).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Label(label + " set by layout")
		mode()
	})
}

// autoLayoutStructure is what decides which fields lay out the children.
type autoLayoutStructure struct {
	layout string
	sides  bool
}

// autoLayoutFields are how a frame or group lays out its children.
func (a *editorApp) autoLayoutFields(e *ble.Expanded) {
	s := a.cv
	structure := func() autoLayoutStructure {
		e := a.fresh(e)
		// An absent layout is horizontal on a frame, as the format defines it.
		def := "horizontal"
		if e.Node.Type == "group" {
			def = "none"
		}
		lay, _ := s.Doc.EvalStr(e.Node, "layout", s.Doc.ThemeAt(e))
		if lay == "" {
			lay = def
		}
		_, sides := e.Node.Value("padding").([]any)
		return autoLayoutStructure{layout: lay, sides: sides}
	}
	setLayout := func(value string) {
		e := a.fresh(e)
		a.cv.showError(s.editProps("Set Direction", func() { s.setProp(e, "layout", value) }))
	}
	ui.DynamicOn(live(structure), func(st autoLayoutStructure) {
		e := a.fresh(e)
		ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			a.overrideMark(e, "layout", "justifyContent", "alignItems")
			components.Text("Auto layout").Style(style.FontSize(12), style.TextColor(palette.muted))
		})
		segmented("direction", st.layout, []segment{
			{value: "none", label: "No auto layout", text: "None"},
			{value: "vertical", label: "Vertical layout", icon: lucide.ArrowDown},
			{value: "horizontal", label: "Horizontal layout", icon: lucide.ArrowRight},
		}, setLayout)
		if st.layout == "none" {
			return
		}
		ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			a.alignGrid(e, st.layout == "vertical")
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(8)).Children(func() {
				fieldRow(func() { a.gapField(e) })
				fieldRow(func() { a.paddingField(e, st.sides) })
			})
		})
		if st.sides {
			a.paddingSides(e)
		}
	})
}

// segment is one choice of a segmented row, shown as its text or its icon.
type segment struct {
	value, label, text string
	icon               func() *ui.SVG
}

// segmented is a row of choices of which current is chosen.
func segmented(key, current string, segments []segment, choose func(value string)) {
	p := palette
	ui.Row().Key(key).Style(style.Width(style.Fill), style.Padding(2), style.Gap(2), style.Radius(6), style.Background(p.raised)).Children(func() {
		for _, c := range segments {
			var b ui.Element
			if c.icon != nil {
				b = components.IconButton(c.icon(), c.label, components.IconButtonPlain)
			} else {
				b = components.Button(c.text, components.ButtonGhost).Label(c.label).Style(style.Padding(0), style.FontSize(12))
			}
			b.Style(style.Width(0), style.Grow(1), style.Height(28), style.Radius(5), style.TextColor(p.muted))
			if current == c.value {
				b.Style(style.Background(p.bg), style.TextColor(p.text))
			}
			b.OnClick(func() { choose(c.value) })
		}
	})
}

// gridSteps are the places along an axis that the alignment grid offers.
var gridSteps = []string{"start", "center", "end"}

// spreads are the values of justifyContent that share out the free space, by
// the names they are shown with; the others pack the children together.
var spreads = []struct{ value, name string }{{"", "Packed"}, {"space_between", "Between"}, {"space_around", "Around"}}

// alignment is a layer's justifyContent or alignItems.
func (a *editorApp) alignment(e *ble.Expanded, key string) string {
	if v := propStr(a.cv.Session, a.fresh(e), key); v != "" {
		return v
	}
	return gridSteps[0]
}

// alignGrid places the children at one of nine points of the frame. Children
// that are spread out along the layout keep their spread, and the grid moves
// them across it.
func (a *editorApp) alignGrid(e *ble.Expanded, vertical bool) {
	s := a.cv
	p := palette
	ui.Column().Key("align-grid").Style(style.NoShrink(true), style.Width(72), style.Height(72), style.Padding(3), style.Radius(6), style.Background(p.raised)).Children(func() {
		for row, rowName := range []string{"top", "middle", "bottom"} {
			ui.Row().Style(style.Width(style.Fill), style.Height(22)).Children(func() {
				for col, colName := range []string{"left", "center", "right"} {
					main, cross := col, row
					if vertical {
						main, cross = row, col
					}
					label := "Place children " + rowName + " " + colName
					cell := components.Button("", components.ButtonGhost).Label(label).Tooltip(label).Style(style.Width(0), style.Grow(1), style.Height(22), style.Padding(0), style.Radius(4))
					cell.Children(func() {
						ui.Box().Style(style.Radius(2), style.Dynamic(live(func() style.Attr {
							justify := a.alignment(e, "justifyContent")
							if a.alignment(e, "alignItems") != gridSteps[cross] || justify != gridSteps[main] && !strings.HasPrefix(justify, "space") {
								return style.Of(style.Width(3), style.Height(3), style.Background(p.tertiary))
							}
							if vertical {
								return style.Of(style.Width(4), style.Height(10), style.Background(p.accent))
							}
							return style.Of(style.Width(10), style.Height(4), style.Background(p.accent))
						})))
					})
					cell.OnClick(func() {
						e := a.fresh(e)
						spread := strings.HasPrefix(a.alignment(e, "justifyContent"), "space")
						a.cv.showError(s.editProps("Set alignment", func() {
							if !spread {
								s.setProp(e, "justifyContent", gridSteps[main])
							}
							s.setProp(e, "alignItems", gridSteps[cross])
						}))
					})
				}
			})
		}
	})
}

// gapField is the space between children, and whether they are packed or spread.
func (a *editorApp) gapField(e *ble.Expanded) {
	s := a.cv
	a.fieldWith(e, "gap", "Gap", "number", numberOptions{Hi: 400}, func() {
		names := make([]string, len(spreads))
		for i, spread := range spreads {
			names[i] = spread.name
		}
		current := bound(func() string {
			justify := a.alignment(e, "justifyContent")
			for _, spread := range spreads[1:] {
				if spread.value == justify {
					return spread.name
				}
			}
			return spreads[0].name
		}, func(name string) {
			value := gridSteps[0]
			for _, spread := range spreads[1:] {
				if spread.name == name {
					value = spread.value
				}
			}
			e := a.fresh(e)
			a.cv.showError(s.editProps("Set Justify", func() { s.setProp(e, "justifyContent", value) }))
		})
		cellChoice(current, names, "Spacing")
	})
}

// paddingField is the padding: one value for all sides, or the choice to set
// each side below.
func (a *editorApp) paddingField(e *ble.Expanded, sides bool) {
	s := a.cv
	mode := func() {
		current := "All"
		if sides {
			current = "Sides"
		}
		choice := ui.NewSignal(current)
		ui.Watch(choice.Get, func(v, _ string) {
			if v == current {
				return
			}
			e := a.fresh(e)
			pad := s.Doc.Padding(e.Node, s.Doc.ThemeAt(e))
			var value any = pad[0]
			if v == "Sides" {
				value = []any{pad[0], pad[1], pad[2], pad[3]}
			}
			a.cv.showError(s.editProps("Set padding", func() { s.setProp(e, "padding", value) }))
			changed()
		})
		cellChoice(choice, []string{"All", "Sides"}, "Padding sides")
	}
	if !sides {
		a.fieldWith(e, "padding", "Padding", "number", numberOptions{Hi: 400}, mode)
		return
	}
	cell := inspectorCell("padding-sides", cellHeight).Style(style.Width(0), style.Grow(1), style.Padding(0, 6, 0, 8))
	cell.Children(func() {
		a.overrideMark(e, "padding")
		cellLabel("Padding")
		ui.Spacer().Style(style.Grow(1))
		mode()
	})
}

// paddingSides edits padding one side at a time.
func (a *editorApp) paddingSides(e *ble.Expanded) {
	s := a.cv
	pad := func() [4]float64 {
		e := a.fresh(e)
		return s.Doc.Padding(e.Node, s.Doc.ThemeAt(e))
	}
	side := func(i int, label string) {
		numberCell("pad-"+label, label, func() float64 { return pad()[i] }, func(v float64) {
			next := pad()
			next[i] = v
			e := a.fresh(e)
			s.WS.Coalesce("prop:padding:" + e.Path())
			a.cv.showError(s.editProps("Set padding", func() { s.setProp(e, "padding", []any{next[0], next[1], next[2], next[3]}) }))
		}, numberOptions{Name: "Padding " + label, Hi: 400, Step: 1}, nil)
	}
	fieldRow(func() { side(0, "T"); side(1, "R") })
	fieldRow(func() { side(2, "B"); side(3, "L") })
}
