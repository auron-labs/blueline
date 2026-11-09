package editor

// inspector.go: the inspector sections for a layer's place and size, and the
// shared section and field helpers.

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"penpoc/internal/pen"
)

// inspectorSection is a titled group with a divider above it. Sections whose
// body draws its own heading pass an empty title.
func inspectorSection(c *ui.Context, title string, body func()) {
	p := appPalette(c)
	ui.Column(c).FillWidth().Gap(8).Padding(12, 0, 0, 0).Border(1, p.border).BorderWidth(1, 0, 0, 0).Children(func() {
		if title != "" {
			components.Text(c, title).FontSize(11).TextColor(p.muted)
		}
		body()
	})
}

// selectionHeader names the layer and links its nearest ancestors, so a layer
// selected deep inside a screen can be walked back up.
func (a *editorApp) selectionHeader(c *ui.Context, e *pen.Expanded) {
	s := a.sess
	p := appPalette(c)
	var trail []*pen.Expanded
	for cur := e.Parent; cur != nil && len(trail) < 2; cur = cur.Parent {
		trail = append(trail, cur)
	}
	ui.Row(c).FillWidth().Gap(2).AlignItems(ui.Center).Children(func() {
		for i := len(trail) - 1; i >= 0; i-- {
			parent := trail[i]
			components.Button(c.Key("trail-"+s.pathOf(parent)), parent.Node.Label(), components.ButtonGhost).
				Label("Select parent "+parent.Node.Label()).FontSize(11).Height(22).Padding(0, 4).MaxWidth(112).TextColor(p.muted).
				OnClick(func() { s.sel = []string{s.pathOf(parent)}; s.reveal = s.pathOf(parent) })
			if i > 0 {
				components.Icon(c, lucide.ChevronRight()).Size(11, 11).TextColor(p.muted)
			}
		}
		ui.Spacer(c).Grow(1)
		components.Text(c, e.Node.Type).FontSize(11).TextColor(p.muted).SingleLine()
	})
	a.strField(c, e, "name", "Name")
}

// computedNumber is the value to show for a numeric field the document leaves
// to layout or to a default: a hugging frame's real size, say, not 0.
func (s *session) computedNumber(e *pen.Expanded, property string, value any) (float64, bool) {
	if _, ok := pen.Number(value); ok {
		return 0, false
	}
	box, ok := s.boxes[e]
	if !ok {
		return 0, false
	}
	var parent pen.Rect
	if e.Parent != nil {
		parent = s.boxes[e.Parent]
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
			return pen.Number(list[0])
		}
	}
	return 0, false
}

// sizing choices of the W and H fields.
const (
	sizeFixed = "Fixed"
	sizeHug   = "Hug"
	sizeFill  = "Fill"
)

func sizingMode(n *pen.Node, property string) string {
	raw, ok := n.Props[property]
	if !ok {
		if n.Type == "frame" {
			return sizeHug
		}
		return sizeFixed
	}
	if str, isText := raw.(string); isText {
		if _, bound := pen.VarName(raw); !bound {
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

// geometrySection edits where the layer sits and how it is sized.
func (a *editorApp) geometrySection(c *ui.Context, e *pen.Expanded) {
	s := a.sess
	flow := s.inFlow(e)
	inLayout := e.Parent != nil && e.Parent.Node.Type == "frame" && (flow || e.Node.Str("layoutPosition") == "absolute")
	inspectorSection(c, "Position", func() {
		if !flow {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				a.numField(c, e, "x", "X", -1e6, 1e6)
				a.numField(c, e, "y", "Y", -1e6, 1e6)
			})
		}
		a.numField(c, e, "rotation", "Rotation", -360, 360)
		if inLayout {
			absolute := !flow
			ui.Checkbox(c, &absolute, "Absolute position").OnChange(func() {
				box := s.boxes[e]
				s.ws.EditSimple("Set absolute position", func(d *pen.Document) {
					if absolute {
						s.setProp(e, "layoutPosition", "absolute")
						s.setPosition(e, box.X, box.Y)
					} else {
						s.setProp(e, "layoutPosition", nil)
					}
				})
			})
		}
	})
	inspectorSection(c, "Size", func() {
		a.sizeField(c, e, "width", "W", flow)
		a.sizeField(c, e, "height", "H", flow)
	})
}

func (a *editorApp) sizeField(c *ui.Context, e *pen.Expanded, property, label string, flow bool) {
	s := a.sess
	ui.Row(c.Key("size-" + property)).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		a.numField(c, e, property, label, 0, 1e6)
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
		mode := sizingMode(e.Node, property)
		ui.Select(c.Key("mode"), &mode, options).MinWidth(0).MaxWidth(76).Width(76).Label(label + " sizing").OnChange(func() {
			box := s.boxes[e]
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
			s.ws.EditSimple("Set "+label+" sizing", func(d *pen.Document) { s.setProp(e, property, value) })
		})
	})
}

// layoutSection edits a container's auto layout.
func (a *editorApp) layoutSection(c *ui.Context, e *pen.Expanded) {
	s := a.sess
	inspectorSection(c, "Layout", func() {
		// An absent layout is horizontal on a frame, as the format defines it.
		def := "horizontal"
		if e.Node.Type == "group" {
			def = "none"
		}
		a.selectField(c, e, "layout", "Direction", def, []string{"none", "horizontal", "vertical"})
		lay, _ := s.doc.EvalStr(e.Node, "layout", s.themeOf(e))
		if lay == "" {
			lay = def
		}
		if lay == "none" {
			return
		}
		a.selectField(c, e, "justifyContent", "Justify", "start", []string{"start", "center", "end", "space_between", "space_around"})
		a.selectField(c, e, "alignItems", "Align", "start", []string{"start", "center", "end"})
		a.numField(c, e, "gap", "Gap", 0, 400)
		a.paddingField(c, e)
	})
}

// paddingField edits padding as one value, or per side when the document
// holds a list.
func (a *editorApp) paddingField(c *ui.Context, e *pen.Expanded) {
	s := a.sess
	if _, sides := e.Node.Props["padding"].([]any); !sides {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			a.numField(c, e, "padding", "Padding", 0, 400)
			components.Button(c, "Sides", components.ButtonGhost).Label("Set padding per side").Height(24).Padding(0, 6).OnClick(func() {
				v, _ := s.doc.EvalNum(e.Node, "padding", s.themeOf(e))
				s.ws.EditSimple("Set padding", func(d *pen.Document) { s.setProp(e, "padding", []any{v, v, v, v}) })
			})
		})
		return
	}
	pad := s.doc.Padding(e.Node, s.themeOf(e))
	side := func(i int, label string) {
		components.Text(c, label).TextColor(appPalette(c).muted).Width(10)
		val := pad[i]
		components.NumberInput(c.Key("pad-"+label), &val, 0, 400, 1).Grow(1).MinWidth(0).Label("Padding " + label).OnChange(func() {
			next := []any{pad[0], pad[1], pad[2], pad[3]}
			next[i] = val
			s.ws.Coalesce("prop:padding:" + s.pathOf(e))
			a.bindingResult(s.ws.EditSimple("Set padding", func(d *pen.Document) { s.setProp(e, "padding", next) }))
		})
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Padding").Grow(1)
		components.Button(c, "All sides", components.ButtonGhost).Label("Set one padding for all sides").Height(22).Padding(0, 4).OnClick(func() {
			s.ws.EditSimple("Set padding", func(d *pen.Document) { s.setProp(e, "padding", pad[0]) })
		})
	})
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() { side(0, "T"); side(1, "R") })
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() { side(2, "B"); side(3, "L") })
}

// selectField edits a property with a fixed set of values.
func (a *editorApp) selectField(c *ui.Context, e *pen.Expanded, key, label, def string, options []string) {
	s := a.sess
	cur := propStr(s, e, key)
	if cur == "" {
		cur = def
	}
	ui.Row(c.Key("select-" + key)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Text(c, label).Grow(1)
		ui.Select(c.Key("value"), &cur, options).Width(150).Label(label).OnChange(func() {
			s.ws.EditSimple("Set "+label, func(d *pen.Document) { s.setProp(e, key, cur) })
		})
	})
}
