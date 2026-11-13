package editor

// inspector.go: the inspector sections for a layer's place and size, and the
// shared section and field helpers.

import (
	"maquette/internal/mqt"
	"maquette/internal/render"
	"maquette/internal/session"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// collapsedSections holds the titles of the inspector sections the person has
// folded; every window's inspector shares it. UI thread only.
var collapsedSections = map[string]bool{}

var sectionIcons = map[string]func() *ui.SVG{
	"Alignment": lucide.AlignHorizontalJustifyCenter, "Layout": lucide.LayoutGrid, "Appearance": lucide.Eye, "Fill": lucide.Paintbrush,
	"Project designs": lucide.Files, "Design systems": lucide.Library,
	"Stroke": lucide.Square, "Effects": lucide.Sparkles, "Selection colors": lucide.Palette,
	"Typography": lucide.Type, "Combine shapes": lucide.Combine, "Export": lucide.Download,
}

// inspectorSection is a titled card the person can fold.
func inspectorSection(c *ui.Context, title string, body func()) {
	sectionCard(c, title, "", false, body)
}

// inspectorSectionSummary is inspectorSection that shows summary in the header
// while the card is folded.
func inspectorSectionSummary(c *ui.Context, title, summary string, body func()) {
	sectionCard(c, title, summary, false, body)
}

// sectionCard draws a foldable card: its icon, title, a summary at the right
// and a chevron. The summary shows while the card is folded. A list card shows
// it always and keeps its rows close to the edges.
func sectionCard(c *ui.Context, title, summary string, list bool, body func()) {
	p := appPalette(c)
	open := !collapsedSections[title]
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	icon := lucide.SlidersHorizontal
	if known := sectionIcons[title]; known != nil {
		icon = known
	}
	ui.Column(c.Key("section-"+title)).FillWidth().Radius(10).Border(1, p.border).Background(p.raised).Clip().Children(func() {
		head := components.Button(c, "", components.ButtonGhost).Label(title).Tooltip(title).FillWidth().Height(44).Padding(0, 16).Radius(0).Background(p.raised)
		head.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, icon()).Size(16, 16).TextColor(p.muted)
				components.Text(c, title).FontSize(14).Bold().Grow(1).MinWidth(0).SingleLine()
				if summary != "" && (list || !open) {
					components.Text(c, summary).FontSize(12).TextColor(p.muted).SingleLine()
				}
				components.Icon(c, chevron).Size(16, 16).TextColor(p.muted)
			})
		})
		if head.Clicked() {
			collapsedSections[title] = open
		}
		if open {
			inset, gap := float32(16), float32(12)
			if list {
				inset, gap = 8, 8
			}
			ui.Column(c).FillWidth().Padding(4, inset, inset).Gap(gap).Children(body)
		}
	})
}

// selectionHeader names the layer and links its nearest ancestors, so a layer
// selected deep inside a screen can be walked back up.
func (a *editorApp) selectionHeader(c *ui.Context, e *mqt.Expanded) {
	s := a.cv
	p := appPalette(c)
	var trail []*mqt.Expanded
	for cur := e.Parent; cur != nil && len(trail) < 2; cur = cur.Parent {
		trail = append(trail, cur)
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Icon(c, layerIcon(e.Node)).Size(16, 16).TextColor(p.accent)
		components.Text(c, e.Node.Label()).Bold().MinWidth(0).SingleLine()
		components.Text(c, strings.ToUpper(e.Node.Type[:1])+e.Node.Type[1:]).FontSize(12).TextColor(p.muted).SingleLine()
	})
	ui.Row(c).FillWidth().Gap(2).AlignItems(ui.Center).Children(func() {
		for i := len(trail) - 1; i >= 0; i-- {
			parent := trail[i]
			components.Button(c.Key("trail-"+parent.Path()), parent.Node.Label(), components.ButtonGhost).
				Label("Select parent "+parent.Node.Label()).FontSize(11).Height(22).Padding(0, 4).MinWidth(0).Grow(1).Justify(ui.Start).TextAlign(ui.Start).TextColor(p.muted).
				Tooltip(parent.Path()).
				OnClick(func() { s.Sel = []string{parent.Path()}; s.reveal = parent.Path() })
			if i > 0 {
				components.Icon(c, lucide.ChevronRight()).Size(11, 11).TextColor(p.muted)
			}
		}
		if e.Node.Reusable() {
			components.Text(c, "◇ Component").FontSize(11).TextColor(p.muted).SingleLine()
		} else if s.canCreateComponent(e) {
			components.Button(c, "Create component", components.ButtonSecondary).FontSize(11).Height(22).Padding(0, 6).OnClick(s.createComponent)
		}
	})
	a.strField(c, e, "name", "Name")
}

// computedNumber is the value to show for a numeric field the document leaves
// to layout or to a default: a hugging frame's real size, say, not 0.
func (s *canvas) computedNumber(e *mqt.Expanded, property string, value any) (float64, bool) {
	if _, ok := mqt.Number(value); ok {
		return 0, false
	}
	box, ok := s.layout().Boxes[e]
	if !ok {
		return 0, false
	}
	var parent mqt.Rect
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
			return mqt.Number(list[0])
		}
	}
	return 0, false
}

const (
	sizeFixed = "Fixed"
	sizeHug   = "Hug"
	sizeFill  = "Fill"
)

func sizingMode(n *mqt.Node, property string) string {
	raw, ok := n.Props[property]
	if !ok {
		if n.Type == "frame" {
			return sizeHug
		}
		return sizeFixed
	}
	if str, isText := raw.(string); isText {
		if _, bound := mqt.VarName(raw); !bound {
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

// layoutSection is the Layout card: the layer's place, size, rotation and
// radius, how its sizes follow layout, and for a frame or group how it lays out
// its children.
func (a *editorApp) layoutSection(c *ui.Context, e *mqt.Expanded) {
	s := a.cv
	a.alignmentSection(c)
	flow := s.inFlow(e)
	inLayout := e.Parent != nil && e.Parent.Node.Type == "frame" && (flow || e.Node.Str("layoutPosition") == "absolute")
	inspectorSection(c, "Layout", func() {
		if !flow {
			fieldRow(c, func() {
				a.numField(c, e, "x", "X", -1e6, 1e6)
				a.numField(c, e, "y", "Y", -1e6, 1e6)
			})
		}
		fieldRow(c, func() {
			a.numField(c, e, "width", "W", 0, 1e6)
			a.numField(c, e, "height", "H", 0, 1e6)
		})
		fieldRow(c, func() {
			a.numField(c, e, "rotation", "Rotate", -360, 360)
			a.numField(c, e, "cornerRadius", "Radius", 0, 500)
		})
		a.sizingModes(c, e, flow)
		if inLayout {
			absolute := !flow
			ui.Checkbox(c, &absolute, "Absolute position").OnChange(func() {
				box := s.layout().Boxes[e]
				s.WS.EditSimple("Set absolute position", func(d *mqt.Document) {
					if absolute {
						s.setProp(e, "layoutPosition", "absolute")
						s.setPosition(e, box.X, box.Y)
					} else {
						s.setProp(e, "layoutPosition", nil)
					}
				})
			})
		}
		if e.Node.Type == "frame" || e.Node.Type == "group" {
			a.childLayout(c, e)
		}
	})
}

// sizingModes lets the width and height be fixed, hug their content or, for a
// layer placed by auto layout, fill the space available.
func (a *editorApp) sizingModes(c *ui.Context, e *mqt.Expanded, flow bool) {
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

func (a *editorApp) sizingMode(c *ui.Context, e *mqt.Expanded, property, label string, options []string) {
	s := a.cv
	mode := sizingMode(e.Node, property)
	ui.Select(c.Key("size-mode-"+property), &mode, options).Width(0).Grow(1).MinWidth(0).Height(cellHeight).Background(appPalette(c).bg).Label(label + " sizing").OnChange(func() {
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
		s.WS.EditSimple("Set "+label+" sizing", func(d *mqt.Document) { s.setProp(e, property, value) })
	})
}

// childLayout edits how a frame or group lays out its children.
func (a *editorApp) childLayout(c *ui.Context, e *mqt.Expanded) {
	s := a.cv
	// An absent layout is horizontal on a frame, as the format defines it.
	def := "horizontal"
	if e.Node.Type == "group" {
		def = "none"
	}
	a.selectField(c, e, "layout", "Direction", def, []string{"none", "horizontal", "vertical"})
	lay, _ := s.Doc.EvalStr(e.Node, "layout", s.Doc.ThemeAt(e))
	if lay == "" {
		lay = def
	}
	if lay == "none" {
		return
	}
	a.selectField(c, e, "justifyContent", "Justify", "start", []string{"start", "center", "end", "space_between", "space_around"})
	a.selectField(c, e, "alignItems", "Align", "start", []string{"start", "center", "end"})
	fieldRow(c, func() { a.numField(c, e, "gap", "Gap", 0, 400) })
	a.paddingField(c, e)
}

func (a *editorApp) appearanceSection(c *ui.Context, e *mqt.Expanded) {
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

func (a *editorApp) strokeSection(c *ui.Context, e *mqt.Expanded) {
	s := a.cv
	n := e.Node
	summary := "None"
	if n.Has("stroke") {
		summary = "1"
		if w, ok := mqt.Number(n.Props["strokeWidth"]); ok {
			summary = strconv.FormatFloat(w, 'f', -1, 64)
		}
	}
	inspectorSectionSummary(c, "Stroke", summary, func() {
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
				ui.Select(c.Key("stroke-position"), &position, strokePositions).FillWidth().MinWidth(0).Height(cellHeight).Background(appPalette(c).bg).Label("Stroke position").OnChange(func() {
					value := strokeAlignments[slices.Index(strokePositions, position)]
					s.WS.EditSimple("Set stroke position", func(d *mqt.Document) { s.setProp(e, "strokeAlignment", value) })
				})
			})
		})
		if session.PathEditable(e) {
			components.Button(c, "Outline stroke", components.ButtonSecondary).FillWidth().OnClick(s.OutlineSelection)
		}
	})
}

// paddingField edits padding as one value, or per side when the document
// holds a list.
func (a *editorApp) paddingField(c *ui.Context, e *mqt.Expanded) {
	s := a.cv
	if _, sides := e.Node.Props["padding"].([]any); !sides {
		fieldRow(c, func() {
			a.numField(c, e, "padding", "Padding", 0, 400)
			components.Button(c, "Sides", components.ButtonGhost).Label("Set padding per side").Height(cellHeight).Padding(0, 6).OnClick(func() {
				v, _ := s.Doc.EvalNum(e.Node, "padding", s.Doc.ThemeAt(e))
				s.WS.EditSimple("Set padding", func(d *mqt.Document) { s.setProp(e, "padding", []any{v, v, v, v}) })
			})
		})
		return
	}
	pad := s.Doc.Padding(e.Node, s.Doc.ThemeAt(e))
	side := func(i int, label string) {
		val := pad[i]
		if numberCell(c, "pad-"+label, label, &val, numberOptions{Name: "Padding " + label, Hi: 400, Step: 1}, nil) {
			next := []any{pad[0], pad[1], pad[2], pad[3]}
			next[i] = val
			s.WS.Coalesce("prop:padding:" + e.Path())
			a.showError(s.WS.EditSimple("Set padding", func(d *mqt.Document) { s.setProp(e, "padding", next) }))
		}
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Padding").FontSize(12).TextColor(appPalette(c).muted).Grow(1)
		components.Button(c, "All sides", components.ButtonGhost).Label("Set one padding for all sides").Height(22).Padding(0, 4).OnClick(func() {
			s.WS.EditSimple("Set padding", func(d *mqt.Document) { s.setProp(e, "padding", pad[0]) })
		})
	})
	fieldRow(c, func() { side(0, "T"); side(1, "R") })
	fieldRow(c, func() { side(2, "B"); side(3, "L") })
}

func (a *editorApp) selectField(c *ui.Context, e *mqt.Expanded, key, label, def string, options []string) {
	s := a.cv
	cur := propStr(s.Session, e, key)
	if cur == "" {
		cur = def
	}
	ui.Row(c.Key("select-" + key)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Text(c, label).FontSize(12).TextColor(appPalette(c).muted).Grow(1)
		ui.Select(c.Key("value"), &cur, options).Width(150).Height(cellHeight).Background(appPalette(c).bg).Label(label).OnChange(func() {
			s.WS.EditSimple("Set "+label, func(d *mqt.Document) { s.setProp(e, key, cur) })
		})
	})
}

func (a *editorApp) alignmentSection(c *ui.Context) {
	s := a.cv
	movable, _, ok := s.alignTarget()
	if !ok {
		return
	}
	inspectorSection(c, "Alignment", func() {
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
	})
}

// combineSection offers the boolean operations when every selected layer is
// a shape.
func (a *editorApp) combineSection(c *ui.Context, sel []*mqt.Expanded) {
	if !slices.ContainsFunc(sel, func(e *mqt.Expanded) bool { return !session.PathEditable(e) }) {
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
func (a *editorApp) multiInspector(c *ui.Context, sel []*mqt.Expanded) {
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
		fills := mqt.FillList(e.Node.Props["fill"])
		free = free && !s.inFlow(e)
		solid = solid && hasFillList(e) && len(fills) <= 1 && (len(fills) == 0 || mqt.PaintType(fills[0]) == mqt.PaintColorType)
	}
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
func (s *canvas) multiText(e *mqt.Expanded, property, kind string) string {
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
	n, ok := mqt.Number(value)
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
func (s *canvas) multiValue(sel []*mqt.Expanded, property, kind string) (text string, common, bound bool) {
	text, common = s.multiText(sel[0], property, kind), true
	for _, e := range sel {
		_, isBound := mqt.VarName(bindingValue(e, property))
		bound = bound || isBound
		common = common && s.multiText(e, property, kind) == text
	}
	return text, common, bound
}

// multiField edits one property of every selected layer. A property bound to a
// token in any of them is left alone.
func (a *editorApp) multiField(c *ui.Context, sel []*mqt.Expanded, property, label, kind string, lo, hi float64) {
	s := a.cv
	text, common, bound := s.multiValue(sel, property, kind)
	edit := &a.multiEdit
	commit := func(v any) {
		s.WS.Coalesce("multi:" + property + ":" + edit.selection)
		a.showError(s.WS.EditSimple("Set "+label, func(d *mqt.Document) {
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
func percentSummary(n *mqt.Node) string {
	opacity, ok := 1.0, true
	if n.Has("opacity") {
		opacity, ok = mqt.Number(n.Props["opacity"])
	}
	if !ok {
		return ""
	}
	return strconv.FormatFloat(math.Round(opacity*100), 'f', -1, 64) + "%"
}
