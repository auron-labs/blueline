package editor

// inspector.go: the inspector sections for a layer's place and size, and the
// shared section and field helpers.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/session"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// collapsedSections holds the titles of the inspector sections the person has
// folded; every window's inspector shares it. UI thread only.
var collapsedSections = map[string]bool{}

// inspectorSection is a titled section the person can fold.
func inspectorSection(c *ui.Context, title string, body func()) {
	sectionWith(c, title, sectionOptions{}, body)
}

// inspectorSectionSummary is inspectorSection that shows summary in the header
// while the card is folded.
func inspectorSectionSummary(c *ui.Context, title, summary string, body func()) {
	sectionWith(c, title, sectionOptions{summary: summary}, body)
}

// sectionCard draws a foldable section: its title, a summary at the right and
// a chevron, above a hairline. The summary shows while the section is folded. A
// list section shows it always and keeps its rows close to the edges.
func sectionCard(c *ui.Context, title, summary string, list bool, body func()) {
	sectionWith(c, title, sectionOptions{summary: summary, list: list}, body)
}

// sectionOptions shape a section's header.
type sectionOptions struct {
	summary string // at the right while folded, or always for a list
	list    bool
	count   string // beside the title
	hint    string // muted text at the right
	action  func() // buttons at the right, in place of the chevron
}

func sectionWith(c *ui.Context, title string, o sectionOptions, body func()) {
	p := appPalette(c)
	open := !collapsedSections[title]
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	ui.Column(c.Key("section-"+title)).FillWidth().Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
		ui.Row(c).FillWidth().Height(40).Gap(8).AlignItems(ui.Center).Children(func() {
			head := components.Button(c, "", components.ButtonGhost).Label(title).Tooltip(title).Grow(1).MinWidth(0).Height(40).Padding(0).Radius(6)
			head.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					components.Text(c, title).FontSize(13).FontWeight(500).MinWidth(0).SingleLine()
					if o.count != "" {
						components.Text(c, o.count).FontSize(12).TextColor(p.tertiary).SingleLine()
					}
					ui.Spacer(c).Grow(1)
					if o.hint != "" {
						components.Text(c, o.hint).FontSize(12).TextColor(p.muted).SingleLine()
					}
					if o.summary != "" && (o.list || !open) {
						components.Text(c, o.summary).FontSize(12).TextColor(p.tertiary).SingleLine()
					}
					if o.action == nil {
						components.Icon(c, chevron).Size(14, 14).TextColor(p.tertiary)
					}
				})
			})
			if head.Clicked() {
				collapsedSections[title] = open
			}
			if o.action != nil {
				o.action()
			}
		})
		if open {
			gap := float32(12)
			if o.list {
				gap = 8
			}
			ui.Column(c).FillWidth().Padding(0, 0, 16).Gap(gap).Children(body)
		}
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

// sizingModes lets the width and height be fixed, hug their content or, for a
// layer placed by auto layout, fill the space available.
func (a *editorApp) sizingModes(c *ui.Context, e *ble.Expanded, flow bool) {
	options := []string{sizeFixed}
	if e.Node.Type == "frame" || e.Node.Type == "group" || e.Node.Type == "text" {
		options = append(options, sizeHug)
	}
	if flow {
		options = append(options, sizeFill)
	}
	if len(options) == 1 {
		return
	}
	fieldRow(c, func() {
		a.sizingMode(c, e, "width", "W", options)
		a.sizingMode(c, e, "height", "H", options)
	})
}

func (a *editorApp) sizingMode(c *ui.Context, e *ble.Expanded, property, label string, options []string) {
	s := a.cv
	mode := sizingMode(e.Node, property)
	ui.Select(c.Key("size-mode-"+property), &mode, options).Width(0).Grow(1).MinWidth(0).Height(cellHeight).Background(appPalette(c).raised).Border(1, appPalette(c).raised).Label(label + " sizing").OnChange(func() {
		box := s.layout().Boxes[e]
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
		a.showError(s.editProps("Set "+label+" sizing", e, func() { s.setProp(e, property, value) }))
	})
}

func (a *editorApp) appearanceSection(c *ui.Context, e *ble.Expanded) {
	inspectorSectionSummary(c, "Appearance", percentSummary(e.Node), func() {
		fieldRow(c, func() { a.inspectorField(c, e, "opacity", "Opacity", "percent", 0, 100) })
	})
}

// strokeAlignments are the stroke positions as the format names them and as
// they are shown.
var (
	strokeAlignments = []string{"inner", "center", "outer"}
	strokePositions  = []string{"Inside", "Center", "Outside"}
)

// strokeSection is the stroke's colour, width and position, below the fills.
func (a *editorApp) strokeSection(c *ui.Context, e *ble.Expanded) {
	s := a.cv
	n := e.Node
	components.Text(c, "Stroke").FontSize(12).TextColor(appPalette(c).muted)
	a.colorField(c, e, "stroke", "Color")
	if !n.Has("stroke") {
		return
	}
	alignment := "center"
	if v := propStr(s.Session, e, "strokeAlignment"); slices.Contains(strokeAlignments, v) {
		alignment = v
	}
	position := strokePositions[slices.Index(strokeAlignments, alignment)]
	fieldRow(c, func() {
		a.numField(c, e, "strokeWidth", "Width", 0, 200)
		ui.Row(c).Width(0).Grow(1).MinWidth(0).Children(func() {
			ui.Select(c.Key("stroke-position"), &position, strokePositions).FillWidth().MinWidth(0).Height(cellHeight).Background(appPalette(c).raised).Border(1, appPalette(c).raised).Label("Stroke position").OnChange(func() {
				value := strokeAlignments[slices.Index(strokePositions, position)]
				a.showError(s.editProps("Set stroke position", e, func() { s.setProp(e, "strokeAlignment", value) }))
			})
		})
	})
	if session.PathEditable(e) {
		components.Button(c, "Outline stroke", components.ButtonSecondary).FillWidth().OnClick(s.OutlineSelection)
	}
}

func (a *editorApp) selectField(c *ui.Context, e *ble.Expanded, key, label, def string, options []string) {
	s := a.cv
	cur := propStr(s.Session, e, key)
	if cur == "" {
		cur = def
	}
	ui.Row(c.Key("select-" + key)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Text(c, label).FontSize(12).TextColor(appPalette(c).muted).Grow(1)
		ui.Select(c.Key("value"), &cur, options).Width(150).Height(cellHeight).Background(appPalette(c).bg).Label(label).OnChange(func() {
			a.showError(s.editProps("Set "+label, e, func() { s.setProp(e, key, cur) }))
		})
	})
}

// alignmentSection is the row of align and distribute buttons for the layers
// that can move.
func (a *editorApp) alignmentSection(c *ui.Context) {
	s := a.cv
	movable, _, ok := s.alignTarget()
	if !ok {
		return
	}
	ui.Row(c).FillWidth().Gap(2).Children(func() {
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
			components.IconButton(c, b.icon(), b.label, components.IconButtonCompact).OnClick(func() { s.alignSelection(b.kind) })
		}
		if len(movable) >= 3 {
			components.IconButton(c, lucide.AlignHorizontalSpaceBetween(), "Distribute horizontal spacing", components.IconButtonCompact).OnClick(func() { s.distributeSelection(true) })
			components.IconButton(c, lucide.AlignVerticalSpaceBetween(), "Distribute vertical spacing", components.IconButtonCompact).OnClick(func() { s.distributeSelection(false) })
		}
	})
}

// combineSection offers the boolean operations when every selected layer is
// a shape.
func (a *editorApp) combineSection(c *ui.Context, sel []*ble.Expanded) {
	if !slices.ContainsFunc(sel, func(e *ble.Expanded) bool { return !session.PathEditable(e) }) {
		inspectorSection(c, "Combine shapes", func() {
			ui.Row(c).FillWidth().Gap(4).Children(func() {
				for _, op := range []string{"union", "subtract", "intersect", "exclude"} {
					components.Button(c, session.BooleanLabels[op], components.ButtonSecondary).Grow(1).MinWidth(0).Padding(0, 4).OnClick(func() { a.cv.CombineSelection(op) })
				}
			})
		})
	}
}

// multiEditState holds what is being typed into the multi-selection fields.
// They apply every keystroke that parses and otherwise show the document, so
// partial input such as "12." or "-" must outlive the rebuild it causes.
type multiEditState struct {
	selection string
	inputs    map[string]*ui.Handle
	drafts    map[string]string
}

// multiInspector edits the properties the selected layers share. A field shows
// the common value, or stays blank when the layers differ.
func (a *editorApp) multiInspector(c *ui.Context, sel []*ble.Expanded) {
	s := a.cv
	paths := make([]string, len(sel))
	for i, e := range sel {
		paths[i] = e.Path()
	}
	if selection := strings.Join(paths, "|"); a.multiEdit.selection != selection || a.multiEdit.inputs == nil {
		a.multiEdit = multiEditState{selection: selection, inputs: map[string]*ui.Handle{}, drafts: map[string]string{}}
	}
	a.alignmentSection(c)
	a.combineSection(c, sel)
	free, solid := true, true
	for _, e := range sel {
		fills := ble.FillList(e.Node.Value("fill"))
		free = free && !s.inFlow(e)
		solid = solid && hasFillList(e) && len(fills) <= 1 && (len(fills) == 0 || ble.PaintType(fills[0]) == ble.PaintColorType)
	}
	a.frameThemeSection(c, sel)
	inspectorSection(c, "Layout", func() {
		if free {
			fieldRow(c, func() {
				a.multiField(c, sel, "x", "X", "number", -1e6, 1e6)
				a.multiField(c, sel, "y", "Y", "number", -1e6, 1e6)
			})
		}
		fieldRow(c, func() {
			a.multiField(c, sel, "width", "W", "number", 0, 1e6)
			a.multiField(c, sel, "height", "H", "number", 0, 1e6)
		})
		fieldRow(c, func() {
			a.multiField(c, sel, "rotation", "Rotate", "number", -360, 360)
			a.multiField(c, sel, "cornerRadius", "Radius", "number", 0, 1e6)
		})
	})
	inspectorSection(c, "Appearance", func() {
		fieldRow(c, func() { a.multiField(c, sel, "opacity", "Opacity", "percent", 0, 100) })
	})
	if solid {
		inspectorSection(c, "Fill", func() { fieldRow(c, func() { a.multiField(c, sel, "fill", "Color", "color", 0, 0) }) })
	}
	inspectorSection(c, "Stroke", func() {
		fieldRow(c, func() { a.multiField(c, sel, "stroke", "Color", "color", 0, 0) })
		fieldRow(c, func() { a.multiField(c, sel, "strokeWidth", "Width", "number", 0, 200) })
	})
	a.selectionColorsSection(c, sel)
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
// token in any of them is left alone.
func (a *editorApp) multiField(c *ui.Context, sel []*ble.Expanded, property, label, kind string, lo, hi float64) {
	s := a.cv
	text, common, bound := s.multiValue(sel, property, kind)
	edit := &a.multiEdit
	commit := func(v any) {
		s.WS.Coalesce("multi:" + property + ":" + edit.selection)
		a.showError(s.WS.EditSimple("Set "+label, func(_ *ble.Document) {
			for _, e := range sel {
				s.setBindingValue(e, property, v)
			}
		}))
	}
	cell := inspectorCell(c, "multi-"+property+"-"+edit.selection, cellHeight).Width(0).Grow(1)
	focused := false
	cell.Children(func() {
		cellLabel(c, label)
		if bound {
			components.Text(c, "Bound to tokens").Grow(1).SingleLine().TextAlign(ui.End).TextColor(appPalette(c).muted)
			return
		}
		placeholder := ""
		if !common {
			text, placeholder = "", "Mixed"
		}
		input := edit.inputs[property]
		if input == nil {
			input = &ui.Handle{}
			edit.inputs[property] = input
		}
		draft, drafting := edit.drafts[property]
		if drafting && input.Focused(c) {
			text = draft
		} else if drafting {
			delete(edit.drafts, property)
			drafting = false
		}
		if col, ok := render.ParseColor(text); kind == "color" && ok && !drafting {
			ui.ColorWell(c.Key("well"), &col).Label(label + " colour").Width(18).Height(18).OnChange(func() { commit(colorHex(col)) })
			return
		}
		field := ui.TextInputBase(c.Key("value"), &text).Bind(input).Grow(1).MinWidth(0).Label(label).Placeholder(placeholder)
		if kind != "color" {
			field.TextAlign(ui.End)
		}
		field.OnChange(func() {
			edit.drafts[property] = text
			if kind == "color" {
				if col, ok := render.ParseColor(strings.TrimSpace(text)); ok {
					commit(colorHex(col))
				}
				return
			}
			n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
			if err != nil {
				return
			}
			n = math.Min(math.Max(n, lo), hi)
			if kind == "percent" {
				n /= 100
			}
			commit(n)
		})
		focused = input.Focused(c)
		if kind == "percent" {
			components.Text(c, "%").FontSize(12).SingleLine()
		}
	})
	focusBorder(c, cell, focused)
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
