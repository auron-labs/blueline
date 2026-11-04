package main

// app.go: the editor window — toolbar, layers/components panel, canvas,
// inspector and status bar, built on mygo's native view tree.

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

// editorApp binds a mygo document to an editing session.
type editorApp struct {
	doc  *mygo.Document[*Document]
	sess *session
}

// canvasMeasurer measures text through the live painter.
type canvasMeasurer struct{ p *ui.Painter }

func (m canvasMeasurer) MeasureText(n *Node, d *Document, t Theme, content string, wrap float64, growth string) (w, h float64) {
	st := &drawState{d: d}
	span := st.textSpan(n, t, content)
	var wrapF float32
	if growth == "fixed-width" || growth == "fixed-width-height" {
		wrapF = float32(wrap)
	}
	mw, mh := m.p.MeasureText(wrapF, span)
	return float64(mw), float64(mh)
}

func (a *editorApp) view(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		a.toolbar(c)
		ui.Row(c).Grow(1).Children(func() {
			a.sidebar(c)
			a.canvas(c)
			a.inspector(c)
		})
		a.statusbar(c)
	})
}

// ---------- toolbar ----------

func (a *editorApp) toolbar(c *ui.Context) {
	s := a.sess
	ui.Row(c).Padding(8).Gap(6).Children(func() {
		components.Text(c, "PEN").Bold()
		for _, t := range toolOrder {
			label := t.label
			if s.tool == t.kind {
				label = "• " + label
			}
			t := t
			components.Button(c, label, components.ButtonSecondary).OnClick(func() { s.tool = t.kind })
		}
		ui.Spacer(c).Grow(1)
		if l := s.ws.UndoLabel(); l != "" {
			components.Button(c, "Undo "+l, components.ButtonSecondary).OnClick(func() { s.ws.Undo() })
		} else {
			components.Text(c, "Undo")
		}
		if l := s.ws.RedoLabel(); l != "" {
			components.Button(c, "Redo "+l, components.ButtonSecondary).OnClick(func() { s.ws.Redo() })
		} else {
			components.Text(c, "Redo")
		}
		ui.Spacer(c).Grow(1)
		components.Button(c, "−", components.ButtonSecondary).OnClick(func() { s.zoom /= 1.25 })
		components.Text(c, fmt.Sprintf("%.0f%%", s.zoom*100))
		components.Button(c, "+", components.ButtonSecondary).OnClick(func() { s.zoom *= 1.25 })
		components.Button(c, "Fit", components.ButtonSecondary).OnClick(func() { s.zoomFit(900, 700) })
		components.Button(c, "100%", components.ButtonSecondary).OnClick(func() { s.zoom = 1 })
		components.Button(c, "Snap", snapVariant(s.snapOn)).OnClick(func() { s.snapOn = !s.snapOn })
	})
}

func snapVariant(on bool) components.ButtonVariant {
	if on {
		return components.ButtonPrimary
	}
	return components.ButtonSecondary
}

// ---------- left panel: layers + components ----------

func (a *editorApp) sidebar(c *ui.Context) {
	s := a.sess
	ui.Scroll(c).Width(230).FillHeight().Padding(10).Gap(8).Children(func() {
		components.Text(c, "LAYERS").Bold()
		var list []*expanded
		if s.enter != "" {
			if e := s.findPath(s.enter); e != nil {
				components.Button(c, "← "+nodeLabel(e.node), components.ButtonSecondary).OnClick(s.exitEnter)
				list = e.kids
			}
		}
		if list == nil && s.enter == "" {
			list = s.roots
		}
		var rows func(list []*expanded, depth int)
		rows = func(list []*expanded, depth int) {
			for i := len(list) - 1; i >= 0; i-- {
				e := list[i]
				id := s.pathOf(e)
				label := strings.Repeat("  ", depth) + typeGlyph(e.node.Type) + " " + nodeLabel(e.node)
				sel := false
				for _, x := range s.sel {
					if x == id {
						sel = true
					}
				}
				if id == s.enter {
					label += " ‹inside›"
				}
				if e.node.BoolOr("enabled", true) == false {
					label += " (hidden)"
				}
				if sel {
					label = "▸ " + label
				}
				e2, id2 := e, id
				el := components.Button(c.Key("layer-"+id2), label, components.ButtonSecondary)
				el.OnClick(func() {
					if sel && len(e2.kids) > 0 {
						s.enterNode(e2)
						return
					}
					s.sel = []string{id2}
				})
				rows(e.kids, depth+1)
			}
		}
		rows(list, 0)

		components.Text(c, "COMPONENTS").Bold()
		for _, comp := range s.doc.Components() {
			comp := comp
			label := "◇ " + nodeLabel(comp)
			el := components.Button(c.Key("comp-"+comp.ID), label, components.ButtonSecondary)
			el.OnClick(func() { s.insertInstance(comp, P{100, 100}) })
		}
		if len(s.doc.Components()) == 0 {
			components.Text(c, "Select layers and “Create component” to start a library.").Wrap()
		}

		components.Text(c, "VARIABLES").Bold()
		for _, name := range sortedKeys(s.doc.Variables) {
			v := s.doc.Variables[name]
			val := ""
			if s2, ok := v.Value.(string); ok {
				val = s2
			} else if b, ok := v.Value.([]any); ok {
				val = fmt.Sprintf("%d themed", len(b))
			}
			components.Text(c, "$"+name+"  "+val).Wrap()
		}
		for axis, values := range s.doc.Themes {
			axis, values := axis, values
			components.Text(c, "Theme · "+axis)
			cur := s.doc.ThemeOverride[axis]
			if cur == "" && len(values) > 0 {
				cur = values[0]
			}
			ui.Select(c.Key("theme-"+axis), &cur, values).OnChange(func() {
				if s.doc.ThemeOverride == nil {
					s.doc.ThemeOverride = Theme{}
				}
				s.doc.ThemeOverride[axis] = cur
				if s.changedFn != nil {
					s.changedFn()
				}
			})
		}
	})
}

func typeGlyph(t string) string {
	switch t {
	case "frame":
		return "▣"
	case "group":
		return "▤"
	case "rect":
		return "■"
	case "ellipse":
		return "●"
	case "polygon":
		return "▲"
	case "path":
		return "✎"
	case "text":
		return "T"
	case "note":
		return "✉"
	case "icon":
		return "★"
	case "ref":
		return "◇"
	case "script":
		return "ƒ"
	case "browser":
		return "🌐"
	}
	return "·"
}

// ---------- canvas ----------

func (a *editorApp) canvas(c *ui.Context) {
	ui.Column(c).Grow(1).FillHeight().Background(ui.RGB(231, 233, 238)).Clip().
		Draw(func(p *ui.Painter, r ui.Rect) { a.drawCanvas(p, r) }).
		HandleInput(a.canvasInput).
		Focusable().
		Label("Design canvas")
}

func (a *editorApp) drawCanvas(p *ui.Painter, r ui.Rect) {
	s := a.sess
	TextMeasure = canvasMeasurer{p}
	s.refresh()

	p.Clip(r, 0, func() {
		// dot grid
		step := float64(24)
		ox := mathMod(s.panX, step)
		oy := mathMod(s.panY, step)
		dot := ui.RGB(200, 204, 214)
		for x := float32(ox); x < r.W; x += float32(step) {
			for y := float32(oy); y < r.H; y += float32(step) {
				p.Fill(ui.Rect{X: r.X + x, Y: r.Y + y, W: 2, H: 2}, dot, 1)
			}
		}

			p.Transform(ui.Scaling(float32(s.zoom), float32(s.zoom)).Then(ui.Translation(r.X+float32(s.panX), r.Y+float32(s.panY))), 0, 0, func() {
			s.doc.Render(p, s.boxes, s.roots, canvasMeasurer{p}, s.images)
		})

		a.drawChrome(p, r)
	})
}

func mathMod(v, m float64) float64 {
	v = math.Mod(v, m)
	if v < 0 {
		v += m
	}
	return v
}

// drawChrome paints selection outlines, handles, marquee and guides in
// screen space.
func (a *editorApp) drawChrome(p *ui.Painter, r ui.Rect) {
	s := a.sess
	accent := ui.RGB(112, 74, 240)

	if s.enter != "" {
		if e := s.findPath(s.enter); e != nil {
			if b, ok := s.boxes[e]; ok {
				p.Stroke(s.scrRect(b), ui.RGBA(112, 74, 240, 0.5490), 0, 2)
			}
		}
	}
	for _, e := range s.selectionNodes() {
		if b, ok := s.boxes[e]; ok {
			p.Stroke(s.scrRect(b), accent, 0, 1.5)
		}
	}
	// handles on the union box
	if b, ok := s.selBox(); ok {
		r2 := s.scrRect(b)
		for _, hx := range [8]P{
			{float64(r2.X), float64(r2.Y)}, {float64(r2.X + r2.W/2), float64(r2.Y)},
			{float64(r2.X + r2.W), float64(r2.Y)}, {float64(r2.X + r2.W), float64(r2.Y + r2.H/2)},
			{float64(r2.X + r2.W), float64(r2.Y + r2.H)}, {float64(r2.X + r2.W/2), float64(r2.Y + r2.H)},
			{float64(r2.X), float64(r2.Y + r2.H)}, {float64(r2.X), float64(r2.Y + r2.H/2)},
		} {
			p.Fill(ui.Rect{X: float32(hx.X) - 3.5, Y: float32(hx.Y) - 3.5, W: 7, H: 7}, ui.RGB(255, 255, 255), 1)
			p.Stroke(ui.Rect{X: float32(hx.X) - 3.5, Y: float32(hx.Y) - 3.5, W: 7, H: 7}, accent, 1, 1)
		}
	}
	if g := s.drag; g != nil {
		for _, gd := range g.guides {
			if gd.vertical {
				x := gd.at*s.zoom + s.panX
				p.Line(r.X+float32(x), r.Y+float32(gd.from*s.zoom+s.panY), r.X+float32(x), r.Y+float32(gd.to*s.zoom+s.panY), 1, ui.RGB(240, 80, 120))
			} else {
				y := gd.at*s.zoom + s.panY
				p.Line(r.X+float32(gd.from*s.zoom+s.panX), r.Y+float32(y), r.X+float32(gd.to*s.zoom+s.panX), r.Y+float32(y), 1, ui.RGB(240, 80, 120))
			}
		}
		if g.kind == "marquee" {
			mr := Rect{
				X: min(g.start.X, g.last.X), Y: min(g.start.Y, g.last.Y),
				W: abs64(g.last.X - g.start.X), H: abs64(g.last.Y - g.start.Y),
			}
			mr2 := s.scrRect(mr)
			p.Fill(mr2, ui.RGBA(112, 74, 240, 0.1176), 0)
			p.Stroke(mr2, ui.RGBA(112, 74, 240, 0.6275), 0, 1)
		}
		if g.kind == "draw" && g.drawR.W > 0 {
			p.StrokeDashed(s.scrRect(g.drawR), accent, 0, 1)
		}
	}
}

func abs64(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func (a *editorApp) canvasInput(ev ui.InputEvent) bool {
	s := a.sess
	switch ev.Kind {
	case ui.InputScroll:
		if ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0 {
			s.zoomAt(evPt(ev), math.Exp(-float64(ev.DY)*0.002))
		} else {
			s.panX -= float64(ev.DX)
			s.panY -= float64(ev.DY)
		}
		return true
	case ui.InputZoom:
		s.zoomAt(evPt(ev), float64(ev.Scale))
		return true
	case ui.InputPointerDown:
		if ev.Button == 2 || ev.Button == 1 {
			s.drag = &gesture{kind: "pan", screen: evPt(ev)}
			return true
		}
		if ev.Button != 0 {
			return false
		}
		s.press(evPt(ev), ev)
		return true
	case ui.InputPointerMove:
		if s.drag != nil {
			s.dragMove(evPt(ev), ev)
			return true
		}
		return false
	case ui.InputPointerUp:
		s.drop(evPt(ev), ev)
		return true
	case ui.InputKeyDown:
		return s.key(ev)
	}
	return false
}

// ---------- inspector ----------

func (a *editorApp) inspector(c *ui.Context) {
	s := a.sess
	ui.Scroll(c).Width(250).FillHeight().Padding(12).Gap(10).Children(func() {
		components.Text(c, "DESIGN").Bold()
		sel := s.selectionNodes()
		if len(sel) == 0 {
			components.Text(c, "Select a layer to edit its properties.").Wrap()
			a.docInspector(c)
			return
		}
		if len(sel) > 1 {
			components.Text(c, fmt.Sprintf("%d layers selected", len(sel)))
			a.multiActions(c)
			return
		}
		e := sel[0]
		a.nodeInspector(c, e)
	})
}

// docInspector shows document-level info when nothing is selected.
func (a *editorApp) docInspector(c *ui.Context) {
	s := a.sess
	components.Text(c, fmt.Sprintf("Schema %s · %d nodes", s.doc.Version, s.doc.NodeCount()))
	if len(s.doc.Imports) > 0 {
		components.Text(c, "IMPORTS").Bold()
		for _, im := range s.doc.Imports {
			components.Text(c, im)
		}
	}
	for alias, err := range s.doc.LibErrors() {
		components.Text(c, "Library "+alias+": "+err.Error()).Wrap()
	}
	if missing := s.doc.MissingDependencies(s.images); len(missing) > 0 {
		components.Text(c, "MISSING DEPENDENCIES").Bold()
		for _, m := range missing {
			components.Text(c, m).Wrap()
		}
	}
}

func (a *editorApp) multiActions(c *ui.Context) {
	s := a.sess
	components.Button(c, "Group (⌘G)", components.ButtonSecondary).OnClick(s.groupSelection)
	components.Button(c, "Create component", components.ButtonSecondary).OnClick(s.createComponent)
	components.Button(c, "Duplicate (⌘D)", components.ButtonSecondary).OnClick(s.duplicate)
	components.Button(c, "Delete", components.ButtonSecondary).OnClick(s.deleteSelection)
}

// propField reads the effective prop value for editing.
func propStr(s *session, e *expanded, key string) string {
	v, ok := s.doc.EvalStr(e.node, key, s.themeOf(e))
	if !ok {
		if raw, ok2 := e.node.get(key); ok2 {
			if ss, ok3 := raw.(string); ok3 {
				return ss
			}
		}
		return ""
	}
	return v
}

func propNum(s *session, e *expanded, key string) float64 {
	v, _ := s.doc.EvalNum(e.node, key, s.themeOf(e))
	return v
}

// edit binds a float field to a node property via OnChange.
func (a *editorApp) numField(c *ui.Context, e *expanded, key, label string, lo, hi float64) {
	s := a.sess
	val := propNum(s, e, key)
	ui.Row(c).Gap(6).Children(func() {
		components.Text(c, label).Width(14)
		components.NumberInput(c.Key("f-"+s.pathOf(e)+"-"+key), &val, lo, hi, 1).OnChange(func() {
			s.ws.Coalesce("prop:" + key + ":" + s.pathOf(e))
			s.ws.EditSimple("Set "+label, func(d *Document) { s.setProp(e, key, val) })
		})
	})
}

func (a *editorApp) strField(c *ui.Context, e *expanded, key, label string) {
	s := a.sess
	val := propStr(s, e, key)
	ui.Row(c).Gap(6).Children(func() {
		components.Text(c, label)
		ui.TextInput(c.Key("s-"+s.pathOf(e)+"-"+key), &val).OnChange(func() {
			s.ws.Coalesce("prop:" + key + ":" + s.pathOf(e))
			s.ws.EditSimple("Set "+label, func(d *Document) { s.setProp(e, key, val) })
		})
	})
}

func (a *editorApp) colorField(c *ui.Context, e *expanded, key, label string) {
	s := a.sess
	val := propStr(s, e, key)
	ui.Row(c).Gap(6).Children(func() {
		components.Text(c, label)
		ui.TextInput(c.Key("c-"+s.pathOf(e)+"-"+key), &val).OnChange(func() {
			s.ws.Coalesce("prop:" + key + ":" + s.pathOf(e))
			s.ws.EditSimple("Set "+label, func(d *Document) { s.setProp(e, key, val) })
		})
	})
}

func (a *editorApp) nodeInspector(c *ui.Context, e *expanded) {
	s := a.sess
	n := e.node

	components.Text(c, strings.ToUpper(n.Type)+"  ·  "+s.pathOf(e)).Wrap()

	// name
	a.strField(c, e, "name", "Name")

	// instance info
	if ref, path := s.refOwner(e); ref != nil {
		components.Text(c, "◇ Instance of " + ref.Str("ref")).Wrap()
		if path != "" {
			components.Text(c, "Descendant "+path+" — edits write overrides").Wrap()
		}
	}
	if n.Type == "ref" {
		components.Text(c, "Target: "+n.Str("ref")).Wrap()
		components.Button(c, "Detach instance", components.ButtonSecondary).OnClick(s.detachInstance)
	}

	// geometry
	ui.Row(c).Gap(8).Children(func() {
		a.numField(c, e, "x", "X", -1e6, 1e6)
		a.numField(c, e, "y", "Y", -1e6, 1e6)
	})
	ui.Row(c).Gap(8).Children(func() {
		a.numField(c, e, "width", "W", 0, 1e6)
		a.numField(c, e, "height", "H", 0, 1e6)
	})
	a.numField(c, e, "rotation", "°", -360, 360)
	a.numField(c, e, "opacity", "Opacity", 0, 1)

	// appearance
	if n.Type != "text" && n.Type != "note" {
		a.colorField(c, e, "fill", "Fill")
	}
	a.colorField(c, e, "stroke", "Stroke")
	a.numField(c, e, "strokeWidth", "Border", 0, 200)
	a.numField(c, e, "cornerRadius", "Radius", 0, 500)

	// text props
	if n.Type == "text" || n.Type == "note" {
		components.Text(c, "TEXT").Bold()
		a.strField(c, e, "content", "Content")
		a.numField(c, e, "fontSize", "Size", 1, 400)
		a.colorField(c, e, "fill", "Color")
	}

	// container layout
	if n.Type == "frame" || n.Type == "group" {
		components.Text(c, "LAYOUT").Bold()
		cur := propStr(s, e, "layout")
		if cur == "" {
			cur = "none"
		}
		ui.Select(c.Key("lay-"+s.pathOf(e)), &cur, []string{"none", "horizontal", "vertical"}).OnChange(func() {
			s.ws.EditSimple("Set layout", func(d *Document) { s.setProp(e, "layout", cur) })
		})
		a.numField(c, e, "gap", "Gap", 0, 400)
	}
	clip := n.BoolOr("clip", false)
	ui.Checkbox(c, &clip, "Clip content").OnChange(func() {
		s.ws.EditSimple("Set clip", func(d *Document) { s.setProp(e, "clip", clip) })
	})
	enabled := n.BoolOr("enabled", true)
	ui.Checkbox(c, &enabled, "Visible").OnChange(func() {
		s.ws.EditSimple("Set visible", func(d *Document) { s.setProp(e, "enabled", enabled) })
	})

	// actions
	components.Text(c, "ACTIONS").Bold()
	a.multiActions(c)
	if !n.Reusable() && n.Type != "ref" {
		components.Button(c, "Create component", components.ButtonSecondary).OnClick(s.createComponent)
	}
}

// ---------- status bar ----------

func (a *editorApp) statusbar(c *ui.Context) {
	s := a.sess
	ui.Row(c).Padding(8).Gap(16).Children(func() {
		components.Text(c, fmt.Sprintf("%.0f%%", s.zoom*100))
		tool := "Select"
		for _, t := range toolOrder {
			if s.tool == t.kind {
				tool = t.label
			}
		}
		components.Text(c, tool)
		if s.ws.Dirty {
			components.Text(c, "● edited")
		}
		ui.Spacer(c).Grow(1)
		components.Text(c, s.status)
	})
}

// ---------- document <-> session wiring ----------

// openSession creates the editing session for a mygo document.
func openSession(doc *mygo.Document[*Document]) *session {
	s := newSession(doc.Content())
	if p := doc.Path(); p != "" {
		s.doc.SetDir(filepath.Dir(p))
		addRecent(p)
	}
	s.changedFn = func() { doc.Changed() }
	s.ws.OnChange = func() { doc.Changed() }
	doc.OnStateChange(func(st mygo.DocumentState) {
		if st.Path != "" {
			s.doc.SetDir(filepath.Dir(st.Path))
			addRecent(st.Path)
		}
	})
	doc.OnReload(func() {
		s.doc = doc.Content()
		s.ws.Doc = s.doc
		if p := doc.Path(); p != "" {
			s.doc.SetDir(filepath.Dir(p))
		}
		s.refresh()
	})
	return s
}
