package editor

import (
	"maquette/internal/mqt"
	"maquette/internal/session"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// textHotkey maps a typography shortcut to the selected text layers. Size is
// Cmd+Shift, weight Cmd+Alt, letter spacing Alt and line height Alt+Shift, each
// with comma to decrease and period to increase; Cmd+B and Cmd+I toggle bold and
// italic. It reports whether the key was consumed.
func (cv *canvas) textHotkey(ev ui.InputEvent) bool {
	if cv.textEdit.active() {
		return false
	}
	cmd := ev.Mods&ui.Cmd != 0
	shift := ev.Mods&ui.Shift != 0
	alt := ev.Mods&ui.Alt != 0
	switch {
	case cmd && !shift && !alt && ev.Key == ui.KeyB:
		return cv.toggleBold()
	case cmd && !shift && !alt && ev.Key == ui.KeyI:
		return cv.toggleItalic()
	case ev.Key != ui.KeyComma && ev.Key != ui.KeyPeriod:
		return false
	}
	dir := 1.0
	if ev.Key == ui.KeyComma {
		dir = -1
	}
	switch {
	case cmd && shift && !alt:
		return cv.stepText("fontSize", "Font size", dir, func(cur float64) float64 { return math.Max(1, cur+dir) }, 16)
	case cmd && alt && !shift:
		return cv.stepText("fontWeight", "Font weight", dir, nil, 400)
	case alt && !cmd && !shift:
		return cv.stepText("letterSpacing", "Letter spacing", dir, func(cur float64) float64 {
			return math.Max(-20, math.Min(100, math.Round(cur*10+dir)/10))
		}, 0)
	case alt && shift && !cmd:
		return cv.stepText("lineHeight", "Line height", dir, func(cur float64) float64 {
			return math.Max(0.1, math.Min(10, math.Round(cur*10+dir)/10))
		}, 1.2)
	}
	return false
}

func (s *canvas) selectedText() []*mqt.Expanded {
	var out []*mqt.Expanded
	for _, e := range s.SelectionNodes() {
		if e.Node.Type == "text" {
			out = append(out, e)
		}
	}
	return out
}

// stepText applies next to a numeric property of every selected text layer.
// unset is the value assumed for a layer that does not set the property.
func (s *canvas) stepText(property, label string, dir float64, next func(float64) float64, unset float64) bool {
	texts := s.selectedText()
	if len(texts) == 0 {
		return false
	}
	if property == "fontWeight" {
		// Weights move along the 100-900 scale, snapping off-scale values.
		next = func(cur float64) float64 {
			if dir > 0 {
				return math.Min(900, math.Floor(cur/100)*100+100)
			}
			return math.Max(100, math.Ceil(cur/100)*100-100)
		}
	}
	return s.setText(texts, property, label, "step:"+property, func(e *mqt.Expanded) any {
		cur := unset
		if _, set := e.Node.Props[property]; set {
			cur = propNum(s.Session, e, property)
		}
		return next(cur)
	})
}

func (s *canvas) toggleBold() bool {
	texts := s.selectedText()
	if len(texts) == 0 {
		return false
	}
	bold := true
	for _, e := range texts {
		if _, isBound := mqt.VarName(e.Node.Props["fontWeight"]); !isBound && textWeight(s.Session, e) < 600 {
			bold = false
		}
	}
	weight := 700.0
	if bold {
		weight = 400
	}
	return s.setText(texts, "fontWeight", "Font weight", "bold", func(*mqt.Expanded) any { return weight })
}

func (s *canvas) toggleItalic() bool {
	texts := s.selectedText()
	if len(texts) == 0 {
		return false
	}
	italic := true
	for _, e := range texts {
		if _, isBound := mqt.VarName(e.Node.Props["fontStyle"]); isBound {
			continue
		}
		if style, _ := s.Doc.EvalStr(e.Node, "fontStyle", s.Doc.ThemeAt(e)); style != "italic" && style != "oblique" {
			italic = false
		}
	}
	style := "italic"
	if italic {
		style = "normal"
	}
	return s.setText(texts, "fontStyle", "Font style", "italic", func(*mqt.Expanded) any { return style })
}

func textWeight(s *session.Session, e *mqt.Expanded) float64 {
	if w, ok := s.Doc.EvalStr(e.Node, "fontWeight", s.Doc.ThemeAt(e)); ok && strings.EqualFold(w, "bold") {
		return 700
	}
	if _, set := e.Node.Props["fontWeight"]; !set {
		return 400
	}
	return propNum(s, e, "fontWeight")
}

// setText writes value(e) to property on every unbound layer in one undo step.
// Layers bound to a token are left alone and reported once.
func (s *canvas) setText(texts []*mqt.Expanded, property, label, coalesce string, value func(*mqt.Expanded) any) bool {
	var targets []*mqt.Expanded
	skipped := false
	for _, e := range texts {
		if _, isBound := mqt.VarName(e.Node.Props[property]); isBound {
			skipped = true
			continue
		}
		targets = append(targets, e)
	}
	if skipped {
		s.Status = label + " is bound to a token and was left unchanged"
	}
	if len(targets) == 0 {
		return true
	}
	s.WS.Coalesce("text-hotkey:" + coalesce + ":" + strings.Join(s.Sel, ","))
	if err := s.WS.EditSimple("Set "+strings.ToLower(label), func(d *mqt.Document) {
		for _, e := range targets {
			s.setBindingValue(e, property, value(e))
		}
	}); err != nil {
		s.Status = err.Error()
	}
	return true
}
