package editor

// responsive_section.go: the Properties panel's sections for breakpoints: those
// of the selected screen, and what the shown one changes on the selected layer.

import (
	"blueline/internal/ble"
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// breakpointPresets are the breakpoints offered by name.
var breakpointPresets = []ble.Breakpoint{
	{ID: "tablet", Name: "Tablet", MaxWidth: 1023, PreviewWidth: 768, PreviewHeight: 1024},
	{ID: "mobile", Name: "Mobile", MaxWidth: 767, PreviewWidth: 390, PreviewHeight: 844},
}

// customBreakpoint is a new breakpoint narrower than those in list, which is
// widest first.
func customBreakpoint(list []ble.Breakpoint) ble.Breakpoint {
	b := ble.Breakpoint{ID: "custom", Name: "Custom", MaxWidth: 1279, PreviewWidth: 1024, PreviewHeight: 768}
	if len(list) > 0 {
		b.MaxWidth = max(1, list[len(list)-1].PreviewWidth-1)
		b.PreviewWidth, b.PreviewHeight = min(360, b.MaxWidth), 640
	}
	for n := 2; slices.ContainsFunc(list, func(o ble.Breakpoint) bool { return o.ID == b.ID }); n++ {
		b.ID, b.Name = "custom-"+strconv.Itoa(n), "Custom "+strconv.Itoa(n)
	}
	return b
}

// breakpointProblem says why b cannot join the others of list, "" when it can.
func breakpointProblem(list []ble.Breakpoint, b ble.Breakpoint) string {
	switch {
	case b.MaxWidth <= 0 || b.PreviewWidth <= 0 || b.PreviewHeight <= 0:
		return "Enter a size above 0."
	case b.PreviewWidth > b.MaxWidth:
		return "The preview width can't be more than the max width."
	}
	for _, o := range list {
		switch {
		case o.ID == b.ID:
		case o.MaxWidth == b.MaxWidth:
			return breakpointLabel(o) + " already uses that max width."
		case o.MaxWidth < b.MaxWidth && b.PreviewWidth <= o.MaxWidth:
			return fmt.Sprintf("The preview width must be more than %s's max width, %s.", breakpointLabel(o), formatNumber(o.MaxWidth))
		case o.MaxWidth > b.MaxWidth && o.PreviewWidth <= b.MaxWidth:
			return fmt.Sprintf("The max width must be less than %s's preview width, %s.", breakpointLabel(o), formatNumber(o.PreviewWidth))
		}
	}
	return ""
}

// saveBreakpoint adds or changes a breakpoint of the screen and previews it.
func (cv *canvas) saveBreakpoint(label, screenID string, b ble.Breakpoint) {
	if problem := breakpointProblem(cv.Doc.Breakpoints(screenID), b); problem != "" {
		cv.Status = problem
		return
	}
	err := cv.WS.Edit(label, func(d *ble.Document) error { return d.SetBreakpoint(screenID, b) })
	if err != nil {
		cv.showError(err)
		return
	}
	cv.showBreakpoint(screenID, b.ID)
}

func (cv *canvas) removeBreakpoint(screenID, id string) {
	cv.showError(cv.WS.EditSimple("Remove breakpoint", func(d *ble.Document) { d.RemoveBreakpoint(screenID, id) }))
}

// responsiveSection lists the sizes a screen is designed at.
func (a *editorApp) responsiveSection(e *ble.Expanded) {
	s := a.cv
	n := s.DocNode(e)
	if e.Parent != nil || n == nil || n.Type != "frame" {
		return
	}
	id := n.ID
	list := func() []ble.Breakpoint { return s.Doc.Breakpoints(id) }
	add := func() {
		components.IconButton(lucide.Plus(), "Add breakpoint", components.IconButtonCompact).Style(style.TextColor(palette.muted)).PopoverMenuButton(func(m *ui.Menu) {
			have := list()
			for _, preset := range breakpointPresets {
				if slices.ContainsFunc(have, func(b ble.Breakpoint) bool { return b.ID == preset.ID || b.MaxWidth == preset.MaxWidth }) {
					continue
				}
				m.Item(preset.Name).OnClick(act(func() { s.saveBreakpoint("Add breakpoint", id, preset) }))
			}
			m.Item("Custom").OnClick(act(func() {
				b := customBreakpoint(list())
				s.saveBreakpoint("Add breakpoint", id, b)
				a.editingBreakpoint = id + "/" + b.ID
			}))
		})
	}
	// Rows are remade when breakpoints come and go; what they say follows.
	shape := func() string {
		breakpoints := list()
		ids := make([]string, len(breakpoints))
		for i, b := range breakpoints {
			ids[i] = b.ID
		}
		return strings.Join(ids, "\x00") + "\x01" + a.editingBreakpoint
	}
	options := sectionOptions{list: true, quiet: true, action: add, empty: func() bool { return len(list()) == 0 }}
	a.sectionWith("Responsive", options, func() {
		ui.DynamicOn(live(shape), func(string) {
			a.breakpointRow(id, "")
			for _, b := range list() {
				a.breakpointRow(id, b.ID)
			}
			if screen, bp, ok := strings.Cut(a.editingBreakpoint, "/"); ok && screen == id {
				a.breakpointForm(id, bp)
			}
		})
	})
}

// breakpointRow shows one size of the screen, the desktop design for "", and
// previews it when chosen.
func (a *editorApp) breakpointRow(screenID, id string) {
	s := a.cv
	p := palette
	breakpoint := func() ble.Breakpoint {
		list := s.Doc.Breakpoints(screenID)
		if i := slices.IndexFunc(list, func(b ble.Breakpoint) bool { return b.ID == id }); i >= 0 {
			return list[i]
		}
		return ble.Breakpoint{}
	}
	shown := func() bool {
		active, _ := s.Doc.ActiveBreakpoint(screenID)
		return active.ID == id
	}
	name, icon, sizes := "Desktop", lucide.Monitor, func() string {
		if n := s.Doc.FindLocal(screenID); n != nil {
			if w, ok := n.Num("width"); ok {
				return "Base · " + formatNumber(w)
			}
		}
		return "Base"
	}
	if id != "" {
		name, icon = breakpointLabel(breakpoint()), lucide.Tablet
		if breakpoint().PreviewWidth < 600 {
			icon = lucide.Smartphone
		}
		sizes = func() string {
			b := breakpoint()
			return fmt.Sprintf("≤ %s · %s × %s", formatNumber(b.MaxWidth), formatNumber(b.PreviewWidth), formatNumber(b.PreviewHeight))
		}
	}
	ui.Row().Key("breakpoint-"+id).Style(style.Width(style.Fill), style.Height(30), style.Gap(2), style.Align(style.Center), style.Padding(0, 4, 0, 8), style.Radius(6),
		style.Dynamic(live(func() style.Attr {
			if shown() {
				return style.Of(style.Background(p.raised))
			}
			return style.Of()
		}))).Children(func() {
		row := components.Button("", components.ButtonGhost).Label("Preview "+name).Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(0))
		row.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(live(shown), func(on bool) {
					color := p.muted
					if on {
						color = p.accent
					}
					components.Icon(icon()).Style(style.Width(14), style.Height(14), style.TextColor(color))
				})
				ui.Text(live(func() string {
					if id == "" {
						return name
					}
					return breakpointLabel(breakpoint())
				})).Style(style.FontSize(13), style.Width(64), style.SingleLine(true))
				ui.Text(live(sizes)).Style(style.FontSize(12), style.TextColor(p.tertiary), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			})
		})
		row.OnClick(func() { s.showBreakpoint(screenID, id) })
		if id == "" {
			return
		}
		components.IconButton(lucide.Pencil(), "Edit "+name, components.IconButtonCompact).Style(style.TextColor(p.muted)).OnClick(func() {
			if key := screenID + "/" + id; a.editingBreakpoint != key {
				a.editingBreakpoint = key
				s.showBreakpoint(screenID, id)
			} else {
				a.editingBreakpoint = ""
			}
		})
		components.IconButton(lucide.Trash(), "Remove "+name, components.IconButtonCompact).Style(style.TextColor(p.muted)).OnClick(func() {
			s.removeBreakpoint(screenID, id)
		})
	})
}

// breakpointForm edits a breakpoint's name and sizes, each taken on Enter or
// on leaving the field.
func (a *editorApp) breakpointForm(screenID, id string) {
	s := a.cv
	breakpoint := func() (ble.Breakpoint, bool) {
		list := s.Doc.Breakpoints(screenID)
		if i := slices.IndexFunc(list, func(b ble.Breakpoint) bool { return b.ID == id }); i >= 0 {
			return list[i], true
		}
		return ble.Breakpoint{}, false
	}
	field := func(key, label, name string, read func(ble.Breakpoint) string, write func(b *ble.Breakpoint, text string) bool) {
		current := func() string {
			b, _ := breakpoint()
			return read(b)
		}
		cell := inspectorCell(key, cellHeight).Style(style.Width(0), style.Grow(1))
		cell.Children(func() {
			cellLabel(label)
			text := ui.NewSignal(current())
			ui.Watch(live(current), func(v, _ string) { text.Set(v) })
			commit := func() {
				b, ok := breakpoint()
				if !ok || text.Peek() == read(b) {
					return
				}
				if !write(&b, strings.TrimSpace(text.Peek())) {
					text.Set(read(b))
					return
				}
				s.saveBreakpoint("Edit breakpoint", screenID, b)
				// A refused value gives way to the one kept.
				text.Set(current())
				changed()
			}
			input := ui.TextInputBase(text).OnSubmit(commit).Style(style.Grow(1), style.MinWidth(0)).Label(name)
			input.OnFocus(func(in bool) {
				if !in {
					commit()
				}
			})
		})
	}
	number := func(text string, into *float64) bool {
		v, err := strconv.ParseFloat(text, 64)
		if err == nil {
			*into = v
		}
		return err == nil
	}
	fieldRow(func() {
		field("breakpoint-name", "Name", "Breakpoint name", breakpointLabel, func(b *ble.Breakpoint, text string) bool {
			b.Name = text
			return text != ""
		})
	})
	fieldRow(func() {
		field("breakpoint-max", "Max width", "Max width", func(b ble.Breakpoint) string { return formatNumber(b.MaxWidth) }, func(b *ble.Breakpoint, text string) bool {
			ok := number(text, &b.MaxWidth)
			// Narrowing a breakpoint narrows its preview with it.
			b.PreviewWidth = min(b.PreviewWidth, b.MaxWidth)
			return ok
		})
	})
	fieldRow(func() {
		field("breakpoint-width", "W", "Preview width", func(b ble.Breakpoint) string { return formatNumber(b.PreviewWidth) }, func(b *ble.Breakpoint, text string) bool {
			return number(text, &b.PreviewWidth)
		})
		field("breakpoint-height", "H", "Preview height", func(b ble.Breakpoint) string { return formatNumber(b.PreviewHeight) }, func(b *ble.Breakpoint, text string) bool {
			return number(text, &b.PreviewHeight)
		})
	})
}

// shownOverrides are what the shown breakpoint overrides on e's layer.
func (cv *canvas) shownOverrides(e *ble.Expanded) map[string]any {
	bp, ok := cv.breakpointOf(e)
	if n := cv.breakpointLayer(e); ok && n != nil {
		return bp.Overrides[n.ID]
	}
	return nil
}

// overrideNames are what the inspector calls the properties a breakpoint can
// override.
var overrideNames = map[string]string{
	"enabled": "Visibility", "layout": "Direction", "width": "Width", "height": "Height", "gap": "Gap", "padding": "Padding",
	"justifyContent": "Spacing", "alignItems": "Alignment", "x": "X", "y": "Y", "layoutPosition": "Position",
	"fontFamily": "Font", "fontSize": "Font size", "fontWeight": "Font weight", "fontStyle": "Font style",
	"letterSpacing": "Letter spacing", "lineHeight": "Line height", "textAlign": "Text align",
	"textAlignVertical": "Vertical align", "textGrowth": "Resize", "underline": "Underline", "strikethrough": "Strikethrough",
	ble.ChildOrder: "Order",
}

// overrideValue says in a few words what an override sets its property to.
func overrideValue(property string, value any) string {
	switch v := value.(type) {
	case bool:
		switch {
		case property != "enabled" && v:
			return "On"
		case property != "enabled":
			return "Off"
		case v:
			return "Shown"
		}
		return "Hidden"
	case float64:
		return formatNumber(v)
	case string:
		if token, bound := ble.VarName(v); bound {
			return tokenName(token)
		}
		switch v {
		case "fit_content":
			return sizeHug
		case "fill_container":
			return sizeFill
		}
		return optionName(v)
	case []any:
		if property == ble.ChildOrder {
			return "Reordered"
		}
		parts := make([]string, len(v))
		for i, part := range v {
			parts[i] = overrideValue(property, part)
		}
		return strings.Join(parts, " ")
	}
	return fmt.Sprint(value)
}

// breakpointSection names the breakpoint e's screen shows and lists what it
// changes on e, each with a way back to the inherited value.
func (a *editorApp) breakpointSection(e *ble.Expanded) {
	s := a.cv
	p := palette
	cur := a.current(e)
	state := func() string {
		ce := cur()
		if ce == nil {
			return ""
		}
		bp, ok := s.breakpointOf(ce)
		if !ok {
			return ""
		}
		return fmt.Sprint(bp.ID, breakpointLabel(bp), s.breakpointLayer(ce) != nil, s.shownOverrides(ce))
	}
	reset := func(properties ...string) {
		ce := cur()
		if ce == nil {
			return
		}
		bp, ok := s.breakpointOf(ce)
		n := s.breakpointLayer(ce)
		if !ok || n == nil {
			return
		}
		s.showError(s.WS.Edit("Reset override", func(d *ble.Document) error {
			for _, property := range properties {
				if err := d.SetBreakpointOverride(n.ID, bp.ID, property, nil); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	note := func(text string) {
		components.Text(text).Style(style.FontSize(12), style.TextColor(p.muted), style.Width(style.Fill))
	}
	ui.DynamicOn(live(state), func(string) {
		ce := cur()
		if ce == nil {
			return
		}
		bp, ok := s.breakpointOf(ce)
		if !ok {
			return
		}
		overrides := s.shownOverrides(ce)
		// The screen's own section already says which size is shown.
		if ce.Parent == nil && len(overrides) == 0 {
			return
		}
		options := sectionOptions{list: true, quiet: true}
		if len(overrides) > 0 {
			options.summary = strconv.Itoa(len(overrides))
		}
		a.sectionWith(breakpointLabel(bp), options, func() {
			if s.breakpointLayer(ce) == nil {
				note("Layers inside a component look the same at every size.")
				return
			}
			properties := slices.SortedFunc(maps.Keys(overrides), func(x, y string) int { return cmp.Compare(overrideNames[x], overrideNames[y]) })
			for _, property := range properties {
				name, value := overrideNames[property], overrideValue(property, overrides[property])
				ui.Row().Key("override-"+property).Style(style.Width(style.Fill), style.Height(28), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Text(name).Style(style.FontSize(13), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					components.Text(value).Tooltip(value).Style(style.FontSize(12), style.TextColor(p.muted), style.MaxWidth(150), style.MinWidth(0), style.SingleLine(true))
					components.IconButton(lucide.Undo2(), "Reset "+name, components.IconButtonCompact).Style(style.TextColor(p.muted)).OnClick(func() { reset(property) })
				})
			}
			if len(properties) > 0 {
				components.Button("Reset all", components.ButtonGhost).Style(style.Align(style.Start), style.Height(24), style.Padding(0), style.FontSize(12), style.TextColor(p.muted)).OnClick(func() { reset(properties...) })
			}
			note("Fill, text and other properties apply to all sizes.")
		})
	})
}

// overrideMark dots a field whose property the shown breakpoint overrides.
func (a *editorApp) overrideMark(e *ble.Expanded, properties ...string) {
	cur := a.current(e)
	ui.Show(live(func() bool {
		ce := cur()
		if ce == nil {
			return false
		}
		overrides := a.cv.shownOverrides(ce)
		return slices.ContainsFunc(properties, func(p string) bool { _, ok := overrides[p]; return ok })
	}), func() {
		ui.Box().Style(style.Width(5), style.Height(5), style.Radius(3), style.NoShrink(true), style.AlignSelf(style.Center), style.Background(palette.accent)).
			Label(overrideNames[properties[0]] + " changed at this size")
	})
}

// selectionPreviewed reports whether a selected layer's screen shows a
// breakpoint.
func (cv *canvas) selectionPreviewed() bool {
	if len(cv.Doc.FrameViewports) == 0 {
		return false
	}
	return slices.ContainsFunc(cv.SelectionNodes(), func(e *ble.Expanded) bool {
		_, ok := cv.breakpointOf(e)
		return ok
	})
}

// sharedSections are the inspector sections whose properties no breakpoint can
// override.
var sharedSections = map[string]bool{
	"Appearance": true, "Fill": true, "Stroke": true, "Effects": true, "Icon": true, "Geometry": true,
	"Browser": true, "Script": true, "Slot": true, "Link": true, "Metadata": true, "Selection colours": true,
}
