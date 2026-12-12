package editor

// inspector.go: the shared inspector sections, sizing and stroke controls and
// the properties of several layers at once.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// collapsedSections holds the titles of the inspector sections that are
// folded; every window's inspector shares it. UI thread only.
var collapsedSections = map[string]bool{"Selection colours": true}

// inspectorSection is a titled section the person can fold.
func inspectorSection(title string, body func()) {
	sectionWith(title, sectionOptions{}, body)
}

// propertySection is a section of the selection's properties: foldable, with a
// chevron only while folded.
func propertySection(title string, body func()) {
	sectionWith(title, sectionOptions{quiet: true}, body)
}

// sectionCard draws a foldable section: its title, a summary at the right and
// a chevron, above a hairline. The summary shows while the section is folded. A
// list section shows it always and keeps its rows close to the edges.
func sectionCard(title, summary string, list bool, body func()) {
	sectionWith(title, sectionOptions{summary: summary, list: list}, body)
}

// sectionOptions shape a section's header.
type sectionOptions struct {
	summary string // at the right while folded, or always for a list
	list    bool
	quiet   bool        // the chevron shows only while folded
	empty   func() bool // leaves the header alone, with no body
	action  func()      // buttons at the right, in place of the chevron
}

func sectionWith(title string, o sectionOptions, body func()) {
	p := appPalette()
	open := live(func() bool { return !collapsedSections[title] })
	shown := live(func() bool { return !collapsedSections[title] && (o.empty == nil || !o.empty()) })
	ui.Column().Key("section-"+title).Style(style.Width(style.Fill), style.BorderWidth(1), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(40), style.Gap(8), style.Align(style.Center)).Children(func() {
			head := components.Button("", components.ButtonGhost).Label(title).Tooltip(title).Style(style.Grow(1), style.MinWidth(0), style.Height(40), style.Padding(0), style.Radius(6))
			head.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Text(title).Style(style.FontSize(13), style.FontWeight(500), style.MinWidth(0), style.SingleLine(true), style.TextColor(func() style.Color {
						if shown() {
							return p.text
						}
						return p.muted
					}))
					ui.Spacer().Style(style.Grow(1))
					if o.summary != "" {
						ui.Show(func() bool { return o.list || !open() }, func() {
							components.Text(o.summary).Style(style.FontSize(12), style.TextColor(p.tertiary), style.SingleLine(true))
						})
					}
					if o.action == nil {
						ui.DynamicOn(open, func(open bool) {
							chevron := lucide.ChevronRight()
							if open {
								if o.quiet {
									return
								}
								chevron = lucide.ChevronDown()
							}
							components.Icon(chevron).Style(style.Width(14), style.Height(14), style.TextColor(p.tertiary))
						})
					}
				})
			})
			head.OnClick(func() { collapsedSections[title] = open() })
			if o.action != nil {
				o.action()
			}
		})
		ui.Show(shown, func() {
			gap := float32(12)
			if o.list {
				gap = 8
			}
			ui.Column().Style(style.Width(style.Fill), style.Gap(gap), style.Padding(0, 0, 16)).Children(body)
		})
	})
}

// computedNumber is the value to show for a numeric field the document leaves
// to layout or to a default: a hugging frame's real size, say, not 0.
func (s *canvas) computedNumber(e *ble.Expanded, property string, value any) (float64, bool) {
	if _, ok := ble.Number(value); ok {
		return 0, false
	}
	box, ok := s.layout().Boxes[e]
	if !ok {
		return 0, false
	}
	var parent ble.Rect
	if e.Parent != nil {
		parent = s.layout().Boxes[e.Parent]
	}
	switch property {
	case "width":
		return box.W, true
	case "height":
		return box.H, true
	case "x":
		return box.X - parent.X, true
	case "y":
		return box.Y - parent.Y, true
	case "opacity":
		return 1, true
	case "cornerRadius":
		if list, ok := value.([]any); ok && len(list) > 0 {
			return ble.Number(list[0])
		}
	}
	return 0, false
}

const (
	sizeFixed = "Fixed"
	sizeHug   = "Hug"
	sizeFill  = "Fill"
)

func sizingMode(n *ble.Node, property string) string {
	raw, ok := n.Get(property)
	if !ok {
		if n.Type == "frame" {
			return sizeHug
		}
		return sizeFixed
	}
	if str, isText := raw.(string); isText {
		if _, bound := ble.VarName(raw); !bound {
			if strings.HasPrefix(str, "fit") {
				return sizeHug
			}
			if strings.HasPrefix(str, "fill") {
				return sizeFill
			}
		}
	}
	return sizeFixed
}

// sizingOptions are the ways a layer's width or height can be set: fixed,
// hugging its content or, for a layer placed by auto layout, filling the space
// available.
func sizingOptions(n *ble.Node, property string, flow bool) []string {
	options := []string{sizeFixed}
	if n.Type == "frame" || n.Type == "group" || n.Type == "text" {
		options = append(options, sizeHug)
	}
	if flow || sizingMode(n, property) == sizeFill {
		options = append(options, sizeFill)
	}
	return options
}

// sizingSelect is the choice of sizing inside a width or height cell.
func (a *editorApp) sizingSelect(e *ble.Expanded, property, label string, options []string) {
	s := a.cv
	cur := a.current(e)
	mode := bound(func() string {
		if ce := cur(); ce != nil {
			return sizingMode(ce.Node, property)
		}
		return sizeFixed
	}, func(mode string) {
		ce := cur()
		if ce == nil {
			return
		}
		box := s.layout().Boxes[ce]
		var value any = box.W
		if property == "height" {
			value = box.H
		}
		switch mode {
		case sizeHug:
			value = "fit_content"
		case sizeFill:
			value = "fill_container"
		}
		a.showError(s.editProps("Set "+label+" sizing", ce, func() { s.setProp(ce, property, value) }))
	})
	cellChoice(mode, options, label+" sizing").Key("size-mode-" + property)
}

// strokeAlignments are the stroke positions as the format names them and as
// they are shown.
var (
	strokeAlignments = []string{"inner", "center", "outer"}
	strokePositions  = []string{"Inside", "Center", "Outside"}
)

// strokeGeometry is the width and position of the stroke, below its colour.
func (a *editorApp) strokeGeometry(e *ble.Expanded) {
	s := a.cv
	cur := a.current(e)
	position := bound(func() string {
		alignment := "center"
		if ce := cur(); ce != nil {
			if v := propStr(s.Session, ce, "strokeAlignment"); slices.Contains(strokeAlignments, v) {
				alignment = v
			}
		}
		return strokePositions[slices.Index(strokeAlignments, alignment)]
	}, func(position string) {
		if ce := cur(); ce != nil {
			value := strokeAlignments[slices.Index(strokePositions, position)]
			a.showError(s.editProps("Set stroke position", ce, func() { s.setProp(ce, "strokeAlignment", value) }))
		}
	})
	fieldRow(func() {
		a.numField(e, "strokeWidth", "Width", 0, 200)
		ui.Row().Style(style.Width(0), style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Select(position, strokePositions).Key("stroke-position").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(cellHeight), style.Background(appPalette().raised), style.BorderWidth(1), style.BorderColor(appPalette().raised)).Label("Stroke position")
		})
	})
	if session.PathEditable(e) {
		components.Button("Outline stroke", components.ButtonSecondary).Style(style.Width(style.Fill)).OnClick(s.OutlineSelection)
	}
}

func (a *editorApp) selectField(e *ble.Expanded, key, label, def string, options []string) {
	s := a.cv
	now := a.current(e)
	value := bound(func() string {
		if ce := now(); ce != nil {
			if v := propStr(s.Session, ce, key); v != "" {
				return v
			}
		}
		return def
	}, func(v string) {
		if ce := now(); ce != nil {
			a.showError(s.editProps("Set "+label, ce, func() { s.setProp(ce, key, v) }))
		}
	})
	ui.Row().Key("select-"+key).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		components.Text(label).Style(style.FontSize(12), style.TextColor(appPalette().muted), style.Grow(1))
		ui.Select(value, options).Key("value").Style(style.Width(150), style.Height(cellHeight), style.Background(appPalette().bg)).Label(label)
	})
}

// alignmentSection is the row of align and distribute buttons for the layers
// that can move.
func (a *editorApp) alignmentSection() {
	s := a.cv
	movable, _, ok := s.alignTarget()
	if !ok {
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		for _, b := range []struct {
			icon  func() *ui.SVG
			label string
			kind  string
		}{
			{lucide.AlignHorizontalJustifyStart, "Align left", "left"},
			{lucide.AlignHorizontalJustifyCenter, "Align horizontal centres", "hcenter"},
			{lucide.AlignHorizontalJustifyEnd, "Align right", "right"},
			{lucide.AlignVerticalJustifyStart, "Align top", "top"},
			{lucide.AlignVerticalJustifyCenter, "Align vertical centres", "vcenter"},
			{lucide.AlignVerticalJustifyEnd, "Align bottom", "bottom"},
		} {
			components.IconButton(b.icon(), b.label, components.IconButtonCompact).OnClick(func() { s.alignSelection(b.kind) })
		}
		if len(movable) >= 3 {
			components.IconButton(lucide.AlignHorizontalSpaceBetween(), "Distribute horizontal spacing", components.IconButtonCompact).OnClick(func() { s.distributeSelection(true) })
			components.IconButton(lucide.AlignVerticalSpaceBetween(), "Distribute vertical spacing", components.IconButtonCompact).OnClick(func() { s.distributeSelection(false) })
		}
	})
}

// combineSection offers the boolean operations when every selected layer is
// a shape.
func (a *editorApp) combineSection(sel []*ble.Expanded) {
	if !slices.ContainsFunc(sel, func(e *ble.Expanded) bool { return !session.PathEditable(e) }) {
		propertySection("Combine shapes", func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				for _, op := range []string{"union", "subtract", "intersect", "exclude"} {
					components.Button(session.BooleanLabels[op], components.ButtonSecondary).Style(style.Grow(1), style.MinWidth(0), style.Padding(0, 4)).OnClick(func() { a.cv.CombineSelection(op) })
				}
			})
		})
	}
}

// multiEditState identifies the selection the multi-selection fields edit.
type multiEditState struct {
	selection string
}

// multiHeader counts the selected layers and offers what to do with them.
func (a *editorApp) multiHeader(count int) {
	p := appPalette()
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(0, 0, 8), style.BorderWidth(1), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border)).Children(func() {
		components.Text(fmt.Sprintf("%d layers selected", count)).Style(style.FontSize(14), style.FontWeight(500), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		components.IconButton(lucide.Ellipsis(), "Layer actions", components.IconButtonCompact).Style(style.TextColor(p.muted)).PopoverMenuButton(a.layerActions)
	})
}

// multiInspector edits the properties the selected layers share. A field shows
// the common value, or stays blank when the layers differ.
func (a *editorApp) multiInspector(sel []*ble.Expanded) {
	s := a.cv
	paths := make([]string, len(sel))
	for i, e := range sel {
		paths[i] = e.Path()
	}
	a.multiEdit = multiEditState{selection: strings.Join(paths, "|")}
	free, solid := true, true
	for _, e := range sel {
		fills := ble.FillList(e.Node.Value("fill"))
		free = free && !s.inFlow(e)
		solid = solid && hasFillList(e) && len(fills) <= 1 && (len(fills) == 0 || ble.PaintType(fills[0]) == ble.PaintColorType)
	}
	a.multiHeader(len(sel))
	propertySection("Layout", func() {
		a.alignmentSection()
		if free {
			fieldRow(func() {
				a.multiField(sel, "x", "X", "number", -1e6, 1e6)
				a.multiField(sel, "y", "Y", "number", -1e6, 1e6)
			})
		}
		fieldRow(func() {
			a.multiField(sel, "width", "W", "number", 0, 1e6)
			a.multiField(sel, "height", "H", "number", 0, 1e6)
		})
		fieldRow(func() { a.multiField(sel, "rotation", "Rotate", "number", -360, 360) })
	})
	a.combineSection(sel)
	propertySection("Appearance", func() {
		fieldRow(func() {
			a.multiField(sel, "opacity", "Opacity", "percent", 0, 100)
			a.multiField(sel, "cornerRadius", "Radius", "number", 0, 1e6)
		})
		a.frameThemeSection(sel)
	})
	if solid {
		propertySection("Fill", func() { fieldRow(func() { a.multiField(sel, "fill", "Color", "color", 0, 0) }) })
	}
	propertySection("Stroke", func() {
		fieldRow(func() { a.multiField(sel, "stroke", "Color", "color", 0, 0) })
		fieldRow(func() { a.multiField(sel, "strokeWidth", "Width", "number", 0, 200) })
	})
	a.selectionColorsSection(sel)
}

// multiText is the text a field shows for one layer; layers agree when their
// texts do.
func (s *canvas) multiText(e *ble.Expanded, property, kind string) string {
	raw := bindingValue(e, property)
	if kind == "color" {
		if col, ok := render.EvalColor(s.Doc, raw, s.Doc.ThemeAt(e)); ok {
			return colorHex(col)
		}
		return ""
	}
	value, _ := s.Doc.Eval(raw, s.Doc.ThemeAt(e))
	if v, ok := s.computedNumber(e, property, value); ok {
		value = v
	}
	n, ok := ble.Number(value)
	if str, isText := value.(string); !ok && isText {
		n, _ = strconv.ParseFloat(str, 64)
	}
	if kind == "percent" {
		n *= 100
	}
	return strconv.FormatFloat(math.Round(n*100)/100, 'f', -1, 64)
}

// multiValue is the first layer's text, whether every layer shows the same
// one, and whether any layer binds the property to a token.
func (s *canvas) multiValue(sel []*ble.Expanded, property, kind string) (text string, common, bound bool) {
	text, common = s.multiText(sel[0], property, kind), true
	for _, e := range sel {
		_, isBound := ble.VarName(bindingValue(e, property))
		bound = bound || isBound
		common = common && s.multiText(e, property, kind) == text
	}
	return text, common, bound
}

// multiField edits one property of every selected layer. A property bound to a
// token in any of them is left alone. What is typed stays until the field loses
// the focus, so partial input such as "12." or "-" is not replaced by the
// value the layers show.
func (a *editorApp) multiField(sel []*ble.Expanded, property, label, kind string, lo, hi float64) {
	s := a.cv
	paths := make([]string, len(sel))
	for i, e := range sel {
		paths[i] = e.Path()
	}
	now := func() []*ble.Expanded {
		layers := make([]*ble.Expanded, 0, len(paths))
		for _, path := range paths {
			if e := s.FindPath(path); e != nil {
				layers = append(layers, e)
			}
		}
		return layers
	}
	value := func() (text string, common, bound bool) {
		layers := now()
		if len(layers) == 0 {
			return "", false, false
		}
		return s.multiValue(layers, property, kind)
	}
	display := func() string {
		if text, common, _ := value(); common {
			return text
		}
		return ""
	}
	commit := func(v any) {
		s.WS.Coalesce("multi:" + property + ":" + a.multiEdit.selection)
		a.showError(s.WS.EditSimple("Set "+label, func(_ *ble.Document) {
			for _, e := range now() {
				s.setBindingValue(e, property, v)
			}
		}))
	}
	drafting := false
	mode := func() string {
		if _, _, isBound := value(); isBound {
			return "bound"
		}
		if _, ok := render.ParseColor(display()); kind == "color" && ok && !drafting {
			return "well"
		}
		return "text"
	}
	cell := inspectorCell("multi-"+property+"-"+a.multiEdit.selection, cellHeight).Style(style.Width(0), style.Grow(1))
	cell.Children(func() {
		cellLabel(label)
		ui.DynamicOn(live(mode), func(m string) {
			switch m {
			case "bound":
				components.Text("Bound to tokens").Style(style.Grow(1), style.SingleLine(true), style.TextAlign(style.End), style.TextColor(appPalette().muted))
			case "well":
				col := bound(func() style.Color { c, _ := render.ParseColor(display()); return c }, func(c style.Color) { commit(colorHex(c)) })
				ui.ColorWell(col).Key("well").Label(label+" colour").Style(style.Width(18), style.Height(18), style.Padding(0), style.Overflow(style.Clip), style.AlignSelf(style.Center))
			default:
				text := ui.NewSignal(display())
				ui.Watch(live(display), func(v, _ string) {
					if !drafting {
						text.Set(v)
					}
				})
				placeholder := live(func() string {
					if _, common, _ := value(); !common {
						return "Mixed"
					}
					return ""
				})
				field := ui.TextInputBase(text).Placeholder(placeholder).Key("value").OnChange(func() {
					drafting = true
					typed := strings.TrimSpace(text.Get())
					if kind == "color" {
						if col, ok := render.ParseColor(typed); ok {
							commit(colorHex(col))
						}
						return
					}
					n, err := strconv.ParseFloat(typed, 64)
					if err != nil {
						return
					}
					n = math.Min(math.Max(n, lo), hi)
					if kind == "percent" {
						n /= 100
					}
					commit(n)
				}).Style(style.Grow(1), style.MinWidth(0)).Label(label)
				if kind != "color" {
					field.Style(style.TextAlign(style.End))
				}
				field.OnFocus(func(in bool) {
					if !in {
						drafting = false
						text.Set(display())
						changed()
					}
				})
				if kind == "percent" {
					components.Text("%").Style(style.FontSize(12), style.SingleLine(true))
				}
			}
		})
	})
}

// percentSummary is a layer's opacity as a percentage; a bound opacity has none.
func percentSummary(n *ble.Node) string {
	opacity, ok := 1.0, true
	if n.Has("opacity") {
		opacity, ok = ble.Number(n.Value("opacity"))
	}
	if !ok {
		return ""
	}
	return strconv.FormatFloat(math.Round(opacity*100), 'f', -1, 64) + "%"
}
